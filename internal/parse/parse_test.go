package parse

import (
	"strings"
	"testing"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
)

func TestDedupeTokens(t *testing.T) {
	cases := []struct{ in, want string }{
		{"继续继续履行职责", "继续履行职责"},
		{"公司公司名称", "公司名称"},
		{"认认真真完成工作", "认认真真完成工作"},         // AABB 叠词不匹配（组内字符不等）
		{"研究研究决定", "研究决定"},               // 双字词紧邻重复去重
		{"示例商贸新应收账款", "示例商贸新应收账款"},       // 非紧邻重复不动
		{"已已按要求完成相关工作作", "已已按要求完成相关工作作"}, // 单字重复不在 {2,4} 组范围
		{"", ""},
		{"abcbc", "abcbc"}, // 非 CJK 不动
	}
	for _, c := range cases {
		if got := DedupeTokens(c.in); got != c.want {
			t.Errorf("DedupeTokens(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCompleteNameFragments(t *testing.T) {
	name := "示例商贸新零售有限公司"
	got, changed := CompleteNameFragments("追收示例商贸新应收账款", name)
	if !changed {
		t.Fatal("应发生补全")
	}
	if got != "追收示例商贸新零售有限公司应收账款" {
		t.Errorf("补全结果: %q", got)
	}
	// 最长片段"示例商贸新"整段命中且左侧为空 → 整体替换（与参照实现一致）
	got, changed = CompleteNameFragments("示例商贸新应收账款", name)
	if !changed {
		t.Fatal("最长片段整段命中应发生替换")
	}
	if got != "示例商贸新零售有限公司应收账款" {
		t.Errorf("整段命中替换结果: %q", got)
	}
	// 真正的"左侧已属同一名称"场景：完整名称+业务名词，
	// 最长片段（name[1:]+名词）的左侧"武"字可续全名称 → 不改写
	//（这正是参照实现防止"正常的公司应收账款被误改"的机制）
	got, changed = CompleteNameFragments("示例商贸新零售有限公司应收账款", name)
	if changed {
		t.Errorf("左侧已属同一名称不应改写: %q", got)
	}
}

func TestCleanCompanyName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"所属示例商贸公司子企业", "示例商贸公司"},
		// "（一）"前缀由四路兜底的路由正则剥掉；清洗函数只负责量词/结构词，
		// 先剥半边括号后已不匹配前缀模式（与参照实现一致）
		{"（一）示例控股集团", "一）示例控股集团"},
		// 尾部量词剥除后交由 _split_names 按顿号切分
		{"A公司、B公司等2户子公司", "A公司、B公司"},
		{"我司所属示例商贸有限公司", "示例商贸有限公司"},
	}
	for _, c := range cases {
		if got := CleanCompanyName(c.in); got != c.want {
			t.Errorf("CleanCompanyName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestIsCompanyName(t *testing.T) {
	valid := []string{"示例商贸新零售有限公司", "荆州港机厂", "湖北省航运公司襄阳分公司"}
	for _, s := range valid {
		if !IsCompanyName(s) {
			t.Errorf("应判为合法公司名: %q", s)
		}
	}
	invalid := []string{"示例商贸等", "示例商贸的", "某某公司、某某公司", "示例商贸新零售有限责"}
	for _, s := range invalid {
		if IsCompanyName(s) {
			t.Errorf("不应判为合法公司名: %q", s)
		}
	}
}

func TestInsertNarrationLine(t *testing.T) {
	n := "2025年3月1日，完成审计。2026年1月5日，股东会决议。"
	got := InsertNarrationLine(n, "2025年10月1日，完成评估。")
	want := "2025年3月1日，完成审计。2025年10月1日，完成评估。2026年1月5日，股东会决议。"
	if got != want {
		t.Errorf("插入结果:\n got : %q\n want: %q", got, want)
	}
	got = InsertNarrationLine("", "补充一句")
	if got != "补充一句。" {
		t.Errorf("空叙述应直接返回: %q", got)
	}
}

func TestDetectKind(t *testing.T) {
	if k := DetectKind("关于办理A公司注销产权登记的请示", "", ""); k != "注销" {
		t.Errorf("注销判定: %q", k)
	}
	if k := DetectKind("关于办理A公司增资的请示", "", ""); k != "变动" {
		t.Errorf("变动判定: %q", k)
	}
	if k := DetectKind("", "我司现申请办理A公司占有产权登记。有关情况报告如下：…", ""); k != "占有" {
		t.Errorf("正文兜底判定: %q", k)
	}
	if k := DetectKind("任意", "任意", "变动"); k != "变动" {
		t.Errorf("强制类型: %q", k)
	}
	if k := DetectKind("关于办理某某公司设立的请示", "", ""); k != "" {
		t.Errorf("未识别应为空: %q", k)
	}
}

func TestParseSynthetic(t *testing.T) {
	doc := []string{
		"示例控股集团有限公司关于办理所属示例商贸有限公司占有产权登记的请示",
		"示例控股集团有限公司：",
		"按照《湖北省国家出资企业产权登记管理实施办法》（鄂国资规〔2012〕8号）规定，" +
			"我公司现申请办理示例商贸有限公司占有产权登记。有关情况报告如下：",
		"一、企业基本情况",
		"示例商贸有限公司成立于2017年12月，注册地为示例市云谷区，为三级子公司，" +
			"关系为全资子公司，注册资本2000万元，实收资本2000万元，" +
			"统一社会信用代码为91110000MA49KQKXYZ，组织形式为有限责任公司，" +
			"企业类别为国有控股，公司主要行业为装卸搬运和仓储业。",
		"二、企业出资人情况",
		"出资人情况如下：",
		"三、相关经济行为说明",
		"根据示例控股集团有限公司总经理办公会决议，投资设立示例商贸有限公司。",
		"四、请示事项",
		"内容包括：公司章程、验资报告等，符合有关规定。",
	}
	table := [][]string{
		{"序号", "出资人名称", "统一社会信用代码", "出资人类别", "实缴注册资本（万元）", "认缴注册资本（万元）", "股权比例（%）"},
		{"1", "示例控股集团有限公司", "91110000MA1111111X", "企业法人", "10000万元", "10000万元", "100%"},
	}
	req, err := Parse(&extract.Extracted{Paragraphs: doc, Tables: [][][]string{table}},
		"示例控股集团有限公司", "省政府国资委", "")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if req.Kind != "占有" {
		t.Errorf("类型: %s", req.Kind)
	}
	if len(req.Companies) != 1 || req.Companies[0].Name != "示例商贸有限公司" {
		t.Fatalf("企业: %+v", req.Companies)
	}
	c := req.Companies[0]
	if c.Est != "2017年12月" || c.Level != "三级" || c.Relation != "全资" ||
		c.RegCapital != "2000万元" || c.Uscc != "91110000MA49KQKXYZ" ||
		c.Category != "国有控股企业" {
		t.Errorf("基本情况字段: %+v", c)
	}
	if len(c.Investors) != 1 { // 表头行由 normTable 剔除（渲染层统一生成表头）
		t.Errorf("出资人表数据行数: %d", len(c.Investors))
	}
	if len(req.Materials) != 2 {
		t.Errorf("材料清单: %v", req.Materials)
	}
	if req.AlreadyGroup {
		t.Error("不应判定为集团版")
	}
	if !strings.Contains(req.Companies[0].Narration, "总经理办公会决议") {
		t.Errorf("叙述段: %q", c.Narration)
	}
}
