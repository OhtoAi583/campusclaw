package search

import "testing"

// 双路命中的切片排首；单路命中保留；融合顺序确定。
func TestFuseRRF(t *testing.T) {
	a := Result{MaterialID: 1, ChunkIndex: 0, Content: "双路命中", Score: 9.9}
	b := Result{MaterialID: 2, ChunkIndex: 0, Content: "仅关键字", Score: 8.1}
	c := Result{MaterialID: 3, ChunkIndex: 0, Content: "仅向量", Score: 0.72}
	keyword := []Result{a, b}
	vector := []Result{a, c}

	fused := FuseRRF([][]Result{keyword, vector}, 60)
	if len(fused) != 3 {
		t.Fatalf("融合结果数不符: %d", len(fused))
	}
	if fused[0].MaterialID != 1 {
		t.Fatalf("双路命中应排首，实际: %+v", fused)
	}
	// 分数是 RRF 累加值：双路命中的分必须高于任意单路。
	if fused[0].Score <= fused[1].Score {
		t.Fatalf("双路命中的 RRF 分应更高: %+v", fused)
	}
	if fused[1].Content != "仅关键字" && fused[1].Content != "仅向量" {
		t.Fatalf("单路命中应保留: %+v", fused)
	}
}

// 空列表与单列表的边界：不崩溃，结果稳定。
func TestFuseRRFEdge(t *testing.T) {
	if got := FuseRRF(nil, 60); len(got) != 0 {
		t.Fatalf("空输入应得空结果: %+v", got)
	}
	single := []Result{{MaterialID: 9, ChunkIndex: 2}}
	got := FuseRRF([][]Result{single}, 60)
	if len(got) != 1 || got[0].MaterialID != 9 {
		t.Fatalf("单路单条应原样保留: %+v", got)
	}
}

// 同一切片在不同路出现应合并分数而不是重复占用坑位。
func TestFuseRRFDedupes(t *testing.T) {
	x := Result{MaterialID: 5, ChunkIndex: 1}
	got := FuseRRF([][]Result{{x}, {x}, {x}}, 60)
	if len(got) != 1 {
		t.Fatalf("同一切片多路出现应去重: %+v", got)
	}
}
