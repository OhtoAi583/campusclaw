# Tasks: 异步批改队列与可查询审计

## 数据与后端

- [x] T1 迁移 `006_jobs.sql`：`jobs`（含 `dedupe_key` 唯一键、租约字段）+ `audit_logs`
- [x] T2 `internal/jobs`：`Enqueue`（幂等）、`Worker.Run`（SKIP LOCKED 租约、重试、卡死回收）、状态查询
- [x] T3 `internal/audit`：`Record`（会话 + 动作 + 结果 + IP，失败降级为 slog）与班级过滤查询
- [x] T4 提交改入队：202 + job_id，状态 `grading`；`GET /api/jobs/{id}` 供轮询
- [x] T5 审计写入点：登录、上传、跨班拒绝、发布、提交、批注入队/完成/失败、改分
- [x] T6 `GET /api/audit`（教师、本班、过滤分页）；`cmd/server/main.go` 启动 worker（带 ctx 优雅关闭）

## 前端

- [x] T7 作业页：提交后轮询批改状态并自动回显；失败给出重交入口
- [x] T8 新增 `AuditPage`（教师）：动作/结果过滤、分页

## 验证

- [x] T9 单测：jobs 入队幂等、租约-重试-失败状态机、审计班级过滤；`go test ./...` 全绿
- [x] T10 端到端：提交 → 202 → 轮询 graded → 审计页出现 login/submit/grading.* 记录；杀掉服务进程中间未完成任务被回收（卡死回收单测覆盖）
- [x] T11 README 更新（异步流程图说明 + DB 队列与 MQ 映射）；`materials` 越权注释同步改写
