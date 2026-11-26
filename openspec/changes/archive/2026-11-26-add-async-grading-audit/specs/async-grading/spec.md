# async-grading（新增）

## ADDED Requirements

### Requirement: 批改异步化

学生提交作业后 SHALL 立即返回 202 与 `job_id`，提交状态为 `grading`；批改由后台队列消费者执行，完成后提交转 `graded` 或 `grading_failed`。请求处理时间 SHALL 不再依赖 LLM 网关延迟。

#### Scenario: 提交即受理

- **WHEN** 学生在截止前提交作答
- **THEN** 返回 202，含 `job_id` 与提交状态 `grading`，响应在 1 秒内返回

#### Scenario: 轮询到批改完成

- **WHEN** 前端按 `job_id` 轮询状态
- **THEN** 最终得到 `succeeded`，此时提交详情含 AI 分数与评语

#### Scenario: 网关失败重试后失败可见

- **GIVEN** 对话网关持续不可用
- **WHEN** 队列执行批改
- **THEN** 任务重试至上限后置 `failed`，提交状态为 `grading_failed`，教师页面可见失败

#### Scenario: 重复执行不产生重复批改

- **WHEN** 同一提交被重复入队或任务被执行两次
- **THEN** AI 批改列始终收敛到最后一次执行结果，不产生重复 llm_calls 之外的状态分叉

### Requirement: 可查询审计

系统 SHALL 把关键动作（登录成败、上传、跨班拒绝、发布、提交、批注入队与完成、改分）写入审计表；教师 SHALL 能在本班范围内按动作与结果过滤查询。

#### Scenario: 教师查询本班审计

- **WHEN** A 班教师请求审计列表
- **THEN** 每条记录含操作者、动作、资源、结果与时间；不出现其他班级动作

#### Scenario: 学生被拒

- **WHEN** 学生请求审计接口
- **THEN** 返回 403

#### Scenario: 跨班访问留痕

- **WHEN** 学生请求他班材料或作业
- **THEN** 对外仍是同形 404，审计记录带 result=denied

#### Scenario: 审计写入失败不阻断业务

- **WHEN** 审计表写入异常
- **THEN** 业务响应不变，错误只出现在服务端日志
