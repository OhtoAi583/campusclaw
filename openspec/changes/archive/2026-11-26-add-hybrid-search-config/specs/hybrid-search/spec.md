# hybrid-search（新增）

## ADDED Requirements

### Requirement: 关键字召回

本班检索 SHALL 支持 `mode=keyword`：用 ngram 全文索引做匹配，只在本班切片内召回，命中结果带与向量路一致的溯源字段。

#### Scenario: 术语命中

- **GIVEN** A 班材料含「情境图」
- **WHEN** 本班用户以 `mode=keyword` 检索「情境图」
- **THEN** 命中对应切片，带材料 id、块序号与字符区间

#### Scenario: 跨班不泄漏

- **WHEN** A 班用户以任一 mode 检索只存在于 B 班材料的词
- **THEN** 结果为空

### Requirement: 混合召回

`mode=hybrid` SHALL 对关键字与向量两路命中做 RRF 融合排序：两路都命中的切片排在单路命中之前，单路命中保留。

#### Scenario: 双路命中升位

- **GIVEN** 某切片在关键字与向量两路都排前
- **WHEN** hybrid 检索
- **THEN** 该切片出现在融合结果首位

#### Scenario: 模式改用 vector 不受影响

- **WHEN** `mode=vector` 检索
- **THEN** 结果与迭代 2 向量路一致

### Requirement: 配置编辑受权限与审计约束

教师 SHALL 能编辑提示词模板正文、应用参数与技能启停；学生一律 403；每次修改 SHALL 写审计并即时生效于后续请求。

#### Scenario: 教师编辑模板

- **WHEN** 教师 PATCH 模板的 system_template
- **THEN** 返回 200；下一次对话的请求报文中 system 为新内容（llm_calls 可回放）；审计有 `config.updated`

#### Scenario: 学生编辑被拒

- **WHEN** 学生调用任一配置编辑接口
- **THEN** 返回 403

#### Scenario: 技能启停生效于批改链路

- **GIVEN** `assignment-grading` 被停用
- **WHEN** 新一批改任务执行
- **THEN** 提交为 `grading_failed`；重新启用后新任务恢复正常

#### Scenario: 模板必须保留核心占位符

- **WHEN** 教师提交的新模板不含 `{{question}}`
- **THEN** 返回 400，且不写库
