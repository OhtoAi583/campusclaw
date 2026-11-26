# Change: 作业主线、三项技能与流式会话（迭代 4）

## Why

课程学期项目说明要求三条主路径：讲义入库检索、助手提问与技能、作业提交批改错题。
前两条已在迭代 1–3 完成；第三条「学生截止前提交，助手批改后教师可改分，判错进入错题并由错题讲解技能按错因说明」完全缺失。
同时课程第 5 课要求流式会话，课程必做清单要求「解题引导 / 作业批改 / 错题讲解」三项技能可启用、停用并验收，
而当前内置技能是引用校验 / 教研文风 / 结构化输出，不匹配；当前 `POST /api/chat` 也是一次性返回（`Stream: false`）。

## What Changes

- 新增**作业主线**：教师发布作业（标题、要求、截止时间），学生截止前提交（可覆盖重交），
  助手按「作业批改」技能给出分数与评语，教师可改分（改分覆盖 AI 分并记录改分人）。
- 新增**错题讲解**：判错（AI 评分低于阈值）的提交可调用「错题讲解」技能，结合题目、学生作答与批改评语按错因生成讲解并缓存。
- 新增**三项内置技能**：`solve-guide`（解题引导）、`assignment-grading`（作业批改）、`mistake-explain`（错题讲解），
  均支持启用 / 停用；新增内置应用 `grading`（作业批改），绑定 `assignment-grading` 技能与批改模板。
- 新增**流式会话**：`POST /api/chat/stream` 以 SSE 逐 token 推送回答；无 MCP 工具的应用首轮流式直出，
  有工具的应用先完成非流式工具循环、最终答案轮以流式输出；前端 PlatformPage 改为打字机式渲染。
- 权限与班级边界沿用既有约定：`class_id` 只来自服务端会话；跨班作业、提交一律返回与"不存在"同形的 404；
  学生改分 403；截止后提交 400；未登录 401。

## Impact

- 新增能力：`assignment-grading`（新增，delta 只有 `## ADDED Requirements`）
- 受影响数据表：新增 `assignments`、`submissions`；复用 `skills`、`prompt_templates`、`ai_apps`、`llm_calls`
- 受影响接口：新增 `POST /api/assignments`、`GET /api/assignments`、`POST /api/assignments/{id}/submit`、
  `GET /api/assignments/{id}/submissions`、`GET /api/submissions/{id}`、`POST /api/submissions/{id}/grade`、
  `POST /api/submissions/{id}/explain`、`POST /api/chat/stream`；nginx 需为 SSE 关闭缓冲
- 受影响代码：新增 `backend/internal/assignments`；`internal/llm` 增 SSE 解析；
  `internal/chat` 导出调用落库 helper 并增流式编排；`internal/platform/seed.go` 增技能 / 模板 / 应用；
  前端新增作业页面与流式渲染
- 新增配置：`GRADING_PASS_SCORE`（判错阈值，默认 60）、`GRADING_CTX_TOP_K`（批消毒检索切片数，默认 3）

## Non-goals（非目标）

- **异步批改与消息队列**：本迭代批改在提交请求内同步执行；迁到 jobs 队列属下一变更（对应第 8 课）。
- **可查询审计页**：批改 / 改分 / 提交本迭代只落 `llm_calls` 与服务端日志；审计表与查询接口属下一变更（对应第 9 课）。
- **混合检索**：批改上下文仍用现有向量召回；关键字 + RRF 混合属后续变更。
- **作业附件上传**：学生提交为纯文本；文件附件沿用材料上传白名单的另行设计。
- **多题 / 客观题 / 自动判分**：一单题文本作答；AI 评分为主观题评分。
- **通知 / 催交 / 成绩导出**。
