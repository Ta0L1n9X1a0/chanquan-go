package ledger

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

// makeFixture 生成虚构数据的导入台账：标题噪声行 + 主表 + 股东明细。
func makeFixture(t *testing.T, aliasHeaders bool) string {
	t.Helper()
	f := excelize.NewFile()
	main := "企业信息台账"
	f.SetSheetName("Sheet1", main)
	header := []string{"统一社会信用代码", "企业名称", "企业产权级次", "企业类型",
		"企业组织形式", "成立日期", "注册地址", "注册资本万元", "实收资本万元", "主要行业"}
	if aliasHeaders { // 同义列名变体
		header = []string{"统一信用代码", "公司名称", "产权级次", "企业类别",
			"组织形式", "设立日期", "注册地", "注册资本", "实收资本", "主营行业"}
	}
	for i, h := range header {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		f.SetCellValue(main, cell, h)
	}
	// 第 1 行：标题噪声（不应被当作表头）
	f.SetCellValue(main, "A1", "某某集团全级次台账导出")
	rows := [][]any{
		{"91110000MA01X0001A", "示例控股集团有限公司", "一级", "国有全资", "有限责任公司",
			"1992-03-15", "示例市云谷大道 1 号", 500000, 500000, "软件和信息技术服务业"},
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "二级", "国有控股", "有限责任公司",
			"2008-10-20", "示例市软件园路 8 号", 12000, 12000, "信息系统集成服务"},
	}
	for r, row := range rows {
		for i, v := range row {
			cell, _ := excelize.CoordinatesToCellName(i+1, r+3)
			f.SetCellValue(main, cell, v)
		}
	}
	sh := "股东信息明细"
	f.NewSheet(sh)
	shHeader := []string{"统一社会信用代码", "企业全称", "出资人", "持股比例",
		"股东出资金额万元", "出资人类别", "出资人统一信用代码", "是否移除"}
	for i, h := range shHeader {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sh, cell, h)
	}
	shRows := [][]any{
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "示例控股集团有限公司",
			0.85, 10200, "国有全资企业", "91110000MA01X0001A", ""},
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "示例城市建设投资有限公司",
			0.15, 1800, "国有控股企业", "91110000MA01X0009Z", ""},
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "已退出的出资人",
			0.0, 0, "其他", "", "是"},
		{"91110000MA01X0001A", "示例控股集团有限公司", "示例省人民政府国有资产监督管理委员会",
			1.0, 500000, "国有全资企业", "91110000MA01X0000W", ""},
	}
	for r, row := range shRows {
		for i, v := range row {
			cell, _ := excelize.CoordinatesToCellName(i+1, r+2)
			f.SetCellValue(sh, cell, v)
		}
	}
	p := filepath.Join(t.TempDir(), "fixture.xlsx")
	if err := f.SaveAs(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadIndexFlexible(t *testing.T) {
	for _, alias := range []bool{false, true} {
		idx, err := LoadIndexFlexible(makeFixture(t, alias))
		if err != nil {
			t.Fatalf("alias=%v: %v", alias, err)
		}
		if idx.Count != 2 {
			t.Fatalf("alias=%v: 企业数 = %d, want 2", alias, idx.Count)
		}
		row := idx.RowsByName["示例控股集团数字科技有限公司"]
		if row == nil {
			t.Fatal("主表行未索引")
		}
		if got := row["统一社会信用代码"]; got != "91110000MA01X0002B" {
			t.Fatalf("alias=%v: 代码 = %q", alias, got)
		}
		// 同义列名归一到标准口径（别名文件也能被 autofill 消费）
		for _, std := range []string{"成立日期", "注册资本万元", "主要行业", "注册地址"} {
			if row[std] == "" {
				t.Fatalf("alias=%v: 标准列 %s 未归一", alias, std)
			}
		}
		// 股东：按企业代码关联，移除行已过滤
		shs := idx.ShareholdersFor("示例控股集团数字科技有限公司")
		if len(shs) != 2 {
			t.Fatalf("alias=%v: 出资人数 = %d, want 2（移除行应过滤）", alias, len(shs))
		}
		if shs[0].Ratio != "85%" || shs[0].Paid != "10200万元" {
			t.Fatalf("alias=%v: 出资人归一 %q / %q", alias, shs[0].Ratio, shs[0].Paid)
		}
		// 名称回退（股东表无代码匹配时按名称）
		shs2 := idx.ShareholdersFor("示例控股集团有限公司")
		if len(shs2) != 1 || shs2[0].Ratio != "100%" {
			t.Fatalf("alias=%v: 国资委出资人回退失败 %+v", alias, shs2)
		}
	}
}

func TestNormRatioAndAmount(t *testing.T) {
	cases := map[string]string{
		"0.8349": "83.49%", "1": "100%", "0.7": "70%", "83.49%": "83.49%",
		"100": "100%", "": "", "abc": "",
	}
	for in, want := range cases {
		if got := normRatio(in); got != want {
			t.Errorf("normRatio(%q) = %q, want %q", in, got, want)
		}
	}
	amts := map[string]string{
		"1,001.82": "1001.82万元", "10200": "10200万元", "0": "", "-5": "", "": "",
	}
	for in, want := range amts {
		if got := normAmount(in); got != want {
			t.Errorf("normAmount(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMergeLatestWins(t *testing.T) {
	dst := &Index{ByName: map[string]string{}, ByCode: map[string]string{},
		RowsByName: map[string]map[string]string{}}
	old := &Index{ByName: map[string]string{"示例控股集团有限公司": "CODE-OLD"},
		ByCode: map[string]string{"CODE-OLD": "示例控股集团有限公司"},
		RowsByName: map[string]map[string]string{
			"示例控股集团有限公司": {"注册资本万元": "999"}}}
	neu := &Index{ByName: map[string]string{"示例控股集团有限公司": "CODE-NEW"},
		ByCode: map[string]string{"CODE-NEW": "示例控股集团有限公司"},
		RowsByName: map[string]map[string]string{
			"示例控股集团有限公司": {"注册资本万元": "500000万元"}}}
	Merge(dst, old)
	Merge(dst, neu)
	if dst.ByName["示例控股集团有限公司"] != "CODE-NEW" ||
		dst.RowsByName["示例控股集团有限公司"]["注册资本万元"] != "500000万元" {
		t.Fatal("后导入应覆盖先导入")
	}
}

func TestWriteTemplateRoundtrip(t *testing.T) {
	f, err := WriteTemplate()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "template.xlsx")
	if err := f.SaveAs(p); err != nil {
		t.Fatal(err)
	}
	f.Close()
	idx, err := LoadIndexFlexible(p)
	if err != nil {
		t.Fatalf("模板应可被导入器识别: %v", err)
	}
	if idx.Count != 2 {
		t.Fatalf("模板企业数 = %d, want 2", idx.Count)
	}
	if len(idx.Shareholders) == 0 {
		t.Fatal("模板股东明细未识别")
	}
}
