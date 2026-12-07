# Design: 异步批改队列与可查询审计

## D1 队列为什么是 MySQL 表而不是引入 Redis

课程目标是理解并兑现消息队列的价值：解耦（提交不阻塞于 LLM）、削峰（突发提交排队消化）、
可靠（进程重启任务不丢）、失败可重试（最多 3 次）、消费者幂等（同一任务被重复取到不产生重复批改）。
MySQL 表 + `FOR UPDATE SKIP LOCKED` 租约满足全部五条，且不改变"浏览器→Nginx→Go→MySQL"的架构与运维面。
README 补一张「DB 队列 ↔ 真实 MQ」概念映射表。若将来切到 Redis Streams / RabbitMQ，
只需替换 `internal/jobs` 的存储层，处理器与状态机不变。

## D2 任务生命周期与幂等

`pending → running（leased）→ succeeded | failed`；`failed` 前最多重试 3 次（attempts < 3 即回 `pending`）。
租约：`UPDATE jobs SET status='running', leased_at=? WHERE id = (SELECT id ... FOR UPDATE SKIP LOCKED LIMIT 1)` 在同一事务内完成；
worker 崩溃导致任务卡在 `running`：轮询额外回收 `leased_at` 早于 10 分钟前的任务回 `pending`。

批改幂等：`GradeSubmission` 以（assignment_id, student_id）定位提交并重写 AI 批改列，
同一任务执行两次结果收敛；学生覆盖重交不入队第二次（`INSERT ... ON DUPLICATE KEY` 时把状态置回 `grading` 并生成新任务——
这里用提交表上的 `submitted_at` 与 jobs 的 `dedupe_key` 唯一约束防止重复入队）。

## D3 提交接口的语义变更（兼容处理）

迭代 4：201 + 已完成批改的提交 JSON。
迭代 5：202 + `{ job_id, submission_id, status: 'grading' }`；前端改为轮询 `GET /api/jobs/{id}`（1s 间隔，最多 30 秒）；
轮询到 `succeeded` 即重新拉取提交详情渲染批改结果，`failed` 时提示失败并保留重交入口。
教师视角提交列表无需轮询——状态列直接展示。

## D4 审计模型与写入点

```
audit_logs(id, actor_id, role, class_id, action, resource, result, detail_json, ip, created_at)
```

actions（统一小写动词）：`login.fail`、`login.ok`、`material.upload`、`material.read_denied`、`assignment.create`、
`assignment.submit`、`grading.enqueue`、`grading.done`、`grading.failed`、`grade.override`（教师改分）、
`skill.toggled`（迭代 6 启用后）、`config.updated`（迭代 6 启用后）。

写入点放处理器层而不是全局中间件：全局中间件只见路径，不见业务结果（例如"上传成功"与"上传被角色拒绝"都来自同一处），
要记录生效动作必须在已知结果的点上写。审计写入失败只记 slog，不影响业务响应（audit 是旁路证据，不是业务前置）。
`class_id` 一律取自服务端会话，actor 为空（登录失败）时写 0 + detail 中的 username。
`material.read_denied` 替代迭代 1 里"只写服务端日志"的注释（`materials/handlers.go` 注释同步改写）。

## D5 查询接口与班级边界

`GET /api/audit?action=&result=&page=` 仅教师可见、只看本班（`class_id` 只取会话）；每页 50 条，按时间倒序。
登录失败记录 actor 未知，class 无法判定时不强制 class 过滤（登录失败属于班级未定事件，教师也可见本班相关 username）——
简化为：接口只按 `class_id = 会话班级 OR class_id = 0` 过滤，前端默认展示本班 + 未分班事件。
