# 验收证据：迭代 4–6（作业主线 / 流式 / 异步 / 审计 / 混合检索 / 配置编辑）

所有命令均在 `http://localhost:8088`（Nginx → Go → MySQL 裸机链路，与容器链路规则一致）上实测，
时间为 2026-11-26。`<口令>` 来自 `.env`，不写进文档。

## 一、作业主线（迭代 4 的提交→批改→改分→错题讲解）

### 1. 教师发布

```
POST /api/assignments  → 201
{"id":1,"class_id":1,"title":"语文阅读课导入设计","deadline":"...+08:00",...,"closed":false}
```

### 2. 失败路径优先验证（先于主路径）

| 场景 | 期望 | 实测 |
| --- | --- | --- |
| B 班学生向 A 班作业提交 | 404 同形 | `{"error":"not_found"}` [404] ✔ |
| 学生发布作业 | 403 | `{"error":"forbidden"}` [403] ✔ |
| 未登录访问作业接口 | 401 | `{"error":"unauthorized"}` [401] ✔ |
| 截止时间在过去 | 400 | `{"error":"invalid_deadline"}` [400] ✔ |

### 3. 学生提交 → AI 批改（迭代 4 同步路径，耗时 2.3s）

```
POST /api/assignments/1/submit → 201
{"status":"graded","ai_score":62,
 "ai_feedback":"总体判断：导入有情境和问题，方向对，但未按要求结合本班教研材料说明设计意图……
  一、未引用本班导入案例（情境图引发预测、教师只提问不评价、先收集预测再精读验证）……"}
```

评语引用了本班教研材料的具体做法，说明知识库上下文确实进入了批改请求（llm_calls 可回放完整报文）。

### 4. 教师改分与权限

```
POST /api/submissions/1/grade {"score":70} → 200  {"score":70,"effective_score":70,"graded_by":1}
POST （学生改分）→ 403 {"error":"forbidden"} ✔
```

### 5. 错题讲解 + 缓存

```
POST /api/submissions/1/explain → 200（2.4s 生成）
"**错因定位**：审题偏差 + 文本理解有误——你写的是"我的导入怎么设计"，但题目要的是"结合本班教研材料说明设计意图"……"
第二次请求：0.03s 返回同一份文本（md5 一致）→ 命中缓存，未再调模型 ✔
```

### 6. 覆盖重交：AI 批改重置，教师改分保留

```
重交后：{"status":"graded","ai_score":72,"score":55,"effective_score":55}  ✔
```

## 二、流式会话（迭代 4）

```
POST /api/chat/stream {"app_id":"kb-qa",...} → 200 text/event-stream
event: meta → 189 个 event: delta（逐 token）→ event: done（聚合答案 + citations + llm_call_ids）
```

- 有 MCP 工具的应用（data-analysis）：meta → 1 个 delta（整帧答案，工具循环先跑完）→ done，`final_streamed=false` ✔
- 未登录：`{"error":"unauthorized"}` [401] ✔
- 修复记录：`httpx.Log` 的 statusWriter 原本不透传 `http.Flusher`，导致 SSE 中间里 503——已补 `Flush()` 透传。

## 三、异步批改（迭代 5）

```
POST /api/assignments/1/submit → 202（18ms） {"job_id":6,"status":"grading","submission_id":1}
轮询 GET /api/jobs/6：grading → succeeded（约 4s 后）
提交详情：status=graded, ai_score=72，教师分 55 保留 ✔
```

队列集成测试（真实 MySQL，`JOBS_TEST_DSN`）：

```
--- PASS: TestEnqueueIdempotent        # dedupe_key 幂等
--- PASS: TestLeaseRetryFailStateMachine  # pending→running→重试回pending→上限failed
--- PASS: TestSucceedNotReLeased
```

## 四、可查询审计（迭代 5）

教师 `GET /api/audit`：total=5 → 登录后动作持续增加：`assignment.submit`、`grading.enqueue`、`grading.done`、`grade.override`、`config.updated`、`skill.toggled`，每条带 actor / result / detail / ip。
学生访问：`403` ✔。跨班读材料：`material.read_denied`（记在攻击者班级 B；A 班教师按班级边界不可见）✔。
登录错误口令：`login.fail`（未分班事件，教师可见）✔。

## 五、混合检索（迭代 6）

```
mode=keyword：hits 5，top-1 命中本班材料（ngram 相关度 4.98）
mode=vector ：hits 2（阈值过滤后），top-1 命中（cos 0.324）
mode=hybrid ：hits 5，top-1 为两路融合的 RRF 分（0.0328）✔
非法 mode：400  ✔
B 班学生三路检索 A 班专属标题：0（隔离）✔
```

隔离用例（`eval-retrieval.sh` 三种 mode 各跑一遍）：

```
MODE=keyword：命中率 5/5 = 100%（阈值 80%），隔离用例全部通过 ✔
MODE=vector ：同上 ✔
MODE=hybrid ：同上 ✔
```

## 六、助手配置编辑（迭代 6）

```
PATCH /api/templates/tpl-kb-qa（教师）→ 200
下一次对话的 llm_calls 原始报文：system 正文开头已为新模板（"教师定制版"），
请求中带 PATCH 后的 temperature=0.5 / max_tokens=600 ✔
学生 PATCH → 403；去掉 {{question}} 占位符 → 400 ✔
```

技能启停链路：停用 `assignment-grading` → 提交后任务置 `grading_failed`（评语："批改技能已停用，待教师启用后重批"）→
重新启用 → 重新提交 → `graded 35` ✔（恢复分数低是因为测试提交质量故意投低分）

审计中可见全部 `config.updated` 与 `skill.toggled` 记录 ✔。
（验证完成后模板与应用参数已改回原值。）
