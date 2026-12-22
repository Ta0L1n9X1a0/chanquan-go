package render

import (
	"strings"
	"testing"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

func TestSplitTitle(t *testing.T) {
	group := "示例控股集团有限公司"
	companies := []parse.Company{{Name: "示例商贸新零售有限公司"}}
	tokens := TitleTokens(group, "注销", companies)
	lines := SplitTitle(tokens, 18)
	joined := strings.Join(lines, "")
	want := group + "关于办理所属示例商贸新零售有限公司注销产权登记的请示"
	if joined != want {
		t.Errorf("断行拼回不一致: %q", joined)
	}
	for _, l := range lines {
		if len([]rune(l)) > 18 {
			t.Errorf("行超宽: %q", l)
		}
	}
	// 末行不留 2—3 字
	if len(lines) >= 2 {
		last := runeLen(lines[len(lines)-1])
		prev := runeLen(lines[len(lines)-2])
		if last >= 1 && last <= 3 && prev > 6 {
			t.Errorf("末行过短未回填: %q", lines)
		}
	}
}

func TestNumCell(t *testing.T) {
	cases := []struct{ in, want string }{
		{"100%", "100"},
		{" 100 %", "100"},
		{"1,000.50", "1,000.50"},
		{"2000万元", "2000万元"}, // 非数字列原样（仅去空白）
	}
	for _, c := range cases {
		if got := numCell(c.in); got != c.want {
			t.Errorf("numCell(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSafeFilename(t *testing.T) {
	long := strings.Repeat("长", 130)
	fn := SafeFilename("示例控股集团有限公司关于办理所属" + long + "的请示")
	if strings.HasSuffix(strings.TrimSuffix(fn, ".docx"), "长") &&
		len(fn) > 200 {
		t.Errorf("文件名超长: %d 字节", len(fn))
	}
	if !strings.HasSuffix(fn, ".docx") {
		t.Errorf("应保留后缀: %q", fn)
	}
	bad := SafeFilename("标题: 含/非法*字符?")
	if strings.ContainsAny(bad, `:/\*?`) {
		t.Errorf("非法字符未清除: %q", bad)
	}
}

func TestOutFilename(t *testing.T) {
	group := "示例控股集团有限公司"
	one := OutFilename(group, "注销", []parse.Company{{Name: "示例商贸公司"}})
	if one != group+"关于办理所属示例商贸公司注销产权登记的请示.docx" {
		t.Errorf("单户文件名: %q", one)
	}
	two := OutFilename(group, "变动", []parse.Company{
		{Name: "A公司"}, {Name: "B公司"}})
	want := group + "关于办理所属A公司、B公司2户子公司变动产权登记的请示.docx"
	if two != want {
		t.Errorf("两户文件名: %q", two)
	}
	three := OutFilename(group, "占有", []parse.Company{
		{Name: "A公司"}, {Name: "B公司"}, {Name: "C公司"}})
	want = group + "关于办理所属A公司、B公司等3户子公司占有产权登记的请示.docx"
	if three != want {
		t.Errorf("三户文件名: %q", three)
	}
}

func TestBuildBasic(t *testing.T) {
	c := &parse.Company{Name: "示例商贸公司", Est: "2017年12月", Level: "三级",
		Relation: "全资", RegCapital: "2000万元", Category: "国有控股企业"}
	got := BuildBasic("示例控股集团有限公司", "占有", c)
	want := "示例商贸公司成立于2017年12月，是示例控股集团有限公司的三级子公司，" +
		"与示例控股集团有限公司关系为全资，注册资本2000万元，企业类别为国有控股企业。"
	if got != want {
		t.Errorf("基本情况句:\n got : %q\n want: %q", got, want)
	}
}

func TestBuildRequestTextDefaultMaterials(t *testing.T) {
	got := BuildRequestText("集团", nil, "占有", []parse.Company{{Name: "A公司"}})
	if !strings.Contains(got, "名称自主申报告知书") {
		t.Errorf("缺省材料清单未生效: %q", got)
	}
	if !strings.Contains(got, "现申请办理上述子公司占有产权登记。") {
		t.Errorf("请示事项结尾: %q", got)
	}
}
