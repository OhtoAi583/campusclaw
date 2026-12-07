# Tasks: 混合检索与助手配置编辑

## 检索

- [x] T1 迁移 `007_fulltext.sql`：`kb_chunks` 加 ngram 全文索引
- [x] T2 `internal/search`：`SearchByKeyword`（MATCH AGAINST，班级过滤 + 回表核对）、`Hybrid`（RRF k=60 融合）、`mode` 参数
- [x] T3 `/api/search` 接受并回显 `mode`（keyword/vector/hybrid，默认 hybrid）

## 配置编辑

- [x] T4 `platform.Store` 增 `UpdateTemplate`、`UpdateApp`、`SetSkillEnabled`（已有）
- [x] T5 `PATCH /api/templates/{id}`、`PATCH /api/apps/{id}`、`POST /api/skills/{id}/enable|disable`（仅教师，写审计 `config.updated`/`skill.toggled`）；模板校验核心占位符
- [x] T6 PlatformPage 加配置面板：模板编辑 textarea + 保存；应用参数编辑；技能启停按钮

## 验证

- [x] T7 单测：RRF 融合（同片命中升位 / 单路命中保留 / 无命中不出）、模板占位符校验；`go test ./...` 全绿
- [x] T8 端到端：三种 mode 的 `/api/search` 中文命中对比、跨班三路全空、`eval-retrieval.sh` 支持 mode；技能停用→批改 grading_failed→启用→恢复
- [x] T9 端到端：教师改模板后对话请求报文里的 system 为新版（llm_calls 可回放证明），审计出现 config.updated / skill.toggled
