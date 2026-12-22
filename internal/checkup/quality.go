package checkup

import (
	"fmt"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/validate"
)

// Issue 是一条质检异常（级别：错误>警告>关注）。
type Issue struct {
	Level string // 错误 | 警告 | 关注
	Name  string
	Code  string
	Msg   string
}

// MissingRow 是一户企业的关键字段缺失清单。
type MissingRow struct {
	Name    string
	Code    string
	Missing []string // 中文标签，按 KEY_MISSING 顺序
}

// placeholderCodes 与 validate 的占位符口径一致（蓝本 PLACEHOLDERS）。
var placeholderCodes = map[string]bool{
	"": true, "—": true, "-": true, "–": true, "/": true,
	"无": true, "000000000000000000": true,
}

// keyMissing 关键字段（规范字段 → 中文标签），对应蓝本 KEY_MISSING。
var keyMissing = []struct {
	label string
	empty func(Company) bool
}{
	{"统一社会信用代码", func(c Company) bool { return c.Code == "" }},
	{"成立日期", func(c Company) bool { return c.EstDate == "" && c.EstYear == 0 }},
	{"注册地址", func(c Company) bool { return c.RegAddress == "" }},
	{"注册资本(万元)", func(c Company) bool { return isNaN(c.RegCapital) }},
	{"实收资本(万元)", func(c Company) bool { return isNaN(c.PaidCapital) }},
	{"持股比例(%)", func(c Company) bool { return isNaN(c.Ratio) }},
	{"行业名称", func(c Company) bool { return len(c.IndustryNames) == 0 }},
	{"组织形式", func(c Company) bool { return c.OrgForm == "" }},
	{"企业类型", func(c Company) bool { return c.Category == "" }},
	{"企业状态", func(c Company) bool { return c.Status == "" }},
	{"并表", func(c Company) bool { return isNaN(c.Consolidated) }},
	{"上级产权单位", func(c Company) bool { return c.ParentProperty == "" }},
	{"法定代表人", func(c Company) bool { return c.LegalRep == "" }},
	{"主营业务", func(c Company) bool { return c.MainBusiness == "" }},
}

// Quality 七类质检：返回异常清单与逐户缺失字段。
func Quality(cs []Company, idx *ledger.Index, groupName string) ([]Issue, []MissingRow) {
	var issues []Issue
	add := func(level, name, code, msg string) {
		issues = append(issues, Issue{Level: level, Name: name, Code: code, Msg: msg})
	}

	// 1/2. 重复：信用代码、企业名称
	holdersByCode := map[string][]string{}
	seenNames := map[string]int{}
	for _, c := range cs {
		if c.Code != "" {
			holdersByCode[c.Code] = append(holdersByCode[c.Code], c.Name)
		}
		if c.Name != "" {
			seenNames[c.Name]++
		}
	}
	for code, holders := range holdersByCode {
		if len(holders) > 1 {
			add("错误", strings.Join(holders, "、"), code,
				fmt.Sprintf("信用代码重复（%d户共用）", len(holders)))
		}
	}
	for _, c := range cs {
		if c.Name != "" && seenNames[c.Name] > 1 {
			add("错误", c.Name, c.Code,
				fmt.Sprintf("企业名称重复（%d行）", seenNames[c.Name]))
		}
	}

	levelOf := map[string]float64{}
	for _, c := range cs {
		levelOf[c.Name] = c.Level
	}
	nDomYes, nOvNo := 0, 0

	var missing []MissingRow
	for _, c := range cs {
		// 3. 信用代码校验
		if c.Code == "" {
			add("警告", c.Name, c.Code, "缺少统一社会信用代码")
		} else if !placeholderCodes[c.Code] {
			std := len(c.Code) == 18 && strings.ToUpper(c.Code) == c.Code && isAlnum(c.Code)
			if std && !validate.Valid(c.Code) {
				msg := "信用代码校验位错误"
				if fix := validate.SuggestFix(c.Code, c.Name, idx); fix != nil {
					msg += fmt.Sprintf("，建议：%s（%s）", fix.Suggestion, fix.Confidence)
				}
				add("错误", c.Name, c.Code, msg)
			} else if !std && !strings.HasPrefix(c.Code, "#") {
				add("警告", c.Name, c.Code, fmt.Sprintf("信用代码格式异常（%d位）", len([]rune(c.Code))))
			}
		}

		// 4. 产权级次
		if isNaN(c.Level) {
			add("警告", c.Name, c.Code, "缺少企业产权级次")
		}

		// 5/6. 产权链：断链、级次不一致
		if p := c.ParentProperty; p != "" && p != groupName {
			if _, ok := idx.RowsByName[p]; !ok {
				add("警告", c.Name, c.Code,
					fmt.Sprintf("上级产权单位「%s」不在台账内（产权链断链）", p))
			} else if !isNaN(c.Level) && !isNaN(levelOf[p]) && c.Level != levelOf[p]+1 {
				add("警告", c.Name, c.Code,
					fmt.Sprintf("级次与产权链不一致：本户%d级，上级「%s」%d级",
						int(c.Level), p, int(levelOf[p])))
			}
		}

		// 7. 资本勾稽
		if isNaN(c.RegCapital) || c.RegCapital <= 0 {
			add("警告", c.Name, c.Code, "注册资本缺失或为0")
		} else if !isNaN(c.PaidCapital) && c.PaidCapital > c.RegCapital+0.01 {
			add("警告", c.Name, c.Code,
				fmt.Sprintf("实收资本%g万元大于注册资本%g万元", c.PaidCapital, c.RegCapital))
		}

		// 8. 关键字段缺失
		if isNaN(c.Ratio) {
			add("警告", c.Name, c.Code, "缺少出资人持股比例")
		}
		if c.EstDate == "" && c.EstYear == 0 {
			add("警告", c.Name, c.Code, "缺少成立日期")
		}
		if isNaN(c.Consolidated) {
			add("警告", c.Name, c.Code, "缺少是否并表标识")
		}
		if c.OrgForm == "" {
			add("警告", c.Name, c.Code, "缺少组织形式")
		}
		if c.Relation == "" {
			add("警告", c.Name, c.Code, "缺少企业类型/与集团关系")
		}
		if c.Status == "" {
			add("警告", c.Name, c.Code, "缺少企业状态")
		}

		// 9/11. 境外标识口径（OA 字段 BUG 监控）
		if c.AddrClass == "境内" && c.Overseas == 1 {
			nDomYes++
		}
		if c.AddrClass == "境外" && c.Overseas == 0 {
			nOvNo++
		}

		// 10. 状态与并表矛盾
		status := c.Status
		if (strings.Contains(status, "注销") || strings.Contains(status, "吊销")) && c.Consolidated == 1 {
			add("关注", c.Name, c.Code,
				fmt.Sprintf("状态「%s」但仍纳入财务合并报表", status))
		}

		// 管理级次 vs 产权级次
		if !isNaN(c.Level) && !isNaN(c.MgmtLevel) && c.MgmtLevel != c.Level {
			add("关注", c.Name, c.Code,
				fmt.Sprintf("管理级次%d与产权级次%d不一致（内部管理口径差异）",
					int(c.MgmtLevel), int(c.Level)))
		}

		// 附表：逐户缺失字段
		mr := MissingRow{Name: c.Name, Code: c.Code}
		for _, km := range keyMissing {
			if km.empty(c) {
				mr.Missing = append(mr.Missing, km.label)
			}
		}
		if len(mr.Missing) > 0 {
			missing = append(missing, mr)
		}
	}

	if nDomYes+nOvNo > 0 {
		add("关注", "（整列）", "",
			fmt.Sprintf("境外标识为OA系统字段BUG（已提交修复）：境内地址标是%d户、境外地址标否%d户；统计采用按注册地址判定口径",
				nDomYes, nOvNo))
	}
	return issues, missing
}

func isAlnum(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}
