// Package search 实现"限定班级范围的知识库检索"。
//
// 两条不可退让的约束（见 change 的 design.md）：
//  1. 候选集在 SQL 层就按会话班级过滤，跨班数据从不进入候选集，应用层再做一次断言；
//  2. 每条结果必须可溯源：带材料 id、标题、原始文件名、块序号与字符区间，且片段原文与该区间逐字符一致。
package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"campusclaw/backend/internal/kb"
)

// ErrInvalidQuery 表示查询参数不合法（空、超长、top_k 越界），上层映射为 400。
var ErrInvalidQuery = errors.New("invalid query")

// ErrInvalidMode 表示 mode 不在 keyword|vector|hybrid 之内。
var ErrInvalidMode = errors.New("invalid mode")

// 检索模式：keyword 走 ngram 全文索引；vector 走余弦相似度；hybrid 是两者的 RRF 融合。
const (
	ModeKeyword = "keyword"
	ModeVector  = "vector"
	ModeHybrid  = "hybrid"
)

// RRF 融合常数（Reciprocal Rank Fusion 的业界默认），名次靠后者贡献快速递减。
const rrfK = 60.0

// Result 是一条检索结果。字段与 spec R3.1 一一对应。
// 注意：这里绝不返回 stored_name、磁盘路径或任何跨班信息。
type Result struct {
	MaterialID    int64   `json:"material_id"`
	MaterialTitle string  `json:"material_title"`
	OriginalName  string  `json:"original_name"`
	ChunkIndex    int     `json:"chunk_index"`
	StartOffset   int     `json:"start_offset"`
	EndOffset     int     `json:"end_offset"`
	Content       string  `json:"content"`
	Score         float64 `json:"score"`
}

// Service 执行检索。
type Service struct {
	DB       *sql.DB
	Embedder kb.Embedder
	TopKMax  int
	QueryMax int
	// MinScore 以下的结果不返回（哈希嵌入的碰撞噪声会产生无关的低分候选）。
	MinScore float64
}

type candidate struct {
	materialID   int64
	classID      int64
	chunkIndex   int
	start, end   int
	content      string
	title        string
	originalName string
	vector       []float32
}

// Search 在指定班级范围内召回 topK 条结果。
// classID 只能来自会话，调用方不得把它取自请求参数。
func (s *Service) Search(ctx context.Context, classID int64, query string, topK int) ([]Result, int, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, 0, fmt.Errorf("%w: 查询不能为空", ErrInvalidQuery)
	}
	if len([]rune(trimmed)) > s.QueryMax {
		return nil, 0, fmt.Errorf("%w: 查询长度超过上限 %d", ErrInvalidQuery, s.QueryMax)
	}
	if topK <= 0 {
		topK = 5
	}
	if topK > s.TopKMax {
		return nil, 0, fmt.Errorf("%w: top_k 超过上限 %d", ErrInvalidQuery, s.TopKMax)
	}

	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.material_id, c.class_id, c.chunk_index, c.start_offset, c.end_offset,
		       c.content, c.embedding, m.title, m.original_name
		FROM kb_chunks c
		JOIN materials m ON m.id = c.material_id
		WHERE c.class_id = ?
		ORDER BY c.material_id, c.chunk_index`, classID)
	if err != nil {
		return nil, 0, fmt.Errorf("读取候选块失败: %w", err)
	}
	defer rows.Close()

	dim := s.Embedder.Dim()
	candidates := make([]candidate, 0, 64)
	for rows.Next() {
		var c candidate
		var raw []byte
		if err := rows.Scan(&c.materialID, &c.classID, &c.chunkIndex, &c.start, &c.end,
			&c.content, &raw, &c.title, &c.originalName); err != nil {
			return nil, 0, fmt.Errorf("扫描候选块失败: %w", err)
		}
		vector, err := kb.DecodeVector(raw, dim)
		if err != nil {
			return nil, 0, fmt.Errorf("解码向量失败（material_id=%d chunk=%d）: %w", c.materialID, c.chunkIndex, err)
		}
		c.vector = vector
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	queryVector := s.Embedder.Embed(trimmed)
	scored := make([]Result, 0, len(candidates))
	for _, c := range candidates {
		// 应用层二次断言：即使 SQL 条件被改坏，跨班块也不会被返回。
		if c.classID != classID {
			continue
		}
		score := kb.Dot(queryVector, c.vector)
		// 低于阈值的候选算作"没有匹配"：哈希嵌入会有少量碰撞噪声，
		// 不设阈值时无关查询也会返回一堆低分结果（spec R2.4）。
		if score < s.MinScore {
			continue
		}
		scored = append(scored, Result{
			MaterialID:    c.materialID,
			MaterialTitle: c.title,
			OriginalName:  c.originalName,
			ChunkIndex:    c.chunkIndex,
			StartOffset:   c.start,
			EndOffset:     c.end,
			Content:       c.content,
			Score:         score,
		})
	}

	// 稳定排序：分数降序，同分按 material_id、chunk_index，保证同样输入得到同样顺序（R5.2）。
	SortScored(scored)
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, len(candidates), nil
}

// SortScored 是向量路沿用至今的稳定排序：分降序，同分按材料与块序号。
func SortScored(scored []Result) {
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		if scored[i].MaterialID != scored[j].MaterialID {
			return scored[i].MaterialID < scored[j].MaterialID
		}
		return scored[i].ChunkIndex < scored[j].ChunkIndex
	})
}

// SearchMode 按模式执行检索；mode 为空串时按 hybrid 处理（design D5）。
// 返回第二个数是候选规模（向量路是全班切片数，关键字路是全文匹配数）。
func (s *Service) SearchMode(ctx context.Context, classID int64, query string, topK int, mode string) ([]Result, int, error) {
	switch mode {
	case "", ModeHybrid:
		hits, total, err := s.hybridSearch(ctx, classID, query, topK)
		return hits, total, err
	case ModeVector:
		return s.Search(ctx, classID, query, topK)
	case ModeKeyword:
		return s.SearchKeyword(ctx, classID, query, topK)
	default:
		return nil, 0, ErrInvalidMode
	}
}

// SearchKeyword 用 ngram 全文索引做关键字召回，班级过滤与回表核对的边界与向量路相同。
func (s *Service) SearchKeyword(ctx context.Context, classID int64, query string, topK int) ([]Result, int, error) {
	trimmed, err := s.validateQuery(query, topK)
	if err != nil {
		return nil, 0, err
	}
	if topK <= 0 {
		topK = 5
	}
	// 取过量再切片，hybrid 融合时需要更大的候选池。
	fetch := topK * 4
	if fetch < topK {
		fetch = topK
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.material_id, c.class_id, c.chunk_index, c.start_offset, c.end_offset,
		       c.content, m.title, m.original_name,
		       MATCH(c.content) AGAINST (? IN NATURAL LANGUAGE MODE) AS relevance
		FROM kb_chunks c
		JOIN materials m ON m.id = c.material_id
		WHERE c.class_id = ? AND MATCH(c.content) AGAINST (? IN NATURAL LANGUAGE MODE)
		ORDER BY relevance DESC, c.material_id, c.chunk_index
		LIMIT ?`, trimmed, classID, trimmed, fetch)
	if err != nil {
		return nil, 0, fmt.Errorf("关键字召回失败: %w", err)
	}
	defer rows.Close()

	var scored []Result
	for rows.Next() {
		var r Result
		var class int64
		if err := rows.Scan(&r.MaterialID, &class, &r.ChunkIndex, &r.StartOffset, &r.EndOffset,
			&r.Content, &r.MaterialTitle, &r.OriginalName, &r.Score); err != nil {
			return nil, 0, fmt.Errorf("扫描关键字命中失败: %w", err)
		}
		// 应用层二次断言：与向量路一致的班级边界。
		if class != classID {
			continue
		}
		scored = append(scored, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, len(scored), nil
}

// validateQuery 统一校验查询参数。
func (s *Service) validateQuery(query string, topK int) (string, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return "", fmt.Errorf("%w: 查询不能为空", ErrInvalidQuery)
	}
	if len([]rune(trimmed)) > s.QueryMax {
		return "", fmt.Errorf("%w: 查询长度超过上限 %d", ErrInvalidQuery, s.QueryMax)
	}
	if topK > s.TopKMax {
		return "", fmt.Errorf("%w: top_k 超过上限 %d", ErrInvalidQuery, s.TopKMax)
	}
	return trimmed, nil
}

// hybridSearch 并行执行两路召回，用 RRF 融合排序。
func (s *Service) hybridSearch(ctx context.Context, classID int64, query string, topK int) ([]Result, int, error) {
	if topK <= 0 {
		topK = 5
	}
	vector, candidates, err := s.Search(ctx, classID, query, topK*2)
	if err != nil {
		return nil, 0, err
	}
	keyword, _, err := s.SearchKeyword(ctx, classID, query, topK*2)
	if err != nil {
		return nil, 0, err
	}
	fused := FuseRRF([][]Result{keyword, vector}, rrfK)
	if len(fused) > topK {
		fused = fused[:topK]
	}
	return fused, candidates, nil
}

// FuseRRF 把多路有序结果按 Reciprocal Rank Fusion 融合。
// key 是（material_id, chunk_index）；同一切片在多路出现会叠加贡献并升位。
// 纯函数，独立可测。
func FuseRRF(lists [][]Result, k float64) []Result {
	type acc struct {
		result Result
		score  float64
	}
	merged := map[[2]int64]*acc{}
	order := [][2]int64{}
	for _, list := range lists {
		for rank, r := range list {
			key := [2]int64{r.MaterialID, int64(r.ChunkIndex)}
			m, ok := merged[key]
			if !ok {
				m = &acc{result: r}
				merged[key] = m
				order = append(order, key)
			}
			m.score += 1.0 / (k + float64(rank+1))
		}
	}
	out := make([]Result, 0, len(merged))
	for _, key := range order {
		m := merged[key]
		m.result.Score = m.score
		out = append(out, m.result)
	}
	SortScored(out)
	return out
}
