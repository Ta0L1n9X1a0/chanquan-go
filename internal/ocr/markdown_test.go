package ocr

import (
	"strings"
	"testing"
)

func TestParseHTMLTable(t *testing.T) {
	html := "<table><tr><td>序号</td><td colspan=\"2\">出资人</td></tr>" +
		"<tr><td>1</td><td>甲公司</td><td>乙公司</td></tr></table>"
	grid := parseHTMLTable(html)
	want := [][]string{{"序号", "出资人", "出资人"}, {"1", "甲公司", "乙公司"}}
	if len(grid) != 2 {
		t.Fatalf("行数: got %d want 2 (%v)", len(grid), grid)
	}
	for i := range want {
		if strings.Join(grid[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("第 %d 行: got %v want %v", i, grid[i], want[i])
		}
	}
}

func TestParseHTMLTableRowSpan(t *testing.T) {
	html := "<table><tr><td rowspan=\"2\">A</td><td>B</td></tr>" +
		"<tr><td>C</td></tr></table>"
	grid := parseHTMLTable(html)
	want := [][]string{{"A", "B"}, {"A", "C"}}
	if len(grid) != 2 {
		t.Fatalf("行数: got %d (%v)", len(grid), grid)
	}
	for i := range want {
		if strings.Join(grid[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("第 %d 行: got %v want %v", i, grid[i], want[i])
		}
	}
}

func TestMarkdownToExtractedBasics(t *testing.T) {
	md := "![图](x.png)\n\n" +
		"# 一、基本情况\n\n" +
		"示例商贸新零售有限公\n\n" +
		"司成立于2017年12月，\n\n" +
		"  - 2 -\n\n" +
		"注册资本2000万元。\n\n" +
		"<table><tr><td>序号</td><td>出资人名称</td></tr>" +
		"<tr><td>1</td><td>甲公司</td></tr></table>\n"
	got := MarkdownToExtracted(md, "/tmp/x.pdf")
	if got.Kind != "pdf" {
		t.Errorf("kind: %s", got.Kind)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "PaddleOCR-VL") {
		t.Errorf("warnings: %v", got.Warnings)
	}
	// "有限公"+"司成立…" 合并且边界字去重；"…12月，"+"注册资本…" 未以句末
	// 标点结束 → 合并；"注册资本2000万元。" 句末 → 新段
	wantParas := []string{"一、基本情况", "示例商贸新零售有限公司成立于2017年12月，注册资本2000万元。"}
	if len(got.Paragraphs) != 2 {
		t.Fatalf("段落: got %q", got.Paragraphs)
	}
	for i := range wantParas {
		if got.Paragraphs[i] != wantParas[i] {
			t.Errorf("第 %d 段: got %q want %q", i, got.Paragraphs[i], wantParas[i])
		}
	}
	if len(got.Tables) != 1 || got.Tables[0][0][0] != "序号" || got.Tables[0][1][1] != "甲公司" {
		t.Errorf("表格: %v", got.Tables)
	}
	// 块序：p, p, tbl
	if len(got.Blocks) != 3 || got.Blocks[0].Kind != "p" || got.Blocks[2].Kind != "tbl" {
		t.Errorf("块序: %+v", got.Blocks)
	}
}

func TestMarkdownSection2Numbering(t *testing.T) {
	md := "二、产权变动登记事项\n\n" +
		"## 增资情况\n\n" +
		"## 企业名称变更\n\n" +
		"三、其他\n\n" +
		"## 任意标题\n"
	got := MarkdownToExtracted(md, "/tmp/x.pdf")
	want := []string{"二、产权变动登记事项", "1.增资情况", "2.企业名称变更", "三、其他", "任意标题"}
	if len(got.Paragraphs) != len(want) {
		t.Fatalf("段落: got %q want %q", got.Paragraphs, want)
	}
	for i := range want {
		if got.Paragraphs[i] != want[i] {
			t.Errorf("第 %d 段: got %q want %q", i, got.Paragraphs[i], want[i])
		}
	}
}

func TestJoinLineDedupe(t *testing.T) {
	if got := joinLine("统一用", "用代码列"); got != "统一用代码列" {
		t.Errorf("边界字应去重: %q", got)
	}
	if got := joinLine("统一", "用代码列"); got != "统一用代码列" {
		t.Errorf("非重复边界字应保留: %q", got)
	}
}
