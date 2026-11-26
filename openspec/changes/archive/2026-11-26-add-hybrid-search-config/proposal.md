# Change: 混合检索与助手配置编辑（迭代 6）

## Why

课程第 4 课要求"关键字、向量与混合检索"三种种路；当前只有单路径向量召回（README 自己声明
"不具备真正的语义泛化"）。关键字召回是稀疏字面匹配，向量召回是词形近邻，二者互补，
混合后的 RRF 排序能同时接住"术语必须命中"与"表述相近"两类需求。
另外，平台目前不能修改助手配置：模板、应用参数只能 INSERT IGNORE 种子，技能只能上传不能启停——
教师无法验收"技能可启用、停用"（三项技能可启停是课程必做项）。

## What Changes

- 新增**关键字召回**：`kb_chunks` 加 MySQL ngram 全文索引，`MATCH AGAINST` 召回。
- 新增**混合检索**：`mode = keyword | vector | hybrid`（默认 hybrid），混合模式把两路命中按 RRF 排序融合；
  两路都先按 class_id 过滤强制，回表再核对一次班级。
- 新增**助手配置编辑**（仅教师）：`PATCH /api/templates/{id}`（编辑模板正文）、`PATCH /api/apps/{id}`（模型 / temperature / max_tokens / top_k / 开关）、
  `POST /api/skills/{id}/enable|disable`（技能启停）；动作全部落审计；前端 PlatformPage 增加配置面板。
- 检索评测：评测集补充 hybrid 用例，`scripts/eval-retrieval.sh` 支持 mode 参数。

## Impact

- 新增能力：`hybrid-search`（本次为新增，delta 只有 `## ADDED Requirements`）
- 受影响数据表：`kb_chunks` 增全文索引（`ALTER TABLE`，不重写存量向量）
- 受影响接口：`POST /api/search` 增 `mode` 参数（省略时 hybrid；保留旧 default=vector 的兼容由 README 说明）；
  新增三个 PATCH/POST 配置接口
- 受影响代码：`internal/search` 增关键字召回与 RRF；`internal/platform` 增更新方法；`internal/server` 增处理器；
  前端 PlatformPage 加配置面板
- 行为不变：技能停用使批改 / 讲解不可用的失败语义不变（已在迭代 4/5 验收）；配置修改即时生效、写审计

## Non-goals（非目标）

- **外挂向量库**（Qdrant/Milvus）：ngram 全文索引与现有 MySQL 向量并存即可满足课程混合检索要求。
- **查询改写 / 同义词 / 重排序模型**。
- **助手配置的版本管理 / 撤销**：覆盖式更新，历史在 `llm_calls`（带模板正文）与审计中可追。
- **多助手实例（同一应用按班级不同配置）**：配置全局有效；班级隔离不变体现在知识库与数据上。
- **账号 / 班级 / 角色的在线管理**。
