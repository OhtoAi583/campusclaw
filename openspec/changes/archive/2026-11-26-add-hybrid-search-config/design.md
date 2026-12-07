# Design: 混合检索与助手配置编辑

## D1 两路召回的合并：RRF 而不是加权分数

关键字路用 `MATCH(content) AGAINST (? IN NATURAL LANGUAGE MODE)`，向量路沿用现有余弦相似度。
两路的分数量纲不同（ngram 相关性是内部相对值，向量相似度在 [−1,1]），直接加权没有可解释性。
决策用 **Reciprocal Rank Fusion**：找到同一切片时 `score = Σ 1/(k + rank)`（k=60，业界默认），
融合后按分排序取 top-k。RRF 只依赖名次，量纲无关，成分保证：两路都没有命中的切片不会进结果。

## D2 班级边界在两路都必须强制

- 关键字路 SQL：`FROM kb_chunks JOIN materials ON ... WHERE chunks.class_id = ?` 即限定，
  命中后再走与向量路相同的回表读取（含批次找回班级字段）。
- 向量路沿用现有实现（先过滤、再回表核对）。
- `hybrid` 模式下的隔离评测：用例集 `isolation` 分支扩展到三种 mode，跨班必须全部返回空。

## D3 全文索引的迁移方式

`kb_chunks.content MEDIUMTEXT` 直接 `ALTER TABLE ... ADD FULLTEXT KEY ft_content (content) WITH PARSER ngram`。
存量数据由 MySQL 在 ALTER 内自动建索引，无需重建向量；与现有嵌入维度检查互不影响。
`ngram_token_size` 沿用默认（2，适合中文）。

## D4 配置接口的更新语义与审计

- `PATCH /api/templates/{id}`：允许改 `system_template`、`user_template`、`description`；`id` 与变量占位符清单不变
  （占位符受代码渲染约定约束，改了会让既有 app 渲染出空变量——所以校验：新模板必须仍含 `{{question}}` 等核心占位符）。
- `PATCH /api/apps/{id}`：允许改 `model`、`temperature`、`max_tokens`、`kb_enabled`、`kb_top_k`、`enabled`；模板与技能绑定不在本次编辑（迭代 4 的固定绑定即可满足验收）。
- `POST /api/skills/{id}/enable|disable`：设置 `skills.enabled`；立即生效于后续请求（既有请求不回溯）。
- 全部仅教师，动作名：`config.updated`（模板 / 应用）与 `skill.toggled`，落审计，学生婉拒 403。

## D5 兼容：`mode` 参数与默认值

`POST /api/search` 的 `mode` 省略时为 `hybrid`（混合检索是课程验收期待的方向）；
`eval-retrieval.sh` 显式传 mode 跑三路，因此 mode 变化不会破坏既有评测脚本。
`ask` 与 `chat.App` 的知识库检索沿用向量路（生成场景更依赖相近召回，混合由显式检索接口表达）。
