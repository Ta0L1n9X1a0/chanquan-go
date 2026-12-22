package checkup

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// KV 是一个计数对（保持插入顺序）。
type KV struct {
	K string
	V int
}

// LevelKV 级次计数。
type LevelKV struct {
	Level int
	Count int
}

// CrossRow 级次×关系交叉表行。
type CrossRow struct {
	Level int
	Cells map[string]int
}

// Stats 多维统计结果（对应 Python stats.compute_stats）。
type Stats struct {
	Year           int
	HasGroup       bool
	Total          int // 不含集团本部
	TotalWithGroup int
	Summary        string

	Relation, Category, OrgForm, Status   []KV
	City, Province                        []KV
	Level                                 []LevelKV
	CrossCols                             []string
	Cross                                 []CrossRow
	Overseas, AddrClass                   []KV
	Listed, Consolidated, Entrusted, Loss []KV
	Industries                            []KV

	NewEst, Canceled, NotConsolidated []Company
}

var relationOrder = []string{"全资", "控股", "实际控制", "参股", ""}

func orderedCounts(cs []Company, get func(Company) string, order []string) []KV {
	counts := map[string]int{}
	for _, c := range cs {
		counts[get(c)]++
	}
	var out []KV
	if order != nil {
		for _, k := range order {
			if counts[k] > 0 || k == "" {
				key := k
				if key == "" {
					key = "未填写"
				}
				out = append(out, KV{K: key, V: counts[k]})
			}
		}
		return out
	}
	// 无固定顺序：按计数降序
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return counts[keys[i]] > counts[keys[j]] })
	for _, k := range keys {
		key := k
		if key == "" {
			key = "未填写"
		}
		out = append(out, KV{K: key, V: counts[k]})
	}
	return out
}

func boolCounts(cs []Company, get func(Company) float64) []KV {
	yes, no, unknown := 0, 0, 0
	for _, c := range cs {
		switch get(c) {
		case 1:
			yes++
		case 0:
			no++
		default:
			unknown++
		}
	}
	out := []KV{}
	if yes > 0 {
		out = append(out, KV{"是", yes})
	}
	if no > 0 {
		out = append(out, KV{"否", no})
	}
	if unknown > 0 {
		out = append(out, KV{"未填写", unknown})
	}
	return out
}

func containsAny(s string, keys ...string) bool {
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// Compute 多维统计（year 缺省取当前年）。
func Compute(cs []Company, groupName string, year int) *Stats {
	if year <= 0 {
		year = time.Now().Year()
	}
	hasGroup := false
	var body []Company
	for _, c := range cs {
		if c.Name == groupName {
			hasGroup = true
			continue
		}
		body = append(body, c)
	}
	st := &Stats{Year: year, HasGroup: hasGroup, Total: len(body), TotalWithGroup: len(cs)}

	st.Relation = orderedCounts(body, func(c Company) string { return c.Relation }, relationOrder)

	levelCount := map[int]int{}
	for _, c := range body {
		if !isNaN(c.Level) {
			levelCount[int(c.Level)]++
		}
	}
	for lv := range levelCount {
		st.Level = append(st.Level, LevelKV{Level: lv, Count: levelCount[lv]})
	}
	sort.Slice(st.Level, func(i, j int) bool { return st.Level[i].Level < st.Level[j].Level })

	// 级次×关系交叉表
	relCols := []string{}
	seen := map[string]bool{}
	for _, kv := range st.Relation {
		k := kv.K
		if k == "未填写" {
			k = ""
		}
		if !seen[k] {
			seen[k] = true
			relCols = append(relCols, k)
		}
	}
	st.CrossCols = relCols
	for _, lkv := range st.Level {
		row := CrossRow{Level: lkv.Level, Cells: map[string]int{}}
		for _, c := range body {
			if !isNaN(c.Level) && int(c.Level) == lkv.Level {
				row.Cells[c.Relation]++
			}
		}
		st.Cross = append(st.Cross, row)
	}

	st.Category = orderedCounts(body, func(c Company) string { return c.Category }, nil)
	st.OrgForm = orderedCounts(body, func(c Company) string { return c.OrgForm }, nil)
	st.Status = orderedCounts(body, func(c Company) string { return c.Status }, nil)
	st.City = orderedCounts(body, func(c Company) string { return c.City }, nil)
	st.Province = orderedCounts(body, func(c Company) string { return c.Province }, nil)
	st.Overseas = boolCounts(body, func(c Company) float64 { return c.Overseas })
	st.AddrClass = orderedCounts(body, func(c Company) string { return c.AddrClass }, nil)
	st.Listed = boolCounts(body, func(c Company) float64 { return c.Listed })
	st.Consolidated = boolCounts(body, func(c Company) float64 { return c.Consolidated })
	st.Entrusted = boolCounts(body, func(c Company) float64 { return c.Entrusted })
	st.Loss = boolCounts(body, func(c Company) float64 { return c.Loss })

	indCount := map[string]int{}
	for _, c := range body {
		for i, n := range c.IndustryNames {
			if i >= 5 {
				break
			}
			indCount[n]++
		}
	}
	for k, v := range indCount {
		st.Industries = append(st.Industries, KV{K: k, V: v})
	}
	sort.Slice(st.Industries, func(i, j int) bool { return st.Industries[i].V > st.Industries[j].V })
	if len(st.Industries) > 15 {
		st.Industries = st.Industries[:15]
	}

	for _, c := range body {
		if c.EstYear == year {
			st.NewEst = append(st.NewEst, c)
		}
		if containsAny(c.Status, "注销", "吊销") {
			st.Canceled = append(st.Canceled, c)
		}
	}
	for _, c := range cs {
		if c.Consolidated == 0 {
			st.NotConsolidated = append(st.NotConsolidated, c)
		}
	}

	summary := fmt.Sprintf("总户数%d户（不含集团），其中：全资%d户、控股%d户、参股%d户、实际控制%d户",
		st.Total, kvGet(st.Relation, "全资"), kvGet(st.Relation, "控股"),
		kvGet(st.Relation, "参股"), kvGet(st.Relation, "实际控制"))
	if kvGet(st.Relation, "未填写") > 0 {
		summary += fmt.Sprintf("、关系未填写%d户", kvGet(st.Relation, "未填写"))
	}
	st.Summary = summary + "。"
	return st
}

func kvGet(kvs []KV, k string) int {
	for _, kv := range kvs {
		if kv.K == k {
			return kv.V
		}
	}
	return 0
}

// FillRates 字段填写率（升序输出，供补全进度跟踪）。
func FillRates(cs []Company) []KV4 {
	type field struct {
		label string
		get   func(Company) string
	}
	fields := []field{
		{"企业名称", func(c Company) string { return c.Name }},
		{"统一社会信用代码", func(c Company) string { return c.Code }},
		{"企业状态", func(c Company) string { return c.Status }},
		{"企业简称", func(c Company) string { return c.ShortName }},
		{"产权级次", func(c Company) string { return c.LevelCN }},
		{"管理级次", func(c Company) string { return c.MgmtLevelCN }},
		{"企业类别", func(c Company) string { return c.Category }},
		{"与集团关系", func(c Company) string { return c.Relation }},
		{"组织形式", func(c Company) string { return c.OrgForm }},
		{"上级产权单位", func(c Company) string { return c.ParentProperty }},
		{"成立日期", func(c Company) string { return c.EstDate }},
		{"注册地址", func(c Company) string { return c.RegAddress }},
		{"注册资本(万元)", func(c Company) string { return numStr(c.RegCapital) }},
		{"实收资本(万元)", func(c Company) string { return numStr(c.PaidCapital) }},
		{"持股比例(%)", func(c Company) string { return numStr(c.Ratio) }},
		{"行业名称", func(c Company) string { return industriesJoined(c) }},
		{"境外标识(OA)", func(c Company) string { return numStr(c.Overseas) }},
		{"代管托管", func(c Company) string { return numStr(c.Entrusted) }},
		{"上市", func(c Company) string { return numStr(c.Listed) }},
		{"并表", func(c Company) string { return numStr(c.Consolidated) }},
		{"亏损", func(c Company) string { return numStr(c.Loss) }},
		{"经营范围", func(c Company) string { return c.BusinessScope }},
		{"主营业务", func(c Company) string { return c.MainBusiness }},
		{"法定代表人", func(c Company) string { return c.LegalRep }},
		{"注册城市", func(c Company) string { return c.City }},
		{"注册省份", func(c Company) string { return c.Province }},
		{"地址判定", func(c Company) string { return c.AddrClass }},
	}
	var out []KV4
	for _, f := range fields {
		filled := 0
		for _, c := range cs {
			if f.get(c) != "" {
				filled++
			}
		}
		out = append(out, KV4{K: f.label, A: filled, B: len(cs),
			R: round1(float64(filled) * 100 / float64(len(cs)))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].R < out[j].R })
	return out
}

// KV4 填写率行：字段/已填写/总户数/百分比。
type KV4 struct {
	K string
	A int
	B int
	R float64
}

func numStr(f float64) string {
	if isNaN(f) {
		return ""
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func industriesJoined(c Company) string {
	return strings.Join(c.IndustryNames, "、")
}

func round1(f float64) float64 {
	return float64(int(f*10+0.5)) / 10
}
