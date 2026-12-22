// 占位符脱敏器：把企业名/金额/日期/信用代码替换为占位符送审，
// 返回结果后映射回原文。L1（脱敏校对）的基础设施——隐私零暴露。
package llm

import (
	"regexp"
	"sort"
	"strings"
)

// Mapping 是一条占位符 → 原文的映射。
type Mapping struct {
	Placeholder string
	Original    string
}

var (
	reUSCC   = regexp.MustCompile(`[0-9A-Z]{18}`)
	reDate   = regexp.MustCompile(`\d{4}年\d{1,2}月(?:\d{1,2}日)?`)
	reAmount = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?\s*(?:万元|元)`)
)

// Desensitize 把文本中的敏感要素替换为占位符。
// orgNames 为已知机构名（按长度降序匹配，避免子串误替换）。
func Desensitize(text string, orgNames []string) (string, []Mapping) {
	var mapping []Mapping
	counter := map[string]int{}
	replace := func(kind, original string) string {
		counter[kind]++
		return "{" + kind + strconvItoa(counter[kind]) + "}"
	}
	names := append([]string(nil), orgNames...)
	sort.Slice(names, func(a, b int) bool { return len(names[a]) > len(names[b]) })

	masked := text
	for _, n := range names {
		n = strings.TrimSpace(n)
		if len([]rune(n)) < 4 {
			continue
		}
		if strings.Contains(masked, n) {
			p := replace("ORG", n)
			masked = strings.ReplaceAll(masked, n, p)
			mapping = append(mapping, Mapping{Placeholder: p, Original: n})
		}
	}
	for _, re := range []*regexp.Regexp{reUSCC, reDate, reAmount} {
		kind := "CODE"
		switch re {
		case reDate:
			kind = "DATE"
		case reAmount:
			kind = "AMT"
		}
		masked = re.ReplaceAllStringFunc(masked, func(m string) string {
			p := replace(kind, m)
			mapping = append(mapping, Mapping{Placeholder: p, Original: m})
			return p
		})
	}
	return masked, mapping
}

// Unmask 把 LLM 返回文本中的占位符还原为原文。
func Unmask(text string, mapping []Mapping) string {
	// 占位符可能被 LLM 改写大小写/空格，按编号宽松匹配
	reNum := regexp.MustCompile(`\{(ORG|CODE|DATE|AMT)\s*(\d+)\s*\}`)
	return reNum.ReplaceAllStringFunc(text, func(m string) string {
		for _, mp := range mapping {
			if strings.EqualFold(strings.NewReplacer(" ", "").Replace(mp.Placeholder), m) {
				return mp.Original
			}
		}
		return m
	})
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
