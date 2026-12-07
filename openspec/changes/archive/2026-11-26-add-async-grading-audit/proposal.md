# Change: 异步批改队列与可查询审计（迭代 5）

## Why

课程第 8 课要求"理解异步任务与消息队列原理，将同步批改改为异步处理"；
迭代 4 的批改在提交请求内同步执行——LLM 调用占 2–4 秒，高峰时会把提交接口拖垮、
网关超时会直接表现为提交失败。课程第 9 课要求"权限收紧、安全审计与证据留存，
形成可查询的审计记录"；当前越权访问只落在服务端日志（`materials/handlers.go` 注释即如此声明），
教师无法在页面上查询"谁在什么时候做了什么、结果如何"。

## What Changes

- 新增**数据库消息队列**：`jobs` 表 + worker goroutine；提交作业改为入队批改任务，
  立即返回 202 + `job_id`；worker 用 `FOR UPDATE SKIP LOCKED` 租约取任务执行批改，
  失败重试 3 次后置 `failed`；`GET /api/jobs/{id}` 供前端轮询。
- 新增**审计表与查询接口**：`audit_logs`（actor / role / class / action / resource / result / detail / ip / 时间），
  记录登录失败、上传、跨班访问、提交作业、改分、技能启停、批注入队与完成等动作；
  `GET /api/audit`（仅教师、仅本班）支持按动作与结果过滤分页；前端新增审计页。
- 原同步批改路径保留为 worker 的执行函数（`GradeSubmission`），语义不变。

## Impact

- 新增能力：`async-grading`（本次为新增，delta 只有 `## ADDED Requirements`）
- 受影响数据表：新增 `jobs`、`audit_logs`
- 受影响接口：`POST /api/assignments/{id}/submit` 语义由"同步批改完成"改为"202 已受理"（响应包含 `job_id`，状态初始 `grading`）；
  新增 `GET /api/jobs/{id}`、`GET /api/audit`
- 受影响代码：新增 `internal/jobs`、`internal/audit`；`internal/assignments` 提交路径改为入队；
  `cmd/server/main.go` 启动 worker；前端作业页改为轮询批改状态 + 新增 `AuditPage`
- 行为不变：批改成功 / 失败 / 技能停用的业务结果与迭代 4 一致，只是到达时间从"请求内"变成"队列处理后"

## Non-goals（非目标）

- **外部消息中间件**（Redis / RabbitMQ / Kafka）：与单实例 Docker 三件套定位一致，
  用 MySQL 表演示队列的解耦、削峰、重试与幂等消费（README 写明与真实 MQ 的映射）。
- **多 worker 横向扩容**：worker 是进程内单消费者循环；`SKIP LOCKED` 已支持将来多进程安全共存，
  但本迭代不验收多副本。
- **审计写入的异步化**：审计在请求线程内同步落库（一条 INSERT 的开销可忽略），失败只记日志不阻断业务。
- **审计导出 / 图表统计 / 告警**。
- **定时任务 / 优先级队列 / 死信表**：重试上限后直接置 `failed`，由教师界面可见并可重新触发。
