package checkup

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/validate"
)

const group = "示例控股集团有限公司"

// validCode 穷举末位使 17 位前缀成为校验位合法的完整代码。
func validCode(t *testing.T, prefix17 string) string {
	t.Helper()
	for _, last := range "0123456789ABCDEFGHJKLMNPQRTUWXY" {
		code := prefix17 + string(last)
		if validate.Valid(code) {
			return code
		}
	}
	t.Fatalf("找不到合法校验位: %s", prefix17)
	return ""
}

// fixtureIndex 构造虚构台账索引，埋入已知问题：
//   - 校验位错误：置业公司代码末位被改坏
//   - 企业名称重复：置业公司两行
//   - 重复信用代码：数字科技两行 + 云谷共用一码（2 户共用）
//   - 产权链断链：云谷上级不在台账内
//   - 资本勾稽：置业实收 13000 > 注册 12000
//   - 状态矛盾：物流注销但并表；管理级次 3 ≠ 产权级次 2
func fixtureIndex(t *testing.T) *ledger.Index {
	idx := &ledger.Index{
		ByName: map[string]string{}, ByCode: map[string]string{},
		RowsByName: map[string]map[string]string{}, Count: 0,
	}
	codeGroup := validCode(t, "91110000MA01X0001")
	codeZyBad := "91110000MA01X0002C" // 埋错：末位改坏
	codeXn := validCode(t, "91110000MA01X0003")
	codeWl := validCode(t, "91110000MA01X0004")
	rows := []map[string]string{
		{
			"企业名称": group, "统一社会信用代码": codeGroup,
			"企业产权级次": "一级", "企业类型": "国有全资企业", "企业组织形式": "有限责任公司",
			"成立日期": "1992-03-15", "注册地址": "示例市云谷大道 1 号",
			"注册资本万元": "500000", "实收资本万元": "500000", "企业状态": "存续",
			"出资人及持股比例": "1", "主要行业": "L7211 组织管理服务",
			"法定代表人": "张示例", "是否纳入财务合并报表": "是", "主营业务": "软件开发与服务",
		},
		{
			"企业名称": "示例控股集团数字科技有限公司", "统一社会信用代码": codeZyBad,
			"企业产权级次": "二级", "企业类型": "国有控股企业", "企业组织形式": "有限责任公司",
			"成立日期": "2008-10-20", "注册地址": "示例市软件园路 8 号",
			"注册资本万元": "12000", "实收资本万元": "13000", "企业状态": "存续",
			"上级产权单位": group, "出资人及持股比例": "0.85",
			"主要行业": "I6512 信息系统集成服务", "是否纳入财务合并报表": "是",
		},
		{
			"企业名称": "示例控股集团数字科技有限公司", "统一社会信用代码": codeZyBad,
			"企业产权级次": "二级", "企业类型": "国有控股企业",
		},
		{
			"企业名称": "示例控股集团云谷科技有限公司", "统一社会信用代码": codeXn,
			"企业产权级次": "三级", "企业类型": "国有全资企业", "企业组织形式": "有限责任公司",
			"成立日期": "2015-04-14", "注册地址": "示例市云谷二路 6 号",
			"注册资本万元": "5000", "企业状态": "存续",
			"上级产权单位": "不在台账内的上级单位", "出资人及持股比例": "1",
			"是否纳入财务合并报表": "否",
		},
		{
			"企业名称": "示例控股集团供应链管理有限公司", "统一社会信用代码": codeWl,
			"企业产权级次": "二级", "企业类型": "国有控股企业", "企业组织形式": "有限责任公司",
			"成立日期": "2010-06-01", "注册地址": "示例市供应链产业园 2 号",
			"注册资本万元": "8000", "企业状态": "注销",
			"上级产权单位": group, "是否纳入财务合并报表": "是",
			"企业管理层级": "三级", "出资人及持股比例": "1",
		},
	}
	for _, rec := range rows {
		name := rec["企业名称"]
		idx.RowsByName[name] = rec
		idx.Order = append(idx.Order, name)
		idx.RawRows = append(idx.RawRows, rec)
		idx.Count++
		if code := rec["统一社会信用代码"]; code != "" {
			idx.ByName[name] = code
			idx.ByCode[code] = name
		}
	}
	return idx
}

func TestClean(t *testing.T) {
	cs := Clean(fixtureIndex(t))
	if len(cs) != 5 {
		t.Fatalf("清洗行数 = %d, want 5（重名行保留）", len(cs))
	}
	var g, zy Company
	for _, c := range cs {
		if c.Name == group {
			g = c
		}
		if c.EstDate == "2008-10-20" {
			zy = c
		}
	}
	if g.Level != 1 || g.Relation != "全资" || g.Category != "国有全资企业" {
		t.Fatalf("集团清洗: level=%v relation=%q category=%q", g.Level, g.Relation, g.Category)
	}
	if g.City != "示例市" || g.AddrClass != "境内" || g.EstYear != 1992 {
		t.Fatalf("地址/年份清洗: city=%q class=%q year=%d", g.City, g.AddrClass, g.EstYear)
	}
	if zy.Ratio != 85 {
		t.Fatalf("比例 0.85 → %v, want 85", zy.Ratio)
	}
	var wl Company
	for _, c := range cs {
		if strings.Contains(c.Name, "供应链管理") {
			wl = c
		}
	}
	if wl.MgmtLevel != 3 || wl.Level != 2 {
		t.Fatalf("物流级次: mgmt=%v prop=%v", wl.MgmtLevel, wl.Level)
	}
	if len(wl.IndustryNames) != 0 {
		t.Fatalf("物流公司无行业列, names = %v", wl.IndustryNames)
	}
}

func TestQuality(t *testing.T) {
	idx := fixtureIndex(t)
	cs := Clean(idx)
	issues, missing := Quality(cs, idx, group)

	has := func(level, frag string) bool {
		for _, q := range issues {
			if q.Level == level && strings.Contains(q.Msg, frag) {
				return true
			}
		}
		return false
	}
	if !has("错误", "信用代码重复（2户共用）") {
		t.Fatalf("缺信用代码重复: %+v", issues)
	}
	if !has("错误", "企业名称重复（2行）") {
		t.Fatalf("缺企业名称重复")
	}
	// 置业（埋错码）触发校验位错误；其余合法码不触发
	badCode := false
	for _, q := range issues {
		if q.Code == "91110000MA01X0002C" && strings.Contains(q.Msg, "校验位错误") {
			badCode = true
		}
		if q.Code != "91110000MA01X0002C" && strings.Contains(q.Msg, "校验位错误") {
			t.Fatalf("合法码不应触发校验位错误: %s", q.Code)
		}
	}
	if !badCode {
		t.Fatalf("埋错代码未触发校验位错误")
	}
	if !has("警告", "上级产权单位「不在台账内的上级单位」不在台账内") {
		t.Fatalf("缺产权链断链")
	}
	if !has("警告", "实收资本13000万元大于注册资本12000万元") {
		t.Fatalf("缺资本勾稽")
	}
	if !has("关注", "状态「注销」但仍纳入财务合并报表") {
		t.Fatalf("缺注销仍并表")
	}
	if !has("关注", "管理级次3与产权级次2不一致") {
		t.Fatalf("缺管理级次差异")
	}
	found := false
	for _, m := range missing {
		if strings.Contains(m.Name, "供应链管理") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺缺失字段行")
	}
}

func TestCompute(t *testing.T) {
	cs := Clean(fixtureIndex(t))
	st := Compute(cs, group, 2026)
	if st.Total != 4 {
		t.Fatalf("总户数 = %d, want 4（剔除集团）", st.Total)
	}
	if !st.HasGroup {
		t.Fatal("HasGroup 应为 true")
	}
	if kvGet(st.Relation, "全资") != 1 || kvGet(st.Relation, "控股") != 3 {
		t.Fatalf("关系分布异常: %+v", st.Relation)
	}
	if len(st.NewEst) != 0 || len(st.Canceled) != 1 {
		t.Fatalf("新设/注销计数异常: %d/%d", len(st.NewEst), len(st.Canceled))
	}
	if len(st.NotConsolidated) != 1 {
		t.Fatalf("未并表计数 = %d, want 1", len(st.NotConsolidated))
	}
	if !strings.Contains(st.Summary, "全资1户") {
		t.Fatalf("摘要异常: %s", st.Summary)
	}
}

func TestReportRoundtrip(t *testing.T) {
	idx := fixtureIndex(t)
	cs := Clean(idx)
	issues, missing := Quality(cs, idx, group)
	st := Compute(cs, group, 2026)
	f, err := BuildReport(cs, issues, missing, st, group)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, sheet := range []string{"总户数", "2026年新设企业户数", "2026年注销企业户数",
		"2026年处置企业户数（含内部划转）", "与财务报表差异部分", "多维统计",
		"质检异常清单", "缺失字段清单", "字段填写率"} {
		if !hasSheet(f, sheet) {
			t.Fatalf("缺工作表: %s", sheet)
		}
	}
	rows, _ := f.GetRows("总户数")
	if len(rows) < 6 {
		t.Fatalf("总户数行数过少: %d", len(rows))
	}
	qrows, _ := f.GetRows("质检异常清单")
	if len(qrows) < 3 || qrows[2][0] != "错误" {
		t.Fatalf("质检清单应按 错误→警告→关注 排序")
	}
}

func hasSheet(f *excelize.File, name string) bool {
	for _, s := range f.GetSheetList() {
		if s == name {
			return true
		}
	}
	return false
}
