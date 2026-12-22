// Package extract —— DOCX 提取：解 zip 直读 word/document.xml。
// 文本语义复刻 python-docx 1.2.0（参照实现实际安装版本）。
package extract

import (
	"archive/zip"
	"fmt"
	"strings"
)

func extractDOCX(path string) (*Extracted, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, &ExtractError{fmt.Sprintf("docx 打开失败（文件可能已损坏或被加密）：%s", err)}
	}
	defer zr.Close()
	var docXML *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docXML = f
			break
		}
	}
	if docXML == nil {
		return nil, &ExtractError{"docx 打开失败（文件可能已损坏或被加密）：缺少 word/document.xml"}
	}
	rc, err := docXML.Open()
	if err != nil {
		return nil, &ExtractError{fmt.Sprintf("docx 打开失败（文件可能已损坏或被加密）：%s", err)}
	}
	defer rc.Close()
	root, err := parseXMLTree(rc)
	if err != nil {
		return nil, &ExtractError{fmt.Sprintf("docx 打开失败（文件可能已损坏或被加密）：%s", err)}
	}
	body := findChild(root, "body")
	if body == nil {
		return nil, &ExtractError{"docx 打开失败（文件可能已损坏或被加密）：缺少 body"}
	}
	var paragraphs []string
	var tables [][][]string
	var blocks []Block
	for _, child := range body.children {
		switch child.local {
		case "p":
			txt := normalizeCN(pText(child))
			paragraphs = append(paragraphs, txt)
			blocks = append(blocks, Block{Kind: "p", Text: txt})
		case "tbl":
			rows := tableRows(child)
			var kept [][]string
			for _, r := range rows {
				if !allCellsEmpty(r) {
					kept = append(kept, r)
				}
			}
			if len(kept) > 0 {
				tables = append(tables, kept)
				blocks = append(blocks, Block{Kind: "tbl", Index: len(tables) - 1})
			}
		}
	}
	return &Extracted{
		Path:       path,
		Kind:       "docx",
		Paragraphs: paragraphs,
		Tables:     tables,
		Blocks:     blocks,
		Warnings:   []string{},
	}, nil
}

// pText 对应 python-docx CT_P.text：直接子级 w:r 与 w:hyperlink 按文档顺序取文本
// （超链接可见文本并入段落）。
func pText(p *xnode) string {
	var sb strings.Builder
	for _, c := range p.children {
		switch c.local {
		case "r":
			sb.WriteString(runText(c))
		case "hyperlink":
			for _, hc := range c.children {
				if hc.local == "r" {
					sb.WriteString(runText(hc))
				}
			}
		}
	}
	return sb.String()
}

// runText 对应 python-docx CT_R.text：w:t→文本、w:tab→\t、w:cr→\n、
// w:br→\n（分页/分栏为空串）、w:noBreakHyphen→"-"、w:ptab→\t；其余忽略。
func runText(r *xnode) string {
	var sb strings.Builder
	for _, c := range r.children {
		switch c.local {
		case "t":
			sb.WriteString(c.text.String())
		case "tab":
			sb.WriteString("\t")
		case "cr":
			sb.WriteString("\n")
		case "br":
			switch c.attrs["type"] {
			case "page", "column":
			default:
				sb.WriteString("\n")
			}
		case "noBreakHyphen":
			sb.WriteString("-")
		case "ptab":
			sb.WriteString("\t")
		}
	}
	return sb.String()
}

// cellText 对应 _Cell.text（单元格内段落以 \n 相接）＋ _cell_text（去所有空白）。
func cellText(tc *xnode) string {
	var parts []string
	for _, c := range tc.children {
		if c.local == "p" {
			parts = append(parts, pText(c))
		}
	}
	return stripAllSpace(strings.Join(parts, "\n"))
}

type tcInfo struct {
	span   int
	merged bool
	text   string
}

// tableRows 对应 python-docx _Row.cells：gridSpan 按网格列展开重复同一单元格；
// vMerge=continue 向上递归取根单元格文本。
func tableRows(tbl *xnode) [][]string {
	var trs []*xnode
	for _, c := range tbl.children {
		if c.local == "tr" {
			trs = append(trs, c)
		}
	}
	rows := make([][]tcInfo, len(trs))
	for ri, tr := range trs {
		for _, tc := range tr.children {
			if tc.local != "tc" {
				continue
			}
			rows[ri] = append(rows[ri], tcInfo{
				span:   gridSpanOf(tc),
				merged: vMergeVal(tc) == "continue",
				text:   cellText(tc),
			})
		}
	}
	out := make([][]string, 0, len(rows))
	for ri := range rows {
		var cells []string
		off := 0
		for _, tc := range rows[ri] {
			txt := tc.text
			if tc.merged {
				txt = resolveAbove(rows, ri, off)
			}
			for k := 0; k < tc.span; k++ {
				cells = append(cells, txt)
			}
			off += tc.span
		}
		out = append(out, cells)
	}
	return out
}

// resolveAbove 找上一行覆盖同一网格偏移的单元格；若其仍是合并行则继续向上。
func resolveAbove(rows [][]tcInfo, ri, off int) string {
	for r := ri - 1; r >= 0; r-- {
		start := 0
		for _, tc := range rows[r] {
			if off >= start && off < start+tc.span {
				if tc.merged {
					break
				}
				return tc.text
			}
			start += tc.span
		}
	}
	return ""
}

func gridSpanOf(tc *xnode) int {
	tcPr := findChild(tc, "tcPr")
	if tcPr == nil {
		return 1
	}
	gs := findChild(tcPr, "gridSpan")
	if gs == nil {
		return 1
	}
	if n := parseIntDefault(gs.attrs["val"], 1); n >= 1 {
		return n
	}
	return 1
}

// vMergeVal：w:vMerge 存在时缺省 val 即 "continue"（对应 CT_TcPr.vMerge_val）。
func vMergeVal(tc *xnode) string {
	tcPr := findChild(tc, "tcPr")
	if tcPr == nil {
		return ""
	}
	vm := findChild(tcPr, "vMerge")
	if vm == nil {
		return ""
	}
	if v := vm.attrs["val"]; v != "" {
		return v
	}
	return "continue"
}

func allCellsEmpty(r []string) bool {
	for _, c := range r {
		if c != "" {
			return false
		}
	}
	return true
}
