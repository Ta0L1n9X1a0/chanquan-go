// Package autofill 台账自动补全：解析缺失的字段按 OA 台账（集团官方口径）
// 补全，仅补缺不覆盖，逐项告警供核对。对应 Python 参照实现 autofill.py。
package autofill

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

func fmtDate(v string) string {
	s := strings.TrimSpace(v)
	if m := regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})`).FindStringSubmatch(s); m != nil {
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return fmt.Sprintf("%s年%d月%d日", m[1], mo, d)
	}
	if m := regexp.MustCompile(`(\d{4})/(\d{1,2})/(\d{1,2})`).FindStringSubmatch(s); m != nil {
		// openpyxl 日期单元格返回 datetime（str 形如 2026-02-14 00:00:00），
		// excelize 按显示格式可能返回斜杠式——语义等价转换
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return fmt.Sprintf("%s年%d月%d日", m[1], mo, d)
	}
	if regexp.MustCompile(`(\d{4})年(\d{1,2})月`).MatchString(s) {
		return s
	}
	return ""
}

func fmtWan(v string) string {
	// excelize 返回显示格式（如 "1,000.00"）；openpyxl data_only 返回数值
	// 1000.0——剥千分位后解析，二者语义等价
	cleaned := strings.ReplaceAll(strings.TrimSpace(v), ",", "")
	f, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || f <= 0 {
		return ""
	}
	return fmt.Sprintf("%.6g", f) + "万元" // Python "%g" 即 6 位有效数字
}

func fmtRelation(v string) string {
	for _, key := range []string{"实际控制", "全资", "控股", "参股"} {
		if strings.Contains(v, key) {
			return key
		}
	}
	return ""
}

func fmtCategory(v string) string {
	s := strings.TrimSpace(v)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(s, "企业") {
		return s
	}
	return s + "企业"
}

var (
	reIndCode = regexp.MustCompile(`[A-Z][0-9]{3,4}`)
	reIndSep  = regexp.MustCompile(`^\s*[-－—]\s*`)
)

func fmtIndustries(v string) string {
	s := strings.TrimSpace(v)
	if s == "" {
		return ""
	}
	// 对应 findall：代码 [A-Z]\d{3,4} + 分隔号 + 值（至下一代码/结尾）
	locs := reIndCode.FindAllStringIndex(s, -1)
	var names []string
	for i, loc := range locs {
		start := loc[1]
		var end int
		if i+1 < len(locs) {
			end = locs[i+1][0]
		} else {
			end = len(s)
		}
		seg := s[start:end]
		m := reIndSep.FindString(seg)
		if m == "" {
			continue
		}
		val := seg[len(m):]
		if regexp.MustCompile(`[A-Z]`).MatchString(val) {
			continue // 值里不允许再出现大写字母（对应 [^A-Z]+? 语义）
		}
		val = strings.Trim(val, " -－—、")
		if val != "" {
			names = append(names, val)
		}
	}
	if len(names) == 0 {
		return s
	}
	if len(names) > 5 {
		names = names[:5]
	}
	return strings.Join(names, "、")
}

func fmtText(v string) string {
	return strings.TrimSpace(v)
}

// fieldMap：Company 字段 → (台账列名, 格式化函数, 展示标签)
var fieldMap = []struct {
	field  string
	column string
	fmt    func(string) string
	label  string
}{
	{"est", "成立日期", fmtDate, "成立日期"},
	{"reg_place", "注册地址", fmtText, "注册地"},
	{"level", "企业产权级次", fmtText, "产权级次"},
	{"relation", "企业类型", fmtRelation, "与集团关系"},
	{"reg_capital", "注册资本万元", fmtWan, "注册资本"},
	{"paid_capital", "实收资本万元", fmtWan, "实收资本"},
	{"uscc", "统一社会信用代码", fmtText, "统一社会信用代码"},
	{"org_form", "企业组织形式", fmtText, "组织形式"},
	{"category", "企业类型", fmtCategory, "企业类别"},
	{"industries", "主要行业", fmtIndustries, "主要行业"},
}

func getField(c *parse.Company, field string) string {
	switch field {
	case "est":
		return c.Est
	case "reg_place":
		return c.RegPlace
	case "level":
		return c.Level
	case "relation":
		return c.Relation
	case "reg_capital":
		return c.RegCapital
	case "paid_capital":
		return c.PaidCapital
	case "uscc":
		return c.Uscc
	case "org_form":
		return c.OrgForm
	case "category":
		return c.Category
	case "industries":
		return c.Industries
	}
	return ""
}

func setField(c *parse.Company, field, value string) {
	switch field {
	case "est":
		c.Est = value
	case "reg_place":
		c.RegPlace = value
	case "level":
		c.Level = value
	case "relation":
		c.Relation = value
	case "reg_capital":
		c.RegCapital = value
	case "paid_capital":
		c.PaidCapital = value
	case "uscc":
		c.Uscc = value
	case "org_form":
		c.OrgForm = value
	case "category":
		c.Category = value
	case "industries":
		c.Industries = value
	}
}

// AutofillRequests 仅补缺不覆盖，逐项告警供核对。
func AutofillRequests(reqs []*parse.Request, ledgerIdx *ledger.Index) {
	if ledgerIdx == nil || len(ledgerIdx.RowsByName) == 0 {
		return
	}
	for _, req := range reqs {
		for ci := range req.Companies {
			company := &req.Companies[ci]
			row, ok := ledgerIdx.RowsByName[company.Name]
			if !ok {
				continue
			}
			var filled []string
			for _, fm := range fieldMap {
				if getField(company, fm.field) != "" {
					continue
				}
				value := fm.fmt(row[fm.column])
				if value != "" {
					setField(company, fm.field, value)
					filled = append(filled, fm.label)
				}
			}
			if len(filled) > 0 {
				req.Warnings = append(req.Warnings,
					fmt.Sprintf("已按台账补全「%s」：%s（请核对）", company.Name, strings.Join(filled, "、")))
			}
		}
	}
}

// FactsFromLedgerRow 按台账行生成企业档案要素（复用补全的格式化规则），
// 供起草模式"按名称带出"使用。键为公司字段名。
func FactsFromLedgerRow(row map[string]string) map[string]string {
	out := map[string]string{}
	for _, fm := range fieldMap {
		if v := fm.fmt(row[fm.column]); v != "" {
			out[fm.field] = v
		}
	}
	return out
}
