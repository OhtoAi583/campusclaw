# CampusClaw 大作业交付报告

日期：2026-12-07。产品：按班级隔离的教研与学习助手。
验收依据：课程项目介绍、第 10 课任务清单、第 11 课展示与复盘要求。

## 1. 产品与完成范围

面向教师和学生，提供材料上传与引用检索、技能驱动的解题引导、作业发布与
异步批改及错题讲解三条主线；教师可改分、管理技能并查询审计。
Go / MySQL / React，RAG、模型网关、技能和 MCP 工具已有实现。
本机独立演示：<http://127.0.0.1:18088>，账号 `teacher_a` / `student_a1` /
`student_b1`，演示口令 `CampusDemo2026!`。公网环境暂缺，因此不声明全部验收完成。

## 2. AI 产物与工程约束

Harness 为 Codex；除代码与 OpenSpec 外，AI 产物包括回归测试与故障注入、
四份审查记录、负载测量、监控告警配置、部署操作书和本报告。
[AGENTS.md](AGENTS.md) 将入口、业务、数据库、共享函数、异常、安全、性能
七类审查绑定到命令与判据。[验收矩阵](reports/acceptance-matrix.md) 区分自动化覆盖
与尚需真实用户判断的教学质量。人为边界：不编造反馈，不将作者自审当独立审查。

## 3. 审查与修复

[审查 1](reports/review-01.md)：入队失败残留提交、20 次相同提交生成 20 个任务，
改为事务和版本去重；[审查 2](reports/review-02.md)：旧模型响应可能覆盖新答案，
改为 revision 条件写回且保留教师分；[审查 3](reports/review-03.md)：补全容器密钥
传递、MCP、CA、readiness，修复依赖风险；[审查 4](reports/review-04.md)：刷新令牌
并发复用及模型调用记录越权，补事务与班级/用户过滤。均有实际代码或脚本依据。

## 4. 风险与验证

[并发](reports/risk-concurrency.md)：20 次同内容请求只产生一个任务，旧批改不能
覆盖新提交；[事务](reports/risk-transaction.md)：首次入队和覆盖提交失败均完整回滚；
[越权](reports/risk-authz.md)：跨班材料、作业、任务、模型记录不可见，学生不能改分。
[本地质量检查](reports/evidence/check.txt) 与 [安全检查](reports/evidence/security.txt)
通过；Go 无可达漏洞、npm 零漏洞、密钥扫描无发现，未覆盖的依赖路径风险如实保留。
[性能](reports/bench.md)：同条件 300 份作业、20 并发，列表 P95 从 146.46 ms 降至
17.50 ms；九组提交/查询/检索均零错误。该短测不等于生产容量评估。

## 5. 门禁与交付证据

本地与 CI 使用 `make check`、`make check-security`、`make check-performance`；
CI 用 MySQL 8 并构建带提交 SHA 的镜像。main 已启用必须通过 `quality`、管理员也
受约束、一次独立批准及讨论解决要求。[保护记录](reports/evidence/branch-protection.json)。
受控失败测试已在 [CI 运行 47754708872](https://github.com/OhtoAi583/campusclaw/actions/runs/47754708872)
被真实拦截；完整红转绿结果见 [门禁记录](reports/gate-red-green.md)。
[容器验收](reports/evidence/container.txt) 证明干净副本启动、登录、MCP 和重启持久化；
[监控演练](reports/monitoring.md) 证明真实错误率持续五分钟触发并送达本地通知。
录屏与浏览器结果见 [演示说明](reports/demo.md)。
暂缓：公网 HTTPS 验收、视频上传链接、[三名真实用户反馈](reports/feedback.md)；
独立审查仍待实际审查者完成，[草稿 PR #1](https://github.com/OhtoAi583/campusclaw/pull/1) 不自动合并。

## 6. 返工与回归规则

最初以单元测试通过推断交付就绪，实际故障注入揭示提交与队列未原子化，容器中
还缺运行依赖。返工先写失败测试，再修事务与镜像，并把同一命令放进 CI。
压测第一轮因测试连接池频繁建连出现 32 次检索错误，调整池配置后用相同条件重测
优化前后，未掩盖失败。新增规则：无真实数据库不得把跳过当通过；模型异步写回
必须携带版本；所有模型证据接口必须从服务端会话限定班级与所有者；上线、反馈和
独立批准必须有真实记录。剩余教学质量判断由真实使用者完成。
