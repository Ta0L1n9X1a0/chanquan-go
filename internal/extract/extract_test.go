package extract

import (
	"encoding/json"
	"testing"
)

func TestNormalizeCN(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"武汉 新港 示例商贸", "武汉新港示例商贸"},
		{"2026 年 10 月 3 日", "2026年10月3日"},
		{"根据,合同 约定", "根据，合同约定"},
		{"码头(集团)公司", "码头（集团）公司"},
		{"（2026)", "（2026)"}, // 无汉字语境时括号不转全角（与参照实现一致）
		{"甲\u3000乙", "甲乙"},
		{"甲\u00a0乙", "甲乙"},
		{"ID: 123", "ID: 123"},          // 无中文语境不转全角
		{"A,B 与,汉字", "A,B与，汉字"},         // 仅"与"邻位的逗号转全角（A,B 的逗号不邻汉字）
		{"  多  空格  合并  ", "多空格合并"},      // 纯中文语境空格全删
		{"注销 [2026] 6号", "注销〔2026〕 6号"}, // 方括号转全角；']'与数字间空格保留
	}
	for _, c := range cases {
		if got := normalizeCN(c.in); got != c.want {
			t.Errorf("normalizeCN(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMergePDFParagraphs(t *testing.T) {
	lines := []string{
		"  - 2 -",
		"新港综保〔2026〕54号",
		"签发人：王伟",
		"  一、基本情况",
		"示例商贸新零售有限公司成立于",
		"2017年12月，注册资本2000万元。",
		"  二、申请事项",
	}
	got := mergePDFParagraphs(lines)
	// 参照实现规则：只有缩进行/章节标题行开新段，其余行接上一段
	want := []string{
		"新港综保〔2026〕54号签发人：王伟",
		"一、基本情况示例商贸新零售有限公司成立于2017年12月，注册资本2000万元。",
		"二、申请事项",
	}
	if len(got) != len(want) {
		t.Fatalf("段数: got %d want %d (%q)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 段: got %q want %q", i, got[i], want[i])
		}
	}
}

func TestPageNoRegexes(t *testing.T) {
	pageNo := []string{"  - 2 -", "— 13 —", "-2-", "　－ 3 －", "_40_"}
	for _, s := range pageNo {
		if !rePageNoLine.MatchString(s) {
			t.Errorf("应识别为页码行: %q", s)
		}
	}
	notPageNo := []string{"2026年12月", "一、基本情况", "- 2026 -"}
	for _, s := range notPageNo {
		if rePageNoLine.MatchString(s) {
			t.Errorf("不应识别为页码行: %q", s)
		}
	}
	strict := []string{"-2-", "—13—", "－3－"}
	for _, s := range strict {
		if !rePageNoStrip.MatchString(s) {
			t.Errorf("应识别为严格页码: %q", s)
		}
	}
	if rePageNoStrip.MatchString("2") {
		t.Error("无破折号的序号不应识别为严格页码")
	}
}

// rowCells 的核心行为：按列坐标归位、从名称列摘出信用代码、残字退回名称列。
func TestRowCellsUSCCExtraction(t *testing.T) {
	anchors := []float64{10, 60, 160, 240, 300, 360, 420}
	row := pdfRow{words: []bboxWord{
		{page: 1, x: 10, text: "1"},
		{page: 1, x: 60, text: "示例商贸"},
		{page: 1, x: 62, text: "新零售有限公司914201100"},
		{page: 1, x: 70, text: "MA49KQKXY"}, // 拼上名称列尾部 = 18 位代码
		{page: 1, x: 240, text: "企业法人"},
		{page: 1, x: 300, text: "2000万元"},
		{page: 1, x: 360, text: "2000万元"},
		{page: 1, x: 420, text: "100%"},
	}}
	// 名称列(60)与代码列(160)之间：词 x=62 离 60 最近 → 名称列；x=70 也归名称列
	got := rowCells(row, anchors)
	if !reUSCCToken.MatchString(got[2]) {
		t.Errorf("第 3 列应提取出完整信用代码，got %q", got[2])
	}
	if got[1] != "示例商贸新零售有限公司" {
		t.Errorf("名称列应摘除代码残片，got %q", got[1])
	}
}

func TestBlockJSON(t *testing.T) {
	pb, _ := json.Marshal(Block{Kind: "p", Text: "甲"})
	if string(pb) != `["p","甲"]` {
		t.Errorf("段落块 JSON: %s", pb)
	}
	tb, _ := json.Marshal(Block{Kind: "tbl", Index: 3})
	if string(tb) != `["tbl",3]` {
		t.Errorf("表格块 JSON: %s", tb)
	}
	var b Block
	if err := json.Unmarshal([]byte(`["tbl",2]`), &b); err != nil {
		t.Fatal(err)
	}
	if b.Kind != "tbl" || b.Index != 2 {
		t.Errorf("解析结果: %+v", b)
	}
}
