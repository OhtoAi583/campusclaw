package assignments

import "testing"

// 解析"首行分数 + 余下评语"的约定输出，以及所有必须拒绝的形状（design D2）。
func TestParseGrading(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantOK    bool
		wantScore int
		wantFeed  string
	}{
		{name: "标准输出", raw: "分数：85\n评语：整体上…", wantOK: true, wantScore: 85, wantFeed: "评语：整体上…"},
		{name: "半角冒号", raw: "分数: 60\n不错", wantOK: true, wantScore: 60, wantFeed: "不错"},
		{name: "允许空格", raw: "分数 : 90\n好", wantOK: true, wantScore: 90, wantFeed: "好"},
		{name: "满分与零分", raw: "分数：100", wantOK: true, wantScore: 100, wantFeed: "（模型未给出评语）"},
		{name: "越界分数", raw: "分数：120\n超了", wantOK: false},
		{name: "无分数行", raw: "评语只有一句", wantOK: false},
		{name: "分数行不在首行", raw: "先说结论\n分数：70", wantOK: false},
		{name: "空输出", raw: "  ", wantOK: false},
		{name: "首行带前后空白", raw: "\n分数：77\n可以", wantOK: true, wantScore: 77, wantFeed: "可以"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			score, feed, ok := ParseGrading(tc.raw)
			if ok != tc.wantOK {
				t.Fatalf("ok=%v，期望 %v；score=%d feed=%q", ok, tc.wantOK, score, feed)
			}
			if !ok {
				return
			}
			if score != tc.wantScore {
				t.Fatalf("score=%d，期望 %d", score, tc.wantScore)
			}
			if feed != tc.wantFeed {
				t.Fatalf("feed=%q，期望 %q", feed, tc.wantFeed)
			}
		})
	}
}

// 拒绝的输出也必须保留原文作为 feedback 返回（供教师人工查看），但不落分数。
func TestParseGradingFailureKeepsRaw(t *testing.T) {
	_, feed, ok := ParseGrading("模型直接输出了大段评语")
	if ok {
		t.Fatal("无分数行必须拒绝")
	}
	if feed != "模型直接输出了大段评语" {
		t.Fatalf("失败时原文应保留: %q", feed)
	}
}
