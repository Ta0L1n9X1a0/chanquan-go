package checkup

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// reportStyles 持有全簿共用样式 ID（宋体/灰头/细边框，对应蓝本 openpyxl 版式）。
type reportStyles struct {
	title, head, body, bodyLeft int
}

func newStyles(f *excelize.File) (*reportStyles, error) {
	thin := []excelize.Border{
		{Type: "left", Style: 1, Color: "000000"}, {Type: "right", Style: 1, Color: "000000"},
		{Type: "top", Style: 1, Color: "000000"}, {Type: "bottom", Style: 1, Color: "000000"},
	}
	head, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "宋体", Size: 10, Bold: true, Color: "000000"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"D9D9D9"}},
		Border:    thin,
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}
	bodyLeft, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "宋体", Size: 10, Color: "000000"},
		Border:    thin,
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}
	bodyCenter, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "宋体", Size: 10, Color: "000000"},
		Border:    thin,
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}
	title, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "宋体", Size: 14, Bold: true, Color: "000000"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return nil, err
	}
	return &reportStyles{title: title, head: head, body: bodyCenter, bodyLeft: bodyLeft}, nil
}

func setWidths(f *excelize.File, sheet string, widths []float64) {
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, w)
	}
}

// levelHeader 两行表头：左固定列 + 企业名称(N级 子列) + 右固定列。返回数据起始行。
func levelHeader(f *excelize.File, sheet string, st *reportStyles, startRow int,
	levels []int, left, right []string) (dataRow, nameStartCol, ncols int) {
	ncols = len(left) + len(levels) + len(right)
	r1, r2 := startRow, startRow+1
	col := 1
	for _, name := range left {
		c1, _ := excelize.CoordinatesToCellName(col, r1)
		c2, _ := excelize.CoordinatesToCellName(col, r2)
		_ = f.MergeCell(sheet, c1, c2)
		_ = f.SetCellValue(sheet, c1, name)
		_ = f.SetCellStyle(sheet, c1, c2, st.head)
		col++
	}
	nameStartCol = col
	c1, _ := excelize.CoordinatesToCellName(nameStartCol, r1)
	c2, _ := excelize.CoordinatesToCellName(nameStartCol+len(levels)-1, r1)
	_ = f.MergeCell(sheet, c1, c2)
	_ = f.SetCellValue(sheet, c1, "企业名称")
	_ = f.SetCellStyle(sheet, c1, c2, st.head)
	for i, lv := range levels {
		cc, _ := excelize.CoordinatesToCellName(nameStartCol+i, r2)
		_ = f.SetCellValue(sheet, cc, fmt.Sprintf("%d级", lv))
		_ = f.SetCellStyle(sheet, cc, cc, st.head)
	}
	col = nameStartCol + len(levels)
	for _, name := range right {
		c1, _ := excelize.CoordinatesToCellName(col, r1)
		c2, _ := excelize.CoordinatesToCellName(col, r2)
		_ = f.MergeCell(sheet, c1, c2)
		_ = f.SetCellValue(sheet, c1, name)
		_ = f.SetCellStyle(sheet, c1, c2, st.head)
		col++
	}
	return r2 + 1, nameStartCol, ncols
}

// putBodyRow 写一行数据体（企业名称列左对齐，其余居中）。
func putBodyRow(f *excelize.File, sheet string, st *reportStyles, row int,
	values []any, nameCol int, isName func(i int) bool) {
	for i, v := range values {
		cell, _ := excelize.CoordinatesToCellName(i+1, row)
		_ = f.SetCellValue(sheet, cell, v)
		if i+1 == nameCol {
			_ = f.SetCellStyle(sheet, cell, cell, st.bodyLeft)
		} else {
			_ = f.SetCellStyle(sheet, cell, cell, st.body)
		}
	}
}

func sortByLevelName(cs []Company) []Company {
	out := append([]Company(nil), cs...)
	sort.Slice(out, func(i, j int) bool {
		li, lj := out[i].Level, out[j].Level
		if isNaN(li) && !isNaN(lj) {
			return false
		}
		if !isNaN(li) && isNaN(lj) {
			return true
		}
		if li != lj {
			return li < lj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// levelLevels 汇总全部出现级次（≥2），并保底含 2/3/4/5 级。
func levelLevels(cs []Company) []int {
	set := map[int]bool{}
	for _, c := range cs {
		if !isNaN(c.Level) && int(c.Level) >= 2 {
			set[int(c.Level)] = true
		}
	}
	for _, lv := range []int{2, 3, 4, 5} {
		set[lv] = true
	}
	var levels []int
	for lv := range set {
		levels = append(levels, lv)
	}
	sort.Ints(levels)
	return levels
}

// BuildReport 生成体检报告工作簿（八页，对应蓝本 build_workbook）。
func BuildReport(cs []Company, issues []Issue, missing []MissingRow, st *Stats,
	groupName string) (*excelize.File, error) {
	f := excelize.NewFile()
	sty, err := newStyles(f)
	if err != nil {
		return nil, err
	}
	year := st.Year
	levels := levelLevels(cs)
	consolidatedCell := func(c Company) any {
		if c.Consolidated == 1 {
			return 1
		}
		if c.Consolidated == 0 {
			return 0
		}
		return ""
	}

	// ---- 总户数 ----
	ws := "总户数"
	_ = f.SetSheetName("Sheet1", ws)
	nc := len(levels) + 6
	a1, _ := excelize.CoordinatesToCellName(1, 1)
	a2, _ := excelize.CoordinatesToCellName(nc, 1)
	_ = f.MergeCell(ws, a1, a2)
	_ = f.SetCellValue(ws, a1, "全级次企业（法人口径）统计汇总表")
	_ = f.SetCellStyle(ws, a1, a1, sty.title)
	s1, _ := excelize.CoordinatesToCellName(1, 2)
	s2, _ := excelize.CoordinatesToCellName(nc, 2)
	_ = f.MergeCell(ws, s1, s2)
	_ = f.SetCellValue(ws, s1, st.Summary)
	_ = f.SetCellStyle(ws, s1, s1, sty.bodyLeft)
	start, nameCol, _ := levelHeader(f, ws, sty, 3, levels,
		[]string{"序号", "是否在财务报表"},
		[]string{"成立时间", "股东信息", "经营范围（工商营业执照里面登记的经营范围）", "企业\n类型"})
	body := sortByLevelName(excludeGroup(cs, groupName))
	r := start
	for i, c := range body {
		vals := []any{i + 1, consolidatedCell(c)}
		for _, lv := range levels {
			if !isNaN(c.Level) && int(c.Level) == lv {
				vals = append(vals, c.Name)
			} else {
				vals = append(vals, "")
			}
		}
		shareholder := ""
		if c.ParentProperty != "" {
			shareholder = c.ParentProperty
			if !isNaN(c.Ratio) {
				shareholder += fmt.Sprintf(" %g%%", c.Ratio)
			}
		}
		vals = append(vals, c.EstDate, shareholder, c.BusinessScope, c.Relation)
		putBodyRow(f, ws, sty, r, vals, nameCol, nil)
		r++
	}
	setWidths(f, ws, append([]float64{6, 10}, repeat(26, len(levels))...))
	setWidths(f, ws, []float64{})
	_ = freeze(f, ws, start, 1)

	// ---- 年度变动三表 ----
	movement := func(title string, frame []Company, withStatus bool) error {
		_, _ = f.NewSheet(title)
		ncols := len(levels) + 3
		if withStatus {
			ncols++
		}
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		a2, _ := excelize.CoordinatesToCellName(ncols, 1)
		_ = f.MergeCell(title, a1, a2)
		_ = f.SetCellValue(title, a1, title)
		_ = f.SetCellStyle(title, a1, a1, sty.title)
		right := []string{"成立时间", "企业\n类型"}
		if withStatus {
			right = append(right, "企业状态")
		}
		s, nc, _ := levelHeader(f, title, sty, 2, levels, []string{"序号"}, right)
		rr := s
		for i, c := range sortByLevelName(frame) {
			vals := []any{i + 1}
			for _, lv := range levels {
				if !isNaN(c.Level) && int(c.Level) == lv {
					vals = append(vals, c.Name)
				} else {
					vals = append(vals, "")
				}
			}
			vals = append(vals, c.EstDate, c.Relation)
			if withStatus {
				vals = append(vals, c.Status)
			}
			putBodyRow(f, title, sty, rr, vals, nc, nil)
			rr++
		}
		widths := append([]float64{6}, repeat(26, len(levels))...)
		widths = append(widths, 12, 8)
		if withStatus {
			widths = append(widths, 10)
		}
		setWidths(f, title, widths)
		return nil
	}
	_ = movement(fmt.Sprintf("%d年新设企业户数", year), st.NewEst, false)
	_ = movement(fmt.Sprintf("%d年注销企业户数", year), st.Canceled, true)

	disposal := fmt.Sprintf("%d年处置企业户数（含内部划转）", year)
	_, _ = f.NewSheet(disposal)
	{
		ncols := len(levels) + 3
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		a2, _ := excelize.CoordinatesToCellName(ncols, 1)
		_ = f.MergeCell(disposal, a1, a2)
		_ = f.SetCellValue(disposal, a1, disposal)
		_ = f.SetCellStyle(disposal, a1, a1, sty.title)
		s, _, _ := levelHeader(f, disposal, sty, 2, levels, []string{"序号"},
			[]string{"成立时间", "企业\n类型"})
		note, _ := excelize.CoordinatesToCellName(1, s)
		nEnd, _ := excelize.CoordinatesToCellName(ncols, s)
		_ = f.MergeCell(disposal, note, nEnd)
		_ = f.SetCellValue(disposal, note,
			"本表需按年度产权处置台账补充（产权转让、无偿划转、减资退出、注销等），台账静态数据无法自动推导。")
		_ = f.SetCellStyle(disposal, note, note, sty.bodyLeft)
	}

	// ---- 与财务报表差异 ----
	diff := "与财务报表差异部分"
	_, _ = f.NewSheet(diff)
	{
		ncols := len(levels) + 4
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		a2, _ := excelize.CoordinatesToCellName(ncols, 1)
		_ = f.MergeCell(diff, a1, a2)
		_ = f.SetCellValue(diff, a1, "工商登记企业户数与财务报表企业户数差异部分")
		_ = f.SetCellStyle(diff, a1, a1, sty.title)
		s, nc, _ := levelHeader(f, diff, sty, 2, levels, []string{"序号"},
			[]string{"差异原因", "成立时间", "企业\n类型"})
		rr := s
		for i, c := range sortByLevelName(st.NotConsolidated) {
			reason := ""
			switch {
			case containsAny(c.Status, "破产", "清算"):
				reason = "已进入破产清算，财务已下账"
			case strings.Contains(c.OrgForm, "有限合伙"):
				reason = "有限合伙企业，财务未上账"
			case c.EstYear == year:
				reason = fmt.Sprintf("%d年新设企业，财务暂未上账", year)
			case containsAny(c.Status, "停业"):
				reason = "停业企业，财务未上账"
			}
			vals := []any{i + 1}
			for _, lv := range levels {
				if !isNaN(c.Level) && int(c.Level) == lv {
					vals = append(vals, c.Name)
				} else {
					vals = append(vals, "")
				}
			}
			vals = append(vals, reason, c.EstDate, c.Relation)
			putBodyRow(f, diff, sty, rr, vals, nc, nil)
			rr++
		}
		fin, biz := countConsolidated(cs), len(cs)
		for _, line := range []string{
			fmt.Sprintf("截至目前，工商登记口径集团全级次企业%d户（含集团本部）；财务报表口径%d户（含集团本部），两者相差%d户。",
				biz, fin, biz-fin),
			func() string {
				wh := len(cs)
				whFin := 0
				for _, c := range cs {
					if c.Relation == "全资" || c.Relation == "控股" || c.Name == groupName {
						if c.Consolidated == 1 {
							whFin++
						}
					} else {
						wh--
					}
				}
				return fmt.Sprintf("其中全资控股口径：工商登记%d户（含集团本部），财务报表%d户，相差%d户。",
					wh, whFin, wh-whFin)
			}(),
		} {
			rr++
			c1, _ := excelize.CoordinatesToCellName(1, rr)
			c2, _ := excelize.CoordinatesToCellName(ncols, rr)
			_ = f.MergeCell(diff, c1, c2)
			_ = f.SetCellValue(diff, c1, line)
			_ = f.SetCellStyle(diff, c1, c1, sty.bodyLeft)
		}
		widths := append([]float64{6}, repeat(26, len(levels))...)
		setWidths(f, diff, append(widths, 36, 12, 8))
	}

	// ---- 多维统计 ----
	ms := "多维统计"
	_, _ = f.NewSheet(ms)
	{
		r := 1
		block := func(title string, kvs []KV, unit string) {
			c, _ := excelize.CoordinatesToCellName(1, r)
			_ = f.SetCellValue(ms, c, title)
			_ = f.SetCellStyle(ms, c, c, sty.head)
			r++
			for j, h := range []string{"类别", unit} {
				cell, _ := excelize.CoordinatesToCellName(j+1, r)
				_ = f.SetCellValue(ms, cell, h)
				_ = f.SetCellStyle(ms, cell, cell, sty.head)
			}
			r++
			for _, kv := range kvs {
				c1, _ := excelize.CoordinatesToCellName(1, r)
				c2, _ := excelize.CoordinatesToCellName(2, r)
				_ = f.SetCellValue(ms, c1, kv.K)
				_ = f.SetCellValue(ms, c2, kv.V)
				_ = f.SetCellStyle(ms, c1, c2, sty.bodyLeft)
				r++
			}
			r++
		}
		block("一、与集团关系", st.Relation, "户数")
		block("二、产权级次", levelKVs(st.Level), "户数")
		block("三、企业类别", st.Category, "户数")
		block("四、组织形式", st.OrgForm, "户数")
		block("五、企业状态", st.Status, "户数")
		if len(st.City) > 20 {
			st.City = st.City[:20]
		}
		block("六、注册地（城市）", st.City, "户数")
		block("七、注册地（省级）", st.Province, "户数")
		block("八、境外标识（OA字段，BUG修复中）", st.Overseas, "户数")
		block("九、境外判定（按注册地址，采用口径）", st.AddrClass, "户数")
		block("十、是否上市", st.Listed, "户数")
		block("十一、是否并表", st.Consolidated, "户数")
		block("十二、是否代管托管", st.Entrusted, "户数")
		block("十三、是否亏损", st.Loss, "户数")
		block("十四、主要行业（TOP15）", st.Industries, "户数")
		c, _ := excelize.CoordinatesToCellName(1, r)
		_ = f.SetCellValue(ms, c, "十五、级次×关系交叉表")
		_ = f.SetCellStyle(ms, c, c, sty.head)
		r++
		hdr := []string{"级次"}
		hdr = append(hdr, relDisplayCols(st.CrossCols)...)
		for j, h := range hdr {
			cell, _ := excelize.CoordinatesToCellName(j+1, r)
			_ = f.SetCellValue(ms, cell, h)
			_ = f.SetCellStyle(ms, cell, cell, sty.head)
		}
		r++
		for _, row := range st.Cross {
			c1, _ := excelize.CoordinatesToCellName(1, r)
			_ = f.SetCellValue(ms, c1, fmt.Sprintf("%d级", row.Level))
			_ = f.SetCellStyle(ms, c1, c1, sty.bodyLeft)
			for j, col := range st.CrossCols {
				cell, _ := excelize.CoordinatesToCellName(j+2, r)
				_ = f.SetCellValue(ms, cell, row.Cells[col])
				_ = f.SetCellStyle(ms, cell, cell, sty.bodyLeft)
			}
			r++
		}
		setWidths(f, ms, []float64{30, 12, 12, 12, 12, 12, 12})
	}

	// ---- 质检异常清单 ----
	qi := "质检异常清单"
	_, _ = f.NewSheet(qi)
	{
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		d1, _ := excelize.CoordinatesToCellName(4, 1)
		_ = f.MergeCell(qi, a1, d1)
		_ = f.SetCellValue(qi, a1, "台账数据质检异常清单")
		_ = f.SetCellStyle(qi, a1, a1, sty.title)
		for j, h := range []string{"级别", "企业名称", "信用代码", "问题"} {
			cell, _ := excelize.CoordinatesToCellName(j+1, 2)
			_ = f.SetCellValue(qi, cell, h)
			_ = f.SetCellStyle(qi, cell, cell, sty.head)
		}
		order := map[string]int{"错误": 0, "警告": 1, "关注": 2}
		sorted := append([]Issue(nil), issues...)
		sort.Slice(sorted, func(i, j int) bool {
			return order[sorted[i].Level] < order[sorted[j].Level]
		})
		for i, q := range sorted {
			for j, v := range []string{q.Level, q.Name, q.Code, q.Msg} {
				cell, _ := excelize.CoordinatesToCellName(j+1, i+3)
				_ = f.SetCellValue(qi, cell, v)
				_ = f.SetCellStyle(qi, cell, cell, sty.bodyLeft)
			}
		}
		setWidths(f, qi, []float64{8, 34, 22, 80})
		_ = freeze(f, qi, 3, 1)
	}

	// ---- 缺失字段清单 ----
	mf := "缺失字段清单"
	_, _ = f.NewSheet(mf)
	{
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		d1, _ := excelize.CoordinatesToCellName(3, 1)
		_ = f.MergeCell(mf, a1, d1)
		_ = f.SetCellValue(mf, a1, "关键字段缺失清单")
		_ = f.SetCellStyle(mf, a1, a1, sty.title)
		for j, h := range []string{"企业名称", "信用代码", "缺失字段"} {
			cell, _ := excelize.CoordinatesToCellName(j+1, 2)
			_ = f.SetCellValue(mf, cell, h)
			_ = f.SetCellStyle(mf, cell, cell, sty.head)
		}
		for i, m := range missing {
			for j, v := range []string{m.Name, m.Code, strings.Join(m.Missing, "、")} {
				cell, _ := excelize.CoordinatesToCellName(j+1, i+3)
				_ = f.SetCellValue(mf, cell, v)
				_ = f.SetCellStyle(mf, cell, cell, sty.bodyLeft)
			}
		}
		setWidths(f, mf, []float64{34, 22, 60})
	}

	// ---- 字段填写率 ----
	fr := "字段填写率"
	_, _ = f.NewSheet(fr)
	{
		a1, _ := excelize.CoordinatesToCellName(1, 1)
		d1, _ := excelize.CoordinatesToCellName(4, 1)
		_ = f.MergeCell(fr, a1, d1)
		_ = f.SetCellValue(fr, a1, "台账字段填写率（供补全进度跟踪）")
		_ = f.SetCellStyle(fr, a1, a1, sty.title)
		for j, h := range []string{"字段", "已填写", "总户数", "填写率%"} {
			cell, _ := excelize.CoordinatesToCellName(j+1, 2)
			_ = f.SetCellValue(fr, cell, h)
			_ = f.SetCellStyle(fr, cell, cell, sty.head)
		}
		for i, row := range FillRates(cs) {
			for j, v := range []any{row.K, row.A, row.B, row.R} {
				cell, _ := excelize.CoordinatesToCellName(j+1, i+3)
				_ = f.SetCellValue(fr, cell, v)
				_ = f.SetCellStyle(fr, cell, cell, sty.bodyLeft)
			}
		}
		setWidths(f, fr, []float64{26, 10, 10, 10})
	}
	return f, nil
}

func excludeGroup(cs []Company, groupName string) []Company {
	var out []Company
	for _, c := range cs {
		if c.Name != groupName {
			out = append(out, c)
		}
	}
	return out
}

func countConsolidated(cs []Company) int {
	n := 0
	for _, c := range cs {
		if c.Consolidated == 1 {
			n++
		}
	}
	return n
}

func levelKVs(ls []LevelKV) []KV {
	var out []KV
	for _, l := range ls {
		out = append(out, KV{K: strconv.Itoa(l.Level) + "级", V: l.Count})
	}
	return out
}

func relDisplayCols(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		if c == "" {
			out[i] = "未填写"
		} else {
			out[i] = c
		}
	}
	return out
}

func repeat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func freeze(f *excelize.File, sheet string, row, col int) error {
	cell, _ := excelize.CoordinatesToCellName(col, row)
	return f.SetPanes(sheet, &excelize.Panes{Freeze: true, Split: false,
		TopLeftCell: cell, ActivePane: "bottomRight",
		YSplit: row - 1, XSplit: col - 1})
}
