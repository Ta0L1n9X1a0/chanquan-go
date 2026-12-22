package ledger

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Shareholder 是股东信息明细表的一行（起草页出资人表的数据来源）。
type Shareholder struct {
	Name  string // 出资人名称
	Code  string // 出资人统一信用代码
	Kind  string // 出资人类别
	Paid  string // 股东出资金额万元（归一化，如 "1001.82万元"）
	Ratio string // 持股比例（归一化，如 "83.49%"）
}

// colSyn 同义列名：任一命中即可定位列（各企业台账表头措辞不一）。
var colSyn = map[string][]string{
	"name":         {"企业名称", "企业全称", "公司名称", "单位名称", "名称"},
	"code":         {"统一社会信用代码", "统一信用代码", "社会信用代码", "信用代码"},
	"level":        {"企业产权级次", "产权级次", "管理层级", "级次"},
	"category":     {"企业类型", "企业类别"},
	"org_form":     {"企业组织形式", "组织形式"},
	"est":          {"成立日期", "注册日期", "设立日期"},
	"reg_place":    {"注册地址", "企业住所", "注册地", "住所", "办公地址"},
	"reg_capital":  {"注册资本万元", "注册资本（万元）", "注册资本"},
	"paid_capital": {"实收资本万元", "实收资本（万元）", "实收资本"},
	"industry":     {"主要行业", "主营行业", "行业"},
	"removed":      {"是否移除", "已移除", "是否删除"},
	// 股东明细表
	"s_name":  {"出资人", "股东名称", "出资人名称", "股东"},
	"s_ratio": {"持股比例", "股权比例", "出资比例", "持股比例(%)", "持股比例（%）"},
	"s_paid":  {"股东出资金额万元", "出资金额万元", "股东出资金额", "出资金额", "认缴金额"},
	"s_kind":  {"出资人类别", "股东类别", "出资人类型", "股东类型"},
	"s_code":  {"出资人统一信用代码", "出资人信用代码", "股东统一社会信用代码", "出资人统一社会信用代码"},
}

// matchCol 在一行（表头候选行）里为给定列找下标：完全同义优先，包含关系次之。
func matchCol(headers []string, keys []string) int {
	for _, k := range keys {
		for i, h := range headers {
			if h == k {
				return i
			}
		}
	}
	for _, k := range keys {
		for i, h := range headers {
			if h != "" && strings.Contains(h, k) {
				return i
			}
		}
	}
	return -1
}

// headerScore 表头候选行得分：main 至少需 名称+代码 或 名称+级次；
// 股东表至少需 出资人（精确）+持股比例。
// 注意：s_name 只做精确匹配——主表常有"出资人及持股比例"这类复合列，
// 包含匹配会把主表误判成股东表。
func headerScore(headers []string) (main, shareholders int) {
	if matchCol(headers, colSyn["name"]) >= 0 {
		main++
	}
	if matchCol(headers, colSyn["code"]) >= 0 {
		main += 2
	}
	for _, k := range []string{"level", "category", "est", "reg_capital"} {
		if matchCol(headers, colSyn[k]) >= 0 {
			main++
		}
	}
	for _, h := range headers {
		for _, k := range colSyn["s_name"] {
			if h == k {
				shareholders += 2
				break
			}
		}
	}
	for _, k := range []string{"s_ratio", "s_paid", "s_kind", "s_code"} {
		if matchCol(headers, colSyn[k]) >= 0 {
			shareholders++
		}
	}
	return main, shareholders
}

// detectSheets 在工作簿全部工作表的前 5 行里探测主表与股东表的表头行。
// 一个工作表只担任一个角色：先定主表（得分最高），股东表从其余表里选。
func detectSheets(f *excelize.File) (mainSheet string, mainHeaders []string, mainRow int,
	shSheet string, shHeaders []string, shRow int) {
	type cand struct {
		sheet    string
		headers  []string
		row      int
		main, sh int
	}
	var cands []cand
	for _, name := range f.GetSheetList() {
		rows, err := f.GetRows(name)
		if err != nil {
			continue
		}
		limit := len(rows)
		if limit > 5 {
			limit = 5
		}
		for ri := 0; ri < limit; ri++ {
			hs := make([]string, len(rows[ri]))
			for i, c := range rows[ri] {
				hs[i] = strings.TrimSpace(c)
			}
			m, sh := headerScore(hs)
			if m >= 3 || sh >= 3 {
				cands = append(cands, cand{name, hs, ri, m, sh})
			}
		}
	}
	// 主表：main 得分最高（同分取先出现）
	bestMain := 0
	for _, c := range cands {
		if c.main >= 3 && c.main > bestMain {
			mainSheet, mainHeaders, mainRow, bestMain = c.sheet, c.headers, c.row, c.main
		}
	}
	// 股东表：非主表里 sh 得分最高
	bestSh := 0
	for _, c := range cands {
		if c.sheet == mainSheet {
			continue
		}
		if c.sh >= 3 && c.sh > bestSh {
			shSheet, shHeaders, shRow, bestSh = c.sheet, c.headers, c.row, c.sh
		}
	}
	return
}

// isRemovedVal 判断"是否移除"类单元格是否表示移除。
func isRemovedVal(v string) bool {
	v = strings.TrimSpace(v)
	switch v {
	case "是", "true", "TRUE", "True", "1", "Y", "y", "已移除", "已删除":
		return true
	}
	return false
}

// normRatio 归一化持股比例："0.8349"→"83.49%"、"1"→"100%"、"83.49%"→"83.49%"、
// "0.7"→"70%"。无法解析返回空。
func normRatio(v string) string {
	s := strings.TrimSpace(strings.ReplaceAll(v, ",", ""))
	if s == "" {
		return ""
	}
	hasPct := strings.HasSuffix(s, "%")
	if hasPct {
		s = strings.TrimSuffix(s, "%")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return ""
	}
	if f <= 1 && !hasPct {
		f *= 100 // 小数形式（台账惯例：0.8349 = 83.49%）
	}
	return fmt.Sprintf("%g", f) + "%"
}

// normAmount 归一化金额（万元）："1,001.82"→"1001.82万元"。零/负/不可解析返回空。
func normAmount(v string) string {
	s := strings.TrimSpace(strings.ReplaceAll(v, ",", ""))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return ""
	}
	return fmt.Sprintf("%.6g", f) + "万元"
}

// autofillCanonical 标准短键 → autofill 消费的标准列名：
// 无论原表头用何种措辞，归一后 FactsFromLedgerRow 均可直接取数。
var autofillCanonical = map[string]string{
	"code":         "统一社会信用代码",
	"est":          "成立日期",
	"level":        "企业产权级次",
	"category":     "企业类型",
	"org_form":     "企业组织形式",
	"reg_place":    "注册地址",
	"reg_capital":  "注册资本万元",
	"paid_capital": "实收资本万元",
	"industry":     "主要行业",
}

// LoadIndexFlexible 加载一份导入台账：主表自动探测表头行与同义列名，
// 股东明细表（若有）按企业信用代码（无代码回退名称）关联出资人。
func LoadIndexFlexible(path string) (*Index, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ms, mh, mr, ss, sh, sr := detectSheets(f)
	if ms == "" {
		return nil, fmt.Errorf("未找到企业信息表头（需包含企业名称与信用代码/级次等列）")
	}
	idx := &Index{
		ByName:     map[string]string{},
		ByCode:     map[string]string{},
		RowsByName: map[string]map[string]string{},
	}
	rows, _ := f.GetRows(ms)
	nameCol := matchCol(mh, colSyn["name"])
	codeCol := matchCol(mh, colSyn["code"])
	removedCol := matchCol(mh, colSyn["removed"])
	for _, row := range rows[mr+1:] {
		name := cellAt(row, nameCol)
		if name == "" || isRemovedVal(cellAt(row, removedCol)) {
			continue
		}
		code := cellAt(row, codeCol)
		idx.Count++
		record := map[string]string{}
		for i, h := range mh {
			if h == "" {
				continue
			}
			record[h] = cellAt(row, i)
		}
		// 同义列名归一到 autofill 标准列名（别名表头也能被直接消费）
		for std, canon := range autofillCanonical {
			if _, ok := record[canon]; ok {
				continue
			}
			if ci := matchCol(mh, colSyn[std]); ci >= 0 {
				record[canon] = cellAt(row, ci)
			}
		}
		idx.RowsByName[name] = record
		idx.Order = append(idx.Order, name)
		idx.RawRows = append(idx.RawRows, record)
		if code != "" {
			idx.ByName[name] = code
			idx.ByCode[code] = name
		}
	}
	if ss != "" {
		idx.Shareholders = map[string][]Shareholder{}
		srows, _ := f.GetRows(ss)
		sName := matchCol(sh, colSyn["s_name"])
		sRatio := matchCol(sh, colSyn["s_ratio"])
		sPaid := matchCol(sh, colSyn["s_paid"])
		sKind := matchCol(sh, colSyn["s_kind"])
		sCode := matchCol(sh, colSyn["s_code"])
		coCode := matchCol(sh, colSyn["code"])
		coName := matchCol(sh, colSyn["name"])
		removedCol2 := matchCol(sh, colSyn["removed"])
		for _, row := range srows[sr+1:] {
			if isRemovedVal(cellAt(row, removedCol2)) {
				continue
			}
			sh := Shareholder{
				Name:  cellAt(row, sName),
				Code:  cellAt(row, sCode),
				Kind:  cellAt(row, sKind),
				Paid:  normAmount(cellAt(row, sPaid)),
				Ratio: normRatio(cellAt(row, sRatio)),
			}
			if sh.Name == "" {
				continue
			}
			key := cellAt(row, coCode)
			if key == "" {
				key = cellAt(row, coName)
			}
			if key == "" {
				continue
			}
			idx.Shareholders[key] = append(idx.Shareholders[key], sh)
		}
	}
	return idx, nil
}

// groupKey 行的企业分组键：信用代码优先，无码回退名称。
func groupKey(rec map[string]string) string {
	if c := pickRow(rec, "统一社会信用代码"); c != "" {
		return c
	}
	return pickRow(rec, "企业名称", "企业全称", "公司名称", "单位名称")
}

// groupRows 行按企业分组。
func groupRows(rows []map[string]string) map[string][]map[string]string {
	m := map[string][]map[string]string{}
	for _, row := range rows {
		k := groupKey(row)
		m[k] = append(m[k], row)
	}
	return m
}

// pickRow 同义取值（精确优先，其次包含），空串表示无。
func pickRow(rec map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := rec[k]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for _, k := range keys {
		for hk, hv := range rec {
			if hk != "" && strings.Contains(hk, k) && strings.TrimSpace(hv) != "" {
				return strings.TrimSpace(hv)
			}
		}
	}
	return ""
}

// cellAt 取行内指定下标单元格（越界返回空串）。
func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

// Merge 把 src 并入 dst：同名/同码企业以 src 为准（后导入优先），
// 股东明细整组替换。
func Merge(dst, src *Index) {
	for name, code := range src.ByName {
		dst.ByName[name] = code
	}
	for code, name := range src.ByCode {
		dst.ByCode[code] = name
	}
	for name, row := range src.RowsByName {
		if _, ok := dst.RowsByName[name]; !ok {
			dst.Order = append(dst.Order, name)
		}
		dst.RowsByName[name] = row
	}
	// RawRows 按企业（信用代码优先，无码按名称）分组整组替换：
	// 官方路径与导入副本多为同一台账的不同日期导出，逐行 append 会让
	// 总户数/重名翻倍；同文件内重名行同组保留（重名本身是待检问题）。
	dstGroups := groupRows(dst.RawRows)
	srcGroups := groupRows(src.RawRows)
	var order []string
	seenKey := map[string]bool{}
	for _, row := range dst.RawRows {
		if k := groupKey(row); !seenKey[k] {
			seenKey[k] = true
			order = append(order, k)
		}
	}
	for _, row := range src.RawRows {
		if k := groupKey(row); !seenKey[k] {
			seenKey[k] = true
			order = append(order, k)
		}
	}
	var raw []map[string]string
	var newOrder []string
	for _, k := range order {
		rows, fromSrc := srcGroups[k]
		if !fromSrc {
			rows = dstGroups[k]
		}
		if len(rows) == 0 {
			continue
		}
		raw = append(raw, rows...)
		name := strings.TrimSpace(pickRow(rows[0], "企业名称", "企业全称", "公司名称", "单位名称"))
		if name != "" {
			newOrder = append(newOrder, name)
		}
	}
	dst.RawRows = raw
	dst.Order = newOrder
	dst.Count = len(raw)
	if len(src.Shareholders) > 0 {
		if dst.Shareholders == nil {
			dst.Shareholders = map[string][]Shareholder{}
		}
		for k, v := range src.Shareholders {
			dst.Shareholders[k] = v
		}
	}
}

// ShareholdersFor 取某企业的出资人列表：先按信用代码，再按名称。
func (x *Index) ShareholdersFor(name string) []Shareholder {
	if x == nil {
		return nil
	}
	if code, ok := x.ByName[name]; ok {
		if v, ok := x.Shareholders[code]; ok {
			return v
		}
	}
	if v, ok := x.Shareholders[name]; ok {
		return v
	}
	return nil
}

// SuggestNames 按前缀给出企业名建议（导入台账+官方台账合并后）。
func SuggestNames(prefix string, idx *Index, n int) []string {
	var out []string
	for name := range idx.RowsByName {
		if strings.HasPrefix(name, prefix) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	if len(out) > n {
		out = out[:n]
	}
	return out
}
