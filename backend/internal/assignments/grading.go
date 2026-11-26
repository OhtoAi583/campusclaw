package assignments

import (
	"regexp"
	"strconv"
	"strings"
)

// 分数行约定见 design D2："分数：85"（全角冒号为主，兼容半角）。
var scoreLine = regexp.MustCompile(`^分数\s*[：:]\s*(\d{1,3})\s*$`)

// ParseGrading 从模型输出解析分数与评语。
// 第一行必须是"分数：N"（0–100），余下全部作为评语；
// 解析不出则返回 ok=false，调用方不得把原文落进分数列。
func ParseGrading(raw string) (score int, feedback string, ok bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, "", false
	}
	lines := strings.SplitN(text, "\n", 2)
	m := scoreLine.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if m == nil {
		return 0, text, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 0 || n > 100 {
		return 0, text, false
	}
	feedback = ""
	if len(lines) == 2 {
		feedback = strings.TrimSpace(lines[1])
	}
	if feedback == "" {
		feedback = "（模型未给出评语）"
	}
	return n, feedback, true
}
