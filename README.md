# CampusClaw

面向中小学教研场景的智能助手平台，实现课程要求的三条主路径：

1. **讲义入库与检索**：教师上传本班讲义，服务端校验归属后切分建索引，学生在本班范围内关键字 / 向量 / 混合检索，命中带来源；
2. **助手提问与技能**：校验归属 → 加载提示词与已启用技能 → 按需检索或调用 MCP 工具 → **流式**返回，每次调用完整落库可回放；
3. **作业提交、批改与错题**：教师发布作业，学生截止前提交，批改任务入队异步执行，教师可改分，判错进错题由错题讲解技能按错因讲解。

外加课程要求的三项技能（解题引导 / 作业批改 / 错题讲解，可启停）、可查询审计、数据库消息队列、Docker Compose 一键部署。

> 判断标准不是界面好不好看，而是：**能登录、能隔离、三条主路径能闭环、第三方能按 README 复现。**

各迭代增量：

- **迭代 1**：认证授权与知识库入库（已归档 `openspec/changes/archive/2026-09-23-add-auth-upload-isolation/`）
- **迭代 2**：限定班级范围的检索与内容溯源（`2026-10-28-add-class-scoped-retrieval/`）
- **迭代 3**：AI 应用平台（多应用 / 模板 / 技能 / MCP）
- **迭代 4**：作业主线 + 三项技能 + 流式会话（`2026-11-26-add-assignment-grading/`）
- **迭代 5**：异步批改队列 + 可查询审计（`2026-11-26-add-async-grading-audit/`）
- **迭代 6**：混合检索（关键字 + 向量 + RRF）+ 助手配置编辑（`2026-11-26-add-hybrid-search-config/`）
- **迭代 7**：生产部署配置与操作书（本文件 + `docs/deploy-prod.md`）

## 不做（Non-goals）

平台超级管理员、注册改密、多校多租户、PDF / Word / 图片解析、家长端、多校区运营、
Kubernetes / 多副本、外部消息中间件（数据库队列代替，见「异步批改」）、多助手按班配置。

## 关键约定（请先读这三条）

1. **跨班访问返回 404**，与"记录不存在"完全同形，不泄露资源是否存在；真实原因记录在服务端日志。
2. **未登录访问受保护接口返回 401**，响应体不含材料标题、正文或磁盘路径。
3. **单实例部署**：会话表在数据库，但登录失败限流在进程内存中，多副本下状态会不一致，本迭代不适用多副本。

## 技术栈

| 层 | 选型 |
| --- | --- |
| 前端 | React 18 + TypeScript + Vite（同源 `/api`） |
| 后端 | Go + 标准库 `net/http`（不引入 Web 框架） |
| 数据库 | MySQL 8.0 |
| 入口 / 部署 | Nginx（静态资源 + `/api` 反代）+ Docker Compose |

请求链路只有一条：**浏览器 → Nginx → Go → MySQL**。

## 目录结构

```
backend/     Go API：config / db / auth / httpx / materials / knowledge / server
frontend/    React + TypeScript + Vite 前端
deploy/      nginx.conf（容器内）；nginx.local.conf（本机裸机验证用）
openspec/    change 四件套与主力规约
docs/        迭代说明与验收证据
homework/    0923 作业：文件下载权限的分析与截图证据
scripts/     本地验证脚本
```

## 知识库检索（迭代 2）

在本班范围内按内容检索材料正文，并给出可核对的来源。

```bash
curl -s -b cookie.jar -X POST http://localhost:8080/api/search \
  -H 'Content-Type: application/json' \
  -d '{"query":"导入环节的设计意图","top_k":5}'
```

```json
{
  "query": "导入环节的设计意图",
  "class_id": 1,
  "count": 1,
  "items": [
    {
      "material_id": 23,
      "material_title": "A班·教研材料示例：语文阅读课教学设计",
      "original_name": "A班-语文阅读课教学设计.md",
      "chunk_index": 1,
      "start_offset": 320,
      "end_offset": 588,
      "content": "## 导入环节的设计意图……",
      "score": 0.324
    }
  ]
}
```

**检索范围**：固定为会话所在班级（`class_id` 只来自服务端会话，请求里的 `class_id` 一律忽略）。
跨班内容不进入候选集，因此不存在"跨班结果"这一分支。

**内容溯源**：每条结果都能指回具体材料与具体片段——`material_id` 用来调 `GET /api/materials/{id}`，
`start_offset`/`end_offset` 是片段在正文中的字符区间，按该区间截取正文与结果里的 `content` **逐字符一致**。
前端检索页点击结果会跳到详情页并高亮该片段。结果中不含存储名与磁盘路径，下载仍走鉴权接口。

**失败语义**：未登录 401；空查询 / 超长查询 / `top_k` 越界 400；
查询合法但没有超过阈值的匹配 → 200 且 `items` 为空数组（不是 404）；超出超时 → 503，不返回部分结果。

### 索引与重建

材料上传时，`materials`、`knowledge_entries`、`kb_chunks` **在同一事务**写入，因此不会出现"材料在库里但检索不到"。
服务启动时会为缺索引的历史材料自动补建。调整分块参数或向量维度后需要重建：

```bash
docker compose exec api /app/server      # 正常启动即可自动补建缺失索引
./bin/reindex                            # 全量幂等重建（本机运行）
```

改过 `EMBEDDING_DIM` 却没有重建时，服务会**拒绝启动**并提示先重建索引。

### 已知限制

本迭代的嵌入是**词形层面**的：对片段做字符 n-gram 分词后用哈希技巧映射到固定维度（`EMBEDDING_DIM`），
再做 L2 归一化，检索用余弦相似度。它能稳定命中"用词相近"的内容，但**不具备真正的语义泛化**
（例如同义改写、跨语言检索会明显变弱）。嵌入做成 `Embedder` 接口，后续迭代可以换成真实语义模型而不改上层逻辑。

### 检索评测

```bash
STUDENT_A_PW=... STUDENT_B_PW=... TEACHER_PW=... \
  BASE_URL=http://localhost:8080 ./scripts/eval-retrieval.sh
```

评测集在 `eval/retrieval-cases.json`：`hit` 用例判定命中率（阈值 80%），
`isolation` 用例判定班级隔离——**隔离用例必须全部返回空**，出现跨班结果即判定本次交付不通过。


## AI 应用平台（迭代 3）

把「知识库 + 提示词模板 + 技能 + 外部工具」组合成可配置的 AI 应用。

| 能力 | 实现 |
| --- | --- |
| 多个内置 AI 应用 | `教研问答` / `教案生成` / `材料摘要` / `学情分析`，各自绑定不同模板、技能与 MCP 工具 |
| 提示词模板 | `prompt_templates` 表：system + user 模板 + `{{变量}}`，渲染后原样作为 messages 发出 |
| 知识库检索 | 按会话班级检索切片，取 top-k；跨班内容不进入候选集 |
| 内置 Skill + 上传 | `skills` 表；内置「引用校验 / 教研文风 / 结构化输出」，支持上传 `.md` |
| 外部工具 / MCP | stdio + JSON-RPC 客户端；仓库自带 `bin/mcp-demo`（word_count / text_stats） |

### 关键接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/apps` | 应用列表（含模板、技能、MCP 绑定） |
| GET | `/api/templates` | 提示词模板 |
| GET | `/api/skills` · POST `/api/skills` | 技能列表 / 上传 `.md`（教师） |
| GET | `/api/mcp/servers` · `/api/mcp/servers/{id}/tools` | MCP 服务器 / 现场拉取工具 schema |
| POST | `/api/chat` | 执行一次应用对话（检索 → 模板 → 技能 → 工具 → 模型） |
| GET | `/api/llm-calls` · `/api/llm-calls/{id}` | 调用记录 / 某次调用的**完整请求体与返回体** |

### 每次 LLM 调用都可回放

`llm_calls` 表保存 `request_json`（实际发给 `/chat/completions` 的完整 body）、`response_json`（网关原始返回），
以及 `kb_chunks` / `kb_chars` / `skill_chars` / `tool_rounds` / `round_index` 等计量字段。
页面上的「本次对话发给 LLM 的原始报文」直接读取 `GET /api/llm-calls/{id}`，不含任何手工转写。

```bash
# 查看最近一次调用的完整请求 / 返回
curl -s -b cookie.jar http://localhost:8080/api/llm-calls/1 | python3 -m json.tool
```

### 提示词模板 / 技能 / 工具如何进入请求

- **模板**：渲染后的 system 与 user 文本原样放进 `messages`；
- **技能**：启用技能的 SKILL.md **全文**追加到 system 消息末尾（总长上限 12000 字）；
- **MCP 工具**：`tools/list` 的 schema 原样转成 OpenAI function schema，放进请求的 `tools` 字段；
  模型返回 `tool_calls` 后由平台执行工具，把 `assistant(tool_calls)` 与 `tool(结果)` 追加进 messages 再请求一次。

## 作业主线（迭代 4）

- 教师发布作业（标题 / 要求 / 截止时间）；学生截止前提交或覆盖重交（唯一键 `assignment_id+student_id`，
  重交重置 AI 批改、教师改分保留），在同一事务内加入异步批改队列：「作业批改」技能 + 本班知识库上下文。
- 批改输出严格按 `分数：N`（首行）+ 评语；**解析不出分数不落 `ai_score`**，状态记 `grading_failed` 供人工处理——
  宁可暴露失败，不接受模型声称完成。
- 教师可改分（覆盖 AI 分、记录改分人）；有效分数 = 教师分（若有）否则 AI 分。
- 判错（有效分 < `GRADING_PASS_SCORE`，默认 60）的提交可调用「错题讲解」技能生成按错因的讲解并缓存。
- 三项内置技能 `solve-guide` / `assignment-grading` / `mistake-explain` 支持启用 / 停用；
  停用批改技能后提交落库但置 `grading_failed`，重新启用后任务恢复——启停链路的失败语义可验收。

## 流式会话（迭代 4）

`POST /api/chat/stream` 以 SSE 帧（`meta` → `delta* → done`/`error`）返回应用对话。
无 MCP 工具的应用逐 token 推送；带工具的应用先跑完非流式工具循环、最终答案一帧下发
（`meta.final_streamed=false`，见 change 的 design D4）。
流式调用与非流式同样把完整请求 / 累计响应落 `llm_calls` 可回放；nginx 已为该路径关闭代理缓冲并放宽读超时。

## 异步批改（迭代 5）——数据库消息队列

提交接口只做三件事：校验、落库、入队，立即返回 202 + `job_id`（LLM 延迟不再影响提交接口）。
进程内 worker 每 500ms 用 `SELECT ... FOR UPDATE SKIP LOCKED` 租约取任务执行批改；
失败重试至 3 次后置 `failed`，提交记 `grading_failed`；卡死 running 任务 10 分钟后自动回收。

为什么是 DB 队列而不是 Redis/RabbitMQ——它满足课程对消息队列的全部验收要点，
且不引入新基础设施；将来替换时只动 `internal/jobs` 存储层：

| 队列价值 | DB 队列实现 | 真实 MQ 对应物 |
| --- | --- | --- |
| 解耦 | 提交立即 202，批改由 worker 消费 | 生产者 / 消费者进程分离 |
| 削峰 | `jobs` 表缓冲突发提交 | 队列深度缓冲 |
| 可靠 | 行持久化，重启不丢 | 消息持久化 |
| 重试 | attempts ≤ 3 回 pending，final → failed | retry / DLQ |
| 幂等消费 | 相同内容复用当前任务；按提交 revision 条件写回，旧结果不能覆盖新答案 | 不承诺外部模型只调用一次 |
| 有序性 | id 自增 + 单消费者循环 | 分区有序 |

前端轮询 `GET /api/jobs/{id}`（1s × 至 45s），完成自动回显分数与评语。

## 可查询审计（迭代 5）

`audit_logs` 记录关键动作：登录成败、上传、跨班拒绝、发布、提交、批注入队/完成/失败、教师改分、
技能启停、配置修改。审计是旁路证据：**写入失败只记日志，绝不阻断业务**。
`GET /api/audit`（仅教师、仅本班 + 未分班事件如登录失败）支持动作/结果过滤，每页 50 条；
跨班越权事件记在尝试者所在班级，A 班教师看不到 B 班动作，边界与业务数据一致。

## 混合检索与助手配置（迭代 6）

- `POST /api/search` 新增 `mode`：`keyword`（MySQL ngram `MATCH AGAINST`）、`vector`（现有余弦相似度）、
  `hybrid`（两路 RRF 融合，k=60，不带量纲加权——只按名次融合；双路命中的切片升位）。
  省略 `mode` 按 hybrid；两路都在 SQL 层先按班级过滤、应用层二次断言，**三种 mode 的跨班结果都必须为空**。
- 评测：`MODE=keyword|vector|hybrid ./scripts/eval-retrieval.sh` 对同一份用例集评测三种模式。
- 助手配置（仅教师，全部写审计 `config.updated`/`skill.toggled`）：编辑模板正文（必须保留 `{{question}}`）、
  应用参数（模型 / temperature / max_tokens / top_k）、技能启停。修改即时生效于后续请求，
  `llm_calls` 原始报文可回放证明。

## 接口一览

| 方法 | 路径 | 鉴权 | 成功 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/health` | 公开 | 200 | — |
| POST | `/api/login` | 公开 | 200 + Set-Cookie | 401（统一文案，含锁定期） |
| POST | `/api/logout` | 会话 | 204 | 401 |
| GET | `/api/me` | 会话 | 200 | 401 |
| GET | `/api/materials` | 会话 | 200（仅本班） | 401 |
| POST | `/api/materials` | 教师 | 201 | 401 / 403 / 400 / 413 |
| GET | `/api/materials/{id}` | 会话 | 200（本班） | 401 / 404 |
| GET | `/api/materials/{id}/file` | 会话 | 200（附件） | 401 / 404 |
| POST | `/api/search` | 会话 | 200（仅本班片段 + 溯源，`mode=keyword\|vector\|hybrid`） | 401 / 400 / 503 |
| POST | `/api/chat` · `/api/chat/stream` | 会话 | 200（一次性 / SSE meta+delta+done） | 401 / 400 / 404 |
| GET | `/api/apps` · `/api/apps/{id}` | 会话 | 200 | 401 / 404 |
| PATCH | `/api/apps/{id}` | 教师 | 200（参数即时生效） | 401 / 403 / 400 / 404 |
| GET | `/api/templates` | 会话 | 200 | 401 |
| PATCH | `/api/templates/{id}` | 教师 | 200（须保留 `{{question}}`） | 400 / 403 / 404 |
| GET | `/api/skills` · POST `/api/skills` | 会话 / 教师 | 200 / 201（`.md`） | 401 / 403 / 400 |
| POST | `/api/skills/{id}/{enable\|disable}` | 教师 | 200 | 401 / 403 / 404 |
| GET | `/api/mcp/servers` · `/api/mcp/servers/{id}/tools` | 会话 | 200 | 401 / 404 / 502 |
| GET | `/api/llm-calls` · `/api/llm-calls/{id}` | 会话 | 200 | 401 / 404 |
| GET | `/api/assignments` | 会话 | 200（仅本班；教师附提交数，学生附自己状态） | 401 |
| POST | `/api/assignments` | 教师 | 201 | 401 / 403 / 400 |
| POST | `/api/assignments/{id}/submit` | 学生 | 202（`job_id` + `status=grading`） | 401 / 403 / 404 / 400（deadline） |
| GET | `/api/assignments/{id}/submissions` | 教师 | 200 | 401 / 403 / 404 |
| GET | `/api/submissions/{id}` | 会话 | 200（学生只能看自己的，否则同形 404） | 401 / 404 |
| POST | `/api/submissions/{id}/grade` | 教师 | 200（覆盖 AI 分 + 记录改分人） | 401 / 403 / 400 / 404 |
| POST | `/api/submissions/{id}/explain` | 会话 | 200（低于阈值才可，结果缓存） | 400（skill_disabled / not_mistaken） |
| GET | `/api/jobs/{id}` | 会话 | 200（学生只能看自己的任务） | 401 / 404 |
| GET | `/api/audit` | 教师 | 200（仅本班，动作/结果过滤分页） | 401 / 403 |

## 快速开始（Docker Compose，标准启动方式）

```bash
cp .env.example .env
# 填写 SESSION_SECRET、JWT_SECRET、DB_ROOT_PASSWORD、DB_PASSWORD、三个 SEED_*_PASSWORD、CHAT_API_KEY
# 生成密钥示例：openssl rand -hex 32

docker compose up --build -d
docker compose ps
# 打开 http://localhost:8080
```

**生产（公网）部署**：见 `docs/deploy-prod.md`（域名 / 证书 / 生产 nginx / 安全勾选项）。

只有 **web** 映射宿主端口（默认 8080）；`db` 不映射 3306，`api` 不单独暴露。
数据放在 volume 里：`docker compose down` 后再 `up -d`（**不加 `-v`**）数据仍在；`-v` 只用于主动重置。

预置账号（口令来自 `.env` 中的 `SEED_*_PASSWORD`）：

| 账号 | 角色 | 班级 |
| --- | --- | --- |
| `teacher_a` | 教师 | A 班 |
| `student_a1` | 学生 | A 班 |
| `student_b1` | 学生 | B 班 |

登录页：`http://localhost:8080/`　存活探针：`http://localhost:8080/health`（无需登录）

## 本机裸机运行（没有 Docker 时用于验证）

```bash
brew install go mysql nginx && brew services start mysql

mysql -u root -e "CREATE DATABASE IF NOT EXISTS campusclaw CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'campusclaw_user'@'127.0.0.1' IDENTIFIED BY '<你的口令>';
GRANT ALL PRIVILEGES ON campusclaw.* TO 'campusclaw_user'@'127.0.0.1'; FLUSH PRIVILEGES;"

cp .env.example .env   # 把 DB_HOST 改成 127.0.0.1
set -a && source .env && set +a
(cd backend && go build -o ../bin/server ./cmd/server && ../bin/server &)

(cd frontend && npm install && npm run build)
nginx -c "$PWD/deploy/nginx.local.conf" -p "$PWD/"
# 打开 http://localhost:8088
```

`deploy/nginx.local.conf` 与容器内的 `deploy/nginx.conf` 规则一致，只是监听端口与上游地址换成本机地址。

## 测试

```bash
make tools
export TEST_MYSQL_DSN='root@tcp(127.0.0.1:3306)/?parseTime=true'
make check              # gofmt / vet / race / 真实 MySQL / 覆盖率 / 前端构建
make check-security     # 密钥扫描 / Go 可达漏洞 / npm audit / 越权反例
make check-performance  # 提交、查询、检索的 1/5/20 并发测量
```

测试账号须可创建和删除测试数据库；每个用例只清理其随机命名的临时库。
未提供数据库时验收命令直接失败，不把跳过的集成测试当作通过。
最终六节报告见 [report.md](report.md)，审查与原始证据索引见 [reports/](reports/)。
本机独立演示：`python3 scripts/local-demo.py up --build --monitoring`，访问
`http://127.0.0.1:18088`；演示口令仅适用于此本机环境，不能用于公网部署。

| 包 | 覆盖内容 |
| --- | --- |
| `internal/auth` | 口令哈希与统一错误、登录限流与锁定期 |
| `internal/config` | 必填项缺失、非法配置、默认值 |
| `internal/kb` | 分块覆盖全文（含标题密集的回归用例）、嵌入确定性、向量编解码 |
| `internal/materials` | 扩展名白名单、路径穿越、标题提取 |
| `internal/llm` | 请求体字段、tools 原样发送、原始请求/响应字节、网关错误 |
| `internal/mcp` | 对真实 MCP 演示服务器完成 initialize → tools/list → tools/call |
| `internal/chat` | 模板渲染、检索上下文与出处编号、参数切分 |
| `internal/answer` | 提示词只带证据、摘录式回答带 `[n]`、无依据文案 |
| `internal/llm`（流式） | SSE chunk 逐帧解析、[DONE] 终结、网关错误状态与流内 error |
| `internal/assignments` | 首行分数解析（正常/缺行/越界/零满分）、失败保留原文 |
| `internal/jobs` | `TerminalError` 不可重试的包装识别；真实 MySQL 集成测试（env `TEST_MYSQL_DSN`）覆盖入队幂等、租约-重试-失败状态机 |
| `internal/search`（RRF） | 双路命中升位、单路保留、去重、空输入 |
| `internal/server` | SKILL.md 元信息解析（frontmatter / 标题 / 文件名回退）、id 规整、模板占位符校验 |

## 安全说明

- 所有必填配置来自环境变量，缺 `SESSION_SECRET` 或数据库凭据时**启动失败**，不退回内置默认值；
  `.env` 不入库也不进镜像，`.env.example` 列出全部必填项。
- 口令以 bcrypt 存储；会话标识在服务端以「HMAC(会话 token)」形式保存。
- 上传白名单 `.txt` / `.md`，存储名由服务端生成，客户端文件名只作展示标题。
- 上传目录只挂载到 api，Nginx 侧显式 `location /uploads/ { return 404; }`。
- 认证失败统一文案并对「用户名 + 客户端 IP」限流；锁定期的响应与凭据错误一致，不用 429 暴露账号存在。
- Markdown 渲染不解析内联 HTML，材料里的 `<script>` 只以文本呈现。

## 相关文档

- `homework/0923-文件下载权限/作业-0923-文件下载是否需要权限.md`：文件下载权限的分析与截图证据
- `docs/iteration-1.md`：迭代说明与四项设计决策（ADR）
- `docs/evidence.md`：主路径与失败路径的验收证据
- `docs/deploy-prod.md`：生产部署操作书（域名 / 证书 / 安全勾选项）
- `openspec/`：六套变更的 proposal / design / tasks / delta spec，均已归档 `changes/archive/`，
  五大能力快照在 `specs/`（auth-upload / kb-retrieval / assignment-grading / async-grading / hybrid-search）
- `eval/retrieval-cases.json`：检索质量门禁用例（`MODE=` 三种模式跑）
