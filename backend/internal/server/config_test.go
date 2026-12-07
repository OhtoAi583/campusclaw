package server

import "testing"

// 模板必须保留核心占位符（question），否则渲染静默产出空问题（change add-hybrid-search-config 的设计 D4）。
func TestValidateTemplatePlaceholders(t *testing.T) {
	cases := []struct {
		name       string
		system     string
		user       string
		wantReject bool
	}{
		{name: "user 里带 question", system: "你是助手", user: "问题：{{question}}", wantReject: false},
		{name: "system 里带 question", system: "从 {{question}} 里抽取", user: "文档放这", wantReject: false},
		{name: "都不带", system: "回答好吧", user: "给我答", wantReject: true},
		{name: "空模板", system: "", user: "", wantReject: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTemplatePlaceholders(tc.system, tc.user)
			if tc.wantReject && err == nil {
				t.Fatal("应拒绝但通过了")
			}
			if !tc.wantReject && err != nil {
				t.Fatalf("应通过但被拒绝: %v", err)
			}
		})
	}
}
