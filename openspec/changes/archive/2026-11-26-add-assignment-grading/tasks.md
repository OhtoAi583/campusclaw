# Tasks: 作业主线、三项技能与流式会话

## 规约与数据

- [x] T1 写迁移 `005_assignments.sql`（assignments / submissions，班级索引与唯一键）
- [x] T2 `platform/seed.go` 增三项内置技能（solve-guide / assignment-grading / mistake-explain）、批改模板 `tpl-grading`、讲解模板 `tpl-mistake`、内置应用 `grading`

## 后端

- [x] T3 `internal/assignments`：store（作业 / 提交，班级边界）、`parseGrading`（首行分数解析）、`GradeSubmission`、`ExplainSubmission`
- [x] T4 导出 `chat.SaveCall` 供批改落 `llm_calls`
- [x] T5 处理器：教师发布 / 看提交 / 改分；学生列表 / 提交（覆盖重交）/ 看批改 / 错题讲解
- [x] T6 `llm.Client.ChatStream`：SSE 行解析，回调增量 + 返回累计正文与原始 chunks
- [x] T7 `chat.Service.AskStream` + `POST /api/chat/stream`（meta / delta / error / done 帧；工具应用按 D4 处理）
- [x] T8 nginx（容器与本机两份配置）为 `/api/chat/stream` 关闭缓冲、放宽读超时

## 前端

- [x] T9 `api.ts` 增作业接口与 SSE 读取助手（fetch + ReadableStream）
- [x] T10 PlatformPage 发送改走流式：打字机渲染、done 帧拉取 llm-calls 原始报文
- [x] T11 新增 `AssignmentsPage`（教师：发布/提交列表/改分；学生：列表/提交/批改/讲解），路由与导航挂到 `App.tsx`

## 验证

- [x] T12 单测：`parseGrading`（正常 / 缺分数行 / 越界分）、截止与权限纯函数、SSE 解析器；`go test ./...` 全绿
- [x] T13 `frontend npm run build` 通过；`docker compose up --build -d` 或裸机链路内跑通：
  教师发布 → 学生提交 → AI 批改出分 → 教师改分 → 错题讲解 → SSE 逐字出现；证据记入 `docs/`
