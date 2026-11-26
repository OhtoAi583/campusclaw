package platform

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
)

type seedTemplate struct {
	id, name, description, system, user, vars string
}

type seedApp struct {
	id, name, description, icon, templateID string
	kbEnabled                               bool
	kbTopK                                  int
	skills                                  []string
	mcpServers                              []string
}

// builtinSkills 是内置技能。技能正文会**完整**注入 system prompt（有长度上限），
// 这正是验收要点之一：绑定的技能全部内容都会随请求传给模型。
var builtinSkills = []struct {
	id, name, description, body string
}{
	{
		id: "cite-check", name: "引用校验",
		description: "要求每条结论标注出处编号，不得编造来源",
		body: `# 引用校验

## 何时使用
任何基于材料的回答都必须启用。

## 规则
1. 每一条事实性结论后面必须紧跟 [编号]，编号对应用户消息里提供的材料片段序号。
2. 只能引用实际出现的片段；不得编造不存在的编号或来源。
3. 如果片段不足以支撑某个结论，直接写明「资料中未找到相关内容」，不要推测。
4. 多个片段共同支撑时写成 [1][3]。

## 输出前自检
- 逐一检查每个段落是否都有编号；
- 检查编号是否落在片段数量范围内；
- 检查是否有超出片段的推断。`,
	},
	{
		id: "teaching-style", name: "教研文风",
		description: "面向教师的书面表达与结构化输出规范",
		body: `# 教研文风

## 语气
使用面向教师的书面语，克制、具体，不堆砌形容词，不使用营销腔。

## 结构
- 结论先行：第一段直接给出判断；
- 层次清晰：使用二级标题与有序列表；
- 每条建议要可执行：写清「做什么、怎么做、做到什么程度」。

## 禁止
- 不使用「赋能」「抓手」「闭环」等空泛词；
- 不给与学生年龄不符的活动设计。`,
	},
	{
		id: "solve-guide", name: "解题引导",
		description: "不给最终答案，用提问引导学生自己完成解题",
		body: `# 解题引导

## 何时使用
学生提问求解题、作业辅导时使用。

## 规则
1. 不直接给完整答案；先看学生卡在哪一步，再给下一步的提示。
2. 每次回答最多给一个关键提示 + 一个追问问题，引导学生自己写出答案。
3. 提示要具体到这一步「看什么、想什么、写什么」。
4. 学生给出错误思路时，指出矛盾点但不替他改正，让他自己发现。
5. 学生独立完成最终步骤后，做 2–3 句的要点回顾。

## 禁止
- 不在第一次回复中给出最终答案或完整解题过程；
- 不使用超出学生年级的方法。`,
	},
	{
		id: "assignment-grading", name: "作业批改",
		description: "按固定格式给出分数与评语，只依据题目要求与学生作答",
		body: `# 作业批改

## 何时使用
对学生提交的作业作答进行评分时使用，必须启用。

## 输出格式（严格遵守）
第一行必须是：分数：N（N 为 0-100 的整数，不含其它文字或单位）
第二行起为评语。

## 评语规则
1. 先给一句总体判断；
2. 指出 1-3 处具体错误或不完善之处，每处写明「错在哪、应该是什么」；
3. 给出 1 条可执行的改进建议；
4. 评语不超过 200 字。

## 评分锚点
- 90-100：完整且准确，有自己的分析；
- 75-89：基本完整，个别细节有误；
- 60-74：主要结论正确，推理有明显缺陷；
- 40-59：部分正确，关键步骤缺失；
- 0-39：基本错误、答非所问或大量抄袭题目原文。

## 禁止
- 不给与作答无关的分数（如同情分）；
- 不编造学生没写的内容来扣分或加分；
- 题目材料中没有依据的正确性判断一律不下。`,
	},
	{
		id: "mistake-explain", name: "错题讲解",
		description: "按错因组织讲解，不写完整标准答案",
		body: `# 错题讲解

## 何时使用
对判错的作业提交生成讲解时使用。

## 输出结构
1. 错因定位：一句话说清是哪一步错了（概念混淆 / 方法误用 / 计算错误 / 审题偏差）；
2. 正确路径：给出正确思路的关键步骤，每步一行，最多 3 步；
3. 举一反三：给一道同类型的变式提示（不出完整题）；
4. 一句鼓励。

## 规则
- 讲解面向该学生的错因，不做通用知识点罗列；
- 不写完整标准答案，保留学生自己完善的空间；
- 引用的依据必须来自题目材料或批改评语，不编造评分标准。`,
	},
	{
		id: "outline", name: "结构化输出",
		description: "先结论、后要点的输出骨架",
		body: `# 结构化输出

## 骨架
1. 一句话结论
2. 3–5 条要点（每条一行，带 [编号]）
3. 一句使用建议

## 约束
- 总长度不超过 300 字；
- 要点之间不重复；
- 不输出与问题无关的背景铺垫。`,
	},
}

var seedTemplates = []seedTemplate{
	{
		id: "tpl-kb-qa", name: "教研问答模板",
		description: "在本班材料范围内回答问题，逐条标注出处",
		system: `你是 CampusClaw 教研助手，服务于 {{class_name}}。
只依据用户消息中提供的本班材料片段作答；片段不足以回答时，直接说明「资料中未找到相关内容」。
回答中的每条事实性结论必须用 [编号] 标注出处，不得编造来源。`,
		user: `## 本班材料片段
{{context}}

## 用户问题
{{question}}`,
		vars: "class_name,context,question",
	},
	{
		id: "tpl-lesson-plan", name: "教案生成模板",
		description: "依据本班材料生成结构化教案",
		system: `你是 CampusClaw 备课助手，服务于 {{class_name}}。
只依据提供的本班材料片段设计教案，不要引入片段之外的知识。
输出结构固定为：教学目标 / 教学重难点 / 教学流程（表格） / 板书设计 / 分层作业。
每条设计意图后用 [编号] 标注依据。`,
		user: `## 课题
{{question}}

## 本班材料片段
{{context}}`,
		vars: "class_name,context,question",
	},
	{
		id: "tpl-summary", name: "材料摘要模板",
		description: "把本班材料压缩为可引用的要点",
		system: `你是 CampusClaw 材料摘要助手，服务于 {{class_name}}。
把提供的材料片段压缩为 3–5 条要点，每条要点后标注 [编号]。
只做摘要，不做评价，不补充片段之外的信息。`,
		user: `## 待摘要材料片段
{{context}}

## 摘要要求
{{question}}`,
		vars: "class_name,context,question",
	},
	{
		id: "tpl-analysis", name: "学情分析模板",
		description: "先调用工具统计，再给出学情分析",
		system: `你是 CampusClaw 学情分析助手，服务于 {{class_name}}。
需要统计类信息时先调用提供的工具，再基于工具结果与材料片段给出分析。
每条结论后用 [编号] 标注材料依据；工具结果单独标注为「工具结果」。`,
		user: `## 本班材料片段
{{context}}

## 分析需求
{{question}}`,
		vars: "class_name,context,question",
	},
	{
		id: "tpl-grading", name: "作业批改模板",
		description: "按固定格式对作业作答评分并写评语",
		system: `你是 CampusClaw 作业批改助手，服务于 {{class_name}}。
只依据题目要求、学生作答与本班材料片段评分，不给同情分也不编造内容。
输出格式严格遵守：第一行"分数：N"（0-100 整数），第二行起为评语。`,
		user: `## 题目要求
{{question}}

## 学生作答
{{answer}}

## 相关本班材料片段
{{context}}`,
		vars: "class_name,question,answer,context",
	},
	{
		id: "tpl-mistake", name: "错题讲解模板",
		description: "按错因组织讲解，不写完整标准答案",
		system: `你是 CampusClaw 错题讲解助手，服务于 {{class_name}}。
面向该学生的错因讲解，不写完整标准答案，保留学生自己完善的空间。`,
		user: `## 题目要求
{{question}}

## 学生作答
{{answer}}

## 批改评语
{{feedback}}

## 相关本班材料片段
{{context}}`,
		vars: "class_name,question,answer,feedback,context",
	},
}

var seedApps = []seedApp{
	{id: "kb-qa", name: "教研问答", description: "在本班材料范围内提问，逐条给出出处", icon: "💬",
		templateID: "tpl-kb-qa", kbEnabled: true, kbTopK: 4, skills: []string{"cite-check"}},
	{id: "lesson-plan", name: "教案生成", description: "依据本班材料生成可审阅的教案", icon: "📝",
		templateID: "tpl-lesson-plan", kbEnabled: true, kbTopK: 4, skills: []string{"cite-check", "teaching-style"}},
	{id: "summary", name: "材料摘要", description: "把长材料压缩为可引用的要点", icon: "📄",
		templateID: "tpl-summary", kbEnabled: true, kbTopK: 4, skills: []string{"outline"}},
	{id: "data-analysis", name: "学情分析", description: "调用 MCP 工具统计后给出分析", icon: "📊",
		templateID: "tpl-analysis", kbEnabled: true, kbTopK: 3, skills: []string{"cite-check"}, mcpServers: []string{"demo-tools"}},
	{id: "grading", name: "作业批改", description: "按固定格式评分并写评语，配合作业主线使用", icon: "✅",
		templateID: "tpl-grading", kbEnabled: true, kbTopK: 3, skills: []string{"assignment-grading"}},
	{id: "solve-tutor", name: "解题引导", description: "不给答案，用提问引导学生自己完成解题", icon: "🧭",
		templateID: "tpl-kb-qa", kbEnabled: true, kbTopK: 4, skills: []string{"solve-guide", "cite-check"}},
}

// SeedPlatform 写入平台内置数据（幂等：先查后插，不覆盖用户改过的内容）。
func SeedPlatform(ctx context.Context, db *sql.DB) error {
	for _, t := range seedTemplates {
		if _, err := db.ExecContext(ctx, `
			INSERT IGNORE INTO prompt_templates (id, name, description, system_template, user_template, variables)
			VALUES (?, ?, ?, ?, ?, ?)`, t.id, t.name, t.description, t.system, t.user, t.vars); err != nil {
			return fmt.Errorf("写入提示词模板失败: %w", err)
		}
	}
	for _, s := range builtinSkills {
		if _, err := db.ExecContext(ctx, `
			INSERT IGNORE INTO skills (id, name, description, body, builtin, enabled, source_filename, size_chars)
			VALUES (?, ?, ?, ?, 1, 1, ?, ?)`, s.id, s.name, s.description, s.body, s.id+".md", len([]rune(s.body))); err != nil {
			return fmt.Errorf("写入内置技能失败: %w", err)
		}
	}
	// MCP 演示服务器：仓库内自带的 bin/mcp-demo，通过 stdio 通信。
	if _, err := db.ExecContext(ctx, `
		INSERT IGNORE INTO mcp_servers (id, name, command, args, builtin, enabled)
		VALUES ('demo-tools', '教研工具（MCP 演示）', 'bin/mcp-demo', '', 1, 1)`); err != nil {
		return fmt.Errorf("写入 MCP 服务器失败: %w", err)
	}
	for _, a := range seedApps {
		if _, err := db.ExecContext(ctx, `
			INSERT IGNORE INTO ai_apps (id, name, description, icon, template_id, model, temperature, max_tokens, kb_enabled, kb_top_k, sort_order)
			VALUES (?, ?, ?, ?, ?, 'deepseek-chat', 0.2, 900, ?, ?, ?)`,
			a.id, a.name, a.description, a.icon, a.templateID, a.kbEnabled, a.kbTopK, len(seedApps)); err != nil {
			return fmt.Errorf("写入 AI 应用失败: %w", err)
		}
		for _, sid := range a.skills {
			if _, err := db.ExecContext(ctx, `INSERT IGNORE INTO app_skills (app_id, skill_id) VALUES (?, ?)`, a.id, sid); err != nil {
				return fmt.Errorf("绑定技能失败: %w", err)
			}
		}
		for _, mid := range a.mcpServers {
			if _, err := db.ExecContext(ctx, `INSERT IGNORE INTO app_mcp_servers (app_id, server_id) VALUES (?, ?)`, a.id, mid); err != nil {
				return fmt.Errorf("绑定 MCP 失败: %w", err)
			}
		}
	}
	slog.Info("平台种子数据已就绪", "apps", len(seedApps), "templates", len(seedTemplates), "skills", len(builtinSkills))
	return nil
}
