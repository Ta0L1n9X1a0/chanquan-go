// Package validate 实现统一社会信用代码校验（GB 32100-2015 校验位）
// 与台账交叉核对、修复建议、金额勾稽检查。
// 对应 Python 参照实现 validation.py 逐条移植。
package validate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

const chars = "0123456789ABCDEFGHJKLMNPQRTUWXY"

var weights = [17]int{1, 3, 9, 27, 19, 26, 16, 17, 20, 29, 25, 13, 8, 24, 10, 30, 28}

var charIdx = func() map[rune]int {
	m := map[rune]int{}
	for i, r := range chars {
		m[r] = i
	}
	return m
}()

// ---- 校验位 ----

// Valid 统一社会信用代码整体校验（18 位）。
func Valid(code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len([]rune(code)) != 18 {
		return false
	}
	total := 0
	for i, r := range []rune(code)[:17] {
		idx, ok := charIdx[r]
		if !ok {
			return false
		}
		total += idx * weights[i]
	}
	check, ok := charIdx[[]rune(code)[17]]
	if !ok {
		return false
	}
	return (31-total%31)%31 == check
}

func allInChars(code string) bool {
	for _, r := range code {
		if _, ok := charIdx[r]; !ok {
			return false
		}
	}
	return true
}

var placeholders = map[string]bool{
	"": true, "—": true, "-": true, "–": true, "/": true,
	"无": true, "000000000000000000": true,
}

// OCR 易混字符对（限 GB32100 字符集内）。
var confusion = map[[2]rune]bool{
	{'A', 'D'}: true, {'D', 'A'}: true, {'8', 'B'}: true, {'B', '8'}: true,
	{'1', '7'}: true, {'7', '1'}: true, {'6', 'G'}: true, {'G', '6'}: true,
	{'0', 'D'}: true, {'D', '0'}: true, {'M', 'N'}: true, {'N', 'M'}: true,
	{'E', 'F'}: true, {'F', 'E'}: true, {'U', 'W'}: true, {'W', 'U'}: true,
}

// structureScore 结构合理性加分：行政区划 6 位纯数字、组织机构代码 MA 开头或纯数字。
func structureScore(code string) int {
	score := 0
	rs := []rune(code)
	if len(rs) >= 8 && allDigits(string(rs[2:8])) {
		score += 4
	}
	if len(rs) >= 17 {
		org := string(rs[8:17])
		if strings.HasPrefix(org, "MA") || allDigits(org) {
			score += 2
		}
	}
	if len(rs) >= 2 &&
		(strings.ContainsRune("159Y", rs[0]) && strings.ContainsRune("1239", rs[1])) {
		score += 1
	}
	return score
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Fix 是对异常信用代码的修复建议。
type Fix struct {
	Suggestion   string
	Confidence   string
	Alternatives int
}

// SuggestFix 对异常信用代码搜索候选修复：按位数做删除/插入/替换，
// 校验位筛选＋结构/易混/台账评分。
func SuggestFix(code, name string, ledgerIdx *ledger.Index) *Fix {
	code = strings.ToUpper(strings.TrimSpace(code))
	var byName map[string]string
	if ledgerIdx != nil {
		byName = ledgerIdx.ByName
	}
	if lc := byName[name]; lc != "" && Valid(lc) {
		return &Fix{Suggestion: lc, Confidence: "高（台账权威值）", Alternatives: 0}
	}
	if placeholders[code] {
		return nil
	}
	type cand struct {
		s     string
		score int
	}
	var cands []cand
	r := []rune(code)
	switch len(r) {
	case 19: // 删除一位
		for i := 0; i < 19; i++ {
			c := string(r[:i]) + string(r[i+1:])
			if Valid(c) {
				cands = append(cands, cand{c, structureScore(c)})
			}
		}
	case 17: // 插入一位（18 个位置 × 31 字符）
		for i := 0; i < 18; i++ {
			for _, ch := range chars {
				c := string(r[:i]) + string(ch) + string(r[i:])
				if Valid(c) {
					cands = append(cands, cand{c, structureScore(c)})
				}
			}
		}
	case 18: // 替换一位（易混对加分）
		if !Valid(code) {
			for i := 0; i < 18; i++ {
				for _, ch := range chars {
					if ch == r[i] {
						continue
					}
					c := string(r[:i]) + string(ch) + string(r[i+1:])
					if !Valid(c) {
						continue
					}
					bonus := 0
					if confusion[[2]rune{r[i], ch}] {
						bonus = 3
					}
					cands = append(cands, cand{c, structureScore(c) + bonus})
				}
			}
		}
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(a, b int) bool { return cands[a].score > cands[b].score })
	best := cands[0]
	rivals := 0
	for _, c := range cands[1:] {
		if c.score == best.score {
			rivals++
		}
	}
	if rivals > 0 {
		return &Fix{Suggestion: best.s, Confidence: "低（多个同分候选）", Alternatives: rivals + 1}
	}
	return &Fix{Suggestion: best.s, Confidence: "高", Alternatives: 1}
}

// ---- 金额勾稽 ----

func num(text string) (float64, bool) {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(text, ",", "") {
		if (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	t := b.String()
	if t == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func amountChecks(company *parse.Company) []string {
	var out []string
	tables := []struct {
		label string
		rows  [][]string
	}{
		{"出资人表", company.Investors},
		{"变更前表", company.InvestorsBefore},
		{"变更后表", company.InvestorsAfter},
	}
	capV, hasCap := num(company.RegCapital)
	for _, tb := range tables {
		var rows [][]string
		for _, row := range tb.rows {
			if len(row) >= 7 && row[0] != "序号" &&
				!strings.Contains(strings.Join(row[:minInt(4, len(row))], ""), "合计") {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			continue
		}
		subscribed, ratios := 0.0, 0.0
		for _, row := range rows {
			if len(row) > 5 {
				if v, ok := num(row[5]); ok {
					subscribed += v
				}
			}
			if len(row) > 6 {
				if v, ok := num(row[6]); ok {
					ratios += v
				}
			}
		}
		if hasCap && subscribed != 0 && abs(subscribed-capV) > 0.01 {
			out = append(out, fmt.Sprintf("%s认缴合计 %.6g 万元 ≠ 注册资本 %.6g 万元（%s），请核对",
				tb.label, subscribed, capV, company.Name))
		}
		if ratios != 0 && abs(ratios-100) > 0.01 {
			out = append(out, fmt.Sprintf("%s股权比例合计 %.6g%% ≠ 100%%（%s），请核对",
				tb.label, ratios, company.Name))
		}
	}
	return out
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- 结构化校验 ----

// Issue 是一条校验结果（含定位与建议），供界面一键采纳。
type Issue struct {
	Message      string         `json:"message"`
	Name         string         `json:"name"`
	Code         string         `json:"code"`
	Locator      map[string]any `json:"locator"`
	Suggestion   string         `json:"suggestion"`   // 修复建议代码（可空：无建议时仅提示）
	Confidence   string         `json:"confidence"`   // 置信度文案
	Alternatives int            `json:"alternatives"` // 同分候选数
}

// InspectRequest 遍历企业与其出资人表，产出校验 issue 列表。
func InspectRequest(req *parse.Request, ledgerIdx *ledger.Index) []Issue {
	issues := []Issue{}
	seen := map[string]bool{}
	var byName map[string]string
	if ledgerIdx != nil {
		byName = ledgerIdx.ByName
	}
	for ci := range req.Companies {
		company := &req.Companies[ci]
		type pair struct {
			name    string
			code    string
			locator map[string]any
		}
		pairs := []pair{{company.Name, company.Uscc,
			map[string]any{"kind": "uscc", "ci": ci}}}
		tables := []struct {
			key  string
			rows [][]string
		}{
			{"main", company.Investors},
			{"before", company.InvestorsBefore},
			{"after", company.InvestorsAfter},
		}
		for _, tb := range tables {
			for ri, row := range tb.rows {
				if len(row) >= 3 && row[0] != "序号" && row[0] != "合计" && row[2] != "" {
					pairs = append(pairs, pair{row[1], row[2],
						map[string]any{"kind": "investor", "ci": ci, "table": tb.key, "row": ri}})
				}
			}
		}
		for _, p := range pairs {
			code := strings.ToUpper(strings.TrimSpace(p.code))
			key := p.name + "\x00" + code
			if placeholders[code] || seen[key] {
				continue
			}
			seen[key] = true
			ledgerCode := byName[p.name]
			standard := len([]rune(code)) == 18 && allInChars(code)
			var msg string
			switch {
			case standard && !Valid(code):
				msg = "信用代码校验位错误：" + p.name + "「" + code + "」"
			case !standard && len([]rune(code)) >= 15 && len([]rune(code)) <= 20 && onlyAZ09(code):
				msg = "信用代码位数异常（" + strconv.Itoa(len([]rune(code))) + "位）：" + p.name + "「" + code + "」"
			case ledgerCode != "" && ledgerCode != code:
				msg = "信用代码与台账不一致：" + p.name + " 提取「" + code + "」，台账「" + ledgerCode + "」"
			default:
				continue
			}
			if fix := SuggestFix(code, p.name, ledgerIdx); fix != nil {
				msg += "　→　建议：" + fix.Suggestion + "（置信度：" + fix.Confidence + "）"
				issues = append(issues, Issue{Message: msg, Name: p.name, Code: code,
					Locator: p.locator, Suggestion: fix.Suggestion,
					Confidence: fix.Confidence, Alternatives: fix.Alternatives})
				continue
			}
			issues = append(issues, Issue{Message: msg, Name: p.name, Code: code, Locator: p.locator})
		}
		for _, msg := range amountChecks(company) {
			issues = append(issues, Issue{Message: msg, Name: company.Name})
		}
	}
	return issues
}

// onlyAZ09 对应 re.fullmatch(r"[0-9A-Z]{15,20}", code)。
func onlyAZ09(code string) bool {
	n := 0
	for _, r := range code {
		n++
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return n >= 15 && n <= 20
}

// CheckRequest 返回校验告警文本（与 parse_request 的消费方式一致）。
func CheckRequest(req *parse.Request, ledgerIdx *ledger.Index) []string {
	var out []string
	for _, iss := range InspectRequest(req, ledgerIdx) {
		out = append(out, iss.Message)
	}
	return out
}
