# assignment-grading（新增）

## ADDED Requirements

### Requirement: 教师发布作业

教师 SHALL 能为本班发布作业（标题、要求、截止时间）。作业归属只取自服务端会话的班级。

#### Scenario: 教师发布成功

- **WHEN** A 班教师提交标题、要求与未来截止时间
- **THEN** 返回 201，作业出现在本班作业列表

#### Scenario: 学生发布被拒

- **WHEN** 学生调用发布接口
- **THEN** 返回 403

#### Scenario: 截止时间已过

- **WHEN** 教师提交一个早于当前时刻的截止时间
- **THEN** 返回 400

### Requirement: 学生作业列表与提交

学生 SHALL 只看到本班作业，SHALL 能在截止前提交文本作答，重复提交 SHALL 覆盖上一份并重新进入待批改。

#### Scenario: 提交成功并触发批改

- **WHEN** A 班学生在截止前提交非空作答
- **THEN** 返回 201，提交带 AI 分数、评语与状态 `graded`

#### Scenario: 覆盖重交重置 AI 批改

- **GIVEN** 学生已有一份带 AI 批改的提交
- **WHEN** 截止时间前再次提交
- **THEN** 新作答覆盖旧作答，AI 分数与评语被新批改覆盖，教师改分保留

#### Scenario: 截止后提交

- **WHEN** 截止时刻已过学生提交
- **THEN** 返回 400 `deadline_passed`

#### Scenario: 跨班作业不可见

- **WHEN** A 班学生请求 B 班作业的详情或向它提交
- **THEN** 返回 404，响应与"作业不存在"完全同形

#### Scenario: 学生不可读他人提交

- **WHEN** 同班学生请求另一位学生的提交详情
- **THEN** 返回 404，与个人没有提交时同形

### Requirement: 助手批改与教师改分

提交后 SHALL 用「作业批改」技能调用 LLM 给出 0–100 分数与评语，原始请求与响应 SHALL 落入 `llm_calls` 可回放；教师 SHALL 能改分，改分 SHALL 覆盖 AI 分并记录改分人。

#### Scenario: 批改分数与评语解析

- **WHEN** 模型返回`分数：85` 开头、随后为评语
- **THEN** `ai_score=85`，评语写入 `ai_feedback`

#### Scenario: 模型输出无分数行

- **WHEN** 模型返回无法解析首行分数
- **THEN** 状态置 `grading_failed`，评语保留原文，不落 `ai_score`

#### Scenario: 教师改分

- **GIVEN** 一份已批改提交
- **WHEN** 教师提交 0–100 的分数
- **THEN** `score` 覆盖 AI 分，`graded_by` 记录教师；学生对分数显示以教师分为准

#### Scenario: 学生改分被拒

- **WHEN** 学生调用改分接口
- **THEN** 返回 403

### Requirement: 错题讲解

低于判错阈值的提交 SHALL 支持生成按错因组织的讲解，讲解结果 SHALL 缓存，重复请求直接返回缓存。

#### Scenario: 生成讲解并缓存

- **GIVEN** AI 分低于阈值的提交
- **WHEN** 提交者或其本班教师请求讲解
- **THEN** 返回结合题目、作答与评语的讲解；再次请求返回同一份缓存，不再调用模型

#### Scenario: 讲解技能被停用

- **GIVEN** `mistake-explain` 技能被停用
- **WHEN** 请求讲解
- **THEN** 返回 400 `skill_disabled`

### Requirement: 三项技能可启停并验收

`solve-guide`、`assignment-grading`、`mistake-explain` SHALL 以内置技能入库并支持启用 / 停用；停用中的批改或讲解技能 SHALL 使对应能力不可用并给出明确错误，其他技能不受影响。

#### Scenario: 技能停用隔离

- **GIVEN** `assignment-grading` 被停用
- **WHEN** 学生提交作业
- **THEN** 提交落库但状态为 `grading_failed`，提示批改技能已停用

### Requirement: 流式会话

`POST /api/chat/stream` SHALL 以 SSE 帧（`meta` / `delta` / `error` / `done`）输出回答，`delta` 按模型增量逐字到达；流式调用的请求体与累计响应 SHALL 同样落 `llm_calls`。

#### Scenario: 无工具应用逐字输出

- **WHEN** 对无 MCP 工具的应用调用流式接口
- **THEN** 客户端陆续收到 `delta` 帧，`done` 帧聚合完整答案、引用与 `llm_call_ids`

#### Scenario: 有工具应用最终轮流式

- **WHEN** 对有 MCP 工具的应用调用流式接口
- **THEN** 工具循环非流式执行，最终答案以 `delta` 帧到达，`done` 帧带工具轮次计量

#### Scenario: 流式中途失败

- **WHEN** 网关连接或解析失败
- **THEN** 发出 `error` 帧并结束；已失败调用以 `status=error` 落 `llm_calls`
