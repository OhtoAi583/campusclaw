# 生产部署（公网上线）操作书

目标：把一切以来源可信、密钥不落镜像、单端口对外的形式，把 CampusClaw 部署到公网服务器。
全流程约 30 分钟，出故障时按最后的排障表定位。

## 1. 前置条件

- 一台公网服务器（1C2G 起步；MySQL 8 + Go + Nginx 三容器常驻约 1GB 内存）。
- 一个域名解析到服务器 IP（A 记录）。没有域名时可用 `nip.io` 类服务过渡（形式 `<ip>.nip.io`），
  但证书申请与严格安全审计仍以正式域名为准。
- 服务器安装 Docker 与 docker compose 插件。
- 本仓库同步到服务器（`git clone` 或 `scp -r`）。

## 2. 配置机密

在服务器上：

```bash
cd campusclaw
cp .env.example .env
openssl rand -hex 32   # 生成 SESSION_SECRET，再如法为 JWT_SECRET、DB_* 口令生成
```

按 `.env.example` 注释逐项填写，**每一个必填项都不能留空**。`.env` 只只存在于服务器本地：
不进 git、不进镜像。完整清单：

- `SESSION_SECRET` / `JWT_SECRET`（32 字节 hex）
- `DB_NAME` / `DB_USER` / `DB_PASSWORD` / `DB_ROOT_PASSWORD`
- `SEED_TEACHER_A_PASSWORD` / `SEED_STUDENT_A1_PASSWORD` / `SEED_STUDENT_B1_PASSWORD`（各自 ≥8 位）
- `CHAT_API_KEY`（DeepSeek 网关密钥；不填则问答走本地摘录、批改/讲解不可用）

## 3. 证书

两种方式选一：

1. **服务器上直接申请（推荐）**：先不启用 HTTPS，先把仓库临时跑在 80 上
   （临时用 `deploy/nginx.conf`），用 certbot 申请后到第 4 步接入：

   ```bash
   apt install certbot
   certbot certonly --standalone -d campusclaw.example.com
   # 产物在 /etc/letsencrypt/live/<域名>/
   ```

2. **已有证书**：把 `fullchain.pem` 与 `privkey.pem` 放到 `certs/`（权限 640）。

## 4. 更换为生产 nginx 配置并挂载证书

`docker-compose.yml` 的 web 服务增加证书挂载，配置文件换成生产版：

```yaml
  web:
    build: ./frontend
    image: nginx:1.27
    volumes:
      - ./deploy/nginx.prod.conf:/etc/nginx/conf.d/default.conf:ro
      - ./certs:/etc/nginx/certs:ro
    ports:
      - "80:80"
      - "443:443"
```

编辑 `deploy/nginx.prod.conf` 里的两处 `server_name <你的域名>`。

Go 侧会话 Cookie 保持 `SameSite=Lax + HttpOnly`；HTTPS 后如需 `Secure`，
在浏览器侧 cookie 明文不可逆——如答辩要求 Secure 属性，在 `httpx.SetSessionCookie` 里
加 `Secure: true` 并只随 HTTPS 部署打开即可（README 有说明）。

## 5. 启动与自检

```bash
docker compose up --build -d
docker compose ps                    # 三个服务都 healthy / running
curl -s https://campusclaw.example.com/health    # {"status":"ok"}
```

冒烟验证（每个主路径各一条）：

1. 打开 `https://<域名>` 用 `teacher_a` 登录，上传一个 `.md` 教研材料。
2. 以同一账号发一份作业（截止时间设到 1 小时后）。
3. 用 `student_a1` 登录，检索材料（`mode=hybrid`）、向助手提问（流式逐字出现）、提交作业——
   等批改完成（右上角刷新按钮 / 1–2 分钟轮询）查看分数与评语。
4. 教师端「审计」页应出现：登录、上传、发布、提交、批注入队与完成、教师改分等记录。

## 6. 检索评测门禁（可选但建议）

```bash
STUDENT_A_PW=... STUDENT_B_PW=... TEACHER_PW=... \
  BASE_URL=https://campusclaw.example.com MODE=hybrid ./scripts/eval-retrieval.sh
```

命中率 ≥80% 且隔离用例全部返回空才视为通过。

## 7. 排障表

| 表象 | 推断 | 动作 |
| --- | --- | --- |
| api 容器反复重启 | 必填环境变量缺失 | `docker compose logs api`，按「缺少必填环境变量」补 `.env` |
| 打开页面 502 | api 未 ready / nginx 未连上 | `docker compose ps` 看 api 是否 healthy |
| 登录成功立刻 401 | SESSION_SECRET 与其他副本不一致（单副本不该出现） | 确认只起了一个 api |
| 材料搜索全空 | 向量维度变了没重建 / 索引缺失 | `docker compose exec api /app/server`（自动补建）或 `./bin/reindex` |
| 提交作业一直「批改中」 | worker 未起 / 网关密钥缺失 | `docker compose logs api` 看「任务失败」；确认 `CHAT_API_KEY` |
| 流式不出字 | 反代缓冲 | 确认 `/api/chat/stream` 走了 `proxy_buffering off` 的 location |
| 审计页 403 | 当前账号是学生 | 换 `teacher_a` 登录 |

## 8. 公网必查安全项（上线前逐项勾选）

- [ ] `docker-compose` 中 `db` 不映射宿主端口、`api` 不单独暴露（默认即如此）。
- [ ] `SESSION_SECRET` / `JWT_SECRET` / DB 口令全部为新生成的随机值，不是 `.env.example` 占位值。
- [ ] HTTPS 强制（301 生效），HSTS 响应头存在：`curl -I https://<域名>`。
- [ ] `/uploads/` 直接访问返回 404（curl 验证）。
- [ ] 跨班材料读取返回同质 404（在审计页应能看到 denied 记录）。
- [ ] 登录限流生效：连续错误 5 次后同 IP+用户被锁定。
- [ ] 审计页能查到上面所有动作。
