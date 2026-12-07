# Design: 作业主线、三项技能与流式会话

## D1 批改复用平台编排，但做成独立编排函数

`internal/chat.Service.Ask` 以"应用"为编排入口（模板 / 知识库 / 技能 / MCP）。
批改也是同一种模式：批改模板 + 挂 `assignment-grading` 技能 + 按需检索本班知识库。
差别在于输入不是自由提问，而是「题目要求 + 学生作答」，输出需要结构化（分数 + 评语）。

决策：在 `internal/assignments` 内实现 `GradeSubmission(ctx, submissionID)`，
组装 messages（批改模板渲染 + 技能正文注入，上限复用 `chat.MaxSkillChars`）后直接调 `llm.Client`，
落库复用 `chat` 包导出的 `SaveCall`（把现有未导出的 `saveCall` 导出，签名不变）。
不引入新框架、不复制 llm_calls 的写入逻辑。

## D2 分数解析：约定「首行分数」格式，解析失败视为批改失败但保留原文

技能 `assignment-grading` 要求模型输出固定格式：

```
分数：85
评语：……
```

`parseGrading` 只认首行 `分数：N`（0–100），余下全部作为评语。
解析不出分数时不落 `ai_score`，提交状态置 `grading_failed`，评语字段保留原文供教师人工处理——
宁可暴露失败，不接受模型模糊输出进入分数列（对应"不接受模型声称完成"）。

## D3 判错阈值与错题讲解缓存

`ai_score < GRADING_PASS_SCORE`（默认 60）或教师改分后低于阈值即判错。
`/explain` 生成讲解：模板渲染「题目 + 学生作答 + 批改评语」，注入 `mistake-explain` 技能，
结果缓存于 `submissions.explanation`，重复调用直接返回缓存（幂等）；技巧被停用时返回 400 `skill_disabled`。

## D4 流式会话的覆盖范围（妥协点，明确记录）

- **无 MCP 工具的应用**：首轮 `stream: true`，逐 token 推送 `delta` 帧。
- **有 MCP 工具的应用**：工具循环按现有非流式跑完，最后一轮以流式请求输出；
  若流式响应里又出现 `tool_calls`，则放弃流式、整帧下发完整答案并标记 `fallback: true`。
  DeepSeek 兼容网关的流式响应支持 `tool_calls` delta，但合并实现风险高，本迭代不做全量工具流式合并。
- SSE 帧协议：`meta`（citations + 计量）、`delta`（文本增量）、`error`（失败）、`done`（最终 meta + `llm_call_ids`）。
- nginx：`/api/chat/stream` 需 `proxy_buffering off;`、`proxy_read_timeout` 放宽；`Cache-Control: no-cache`。
- 落库：流式调用把累加的正文与原始 chunk 序列写入 `llm_calls.response_json`，请求体照旧完整落库（可回放）。

## D5 权限与失败语义

| 场景 | 结果 |
| --- | --- |
| 未登录 | 401 |
| 学生调用教师端（发布 / 改分 / 提交列表） | 403 |
| 读他班作业 / 提交 / 读他班提交 | 404（与"不存在"同形） |
| 学生读他人提交（同班） | 404（同形） |
| 截止后提交 | 400 `deadline_passed` |
| 提交空内容 / 超长（>4000 字） | 400 |
| 批改中异常（网关失败） | 提交落库为 `submitted`，批改失败状态 `grading_failed` 可人工触发重批 |
| 改分数非 0–100 | 400 |

提交用 `INSERT ... ON DUPLICATE KEY UPDATE`（唯一键 assignment_id+student_id）实现覆盖重交：
重交会重置 AI 批改结果（回到待批改），已改分的教师分保留。

## D6 数据模型

```sql
assignments(id, class_id, title, prompt, deadline, created_by, created_at)
submissions(id, assignment_id, student_id, content,
            status,            -- submitted / graded / grading_failed
            score, graded_by, graded_at,           -- 教师改分
            ai_score, ai_feedback, explanation,    -- AI 批改与错题讲解缓存
            submitted_at, updated_at,
            UNIQUE(assignment_id, student_id))
```

`status=grading` 留给迭代 5 异步队列使用，本迭代不出现（同步批改原子完成）。
`assignments.class_id NOT NULL` + 索引，列表与详情均在同一条班级边界上。
