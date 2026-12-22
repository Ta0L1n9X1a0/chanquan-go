// markdown → Extracted 的忠实移植（对应 paddle_vl.markdown_to_extracted）：
// 去图片占位 → 按 <table> 分段 → HTML 表格转网格 / 文本三遍处理
// （按空行切块 → 合并被 OCR 空行拆散的段落 → "二、" 小节裸标题补编号）。
package ocr

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
)

var (
	reImgDiv   = regexp.MustCompile(`(?is)<div\b[^>]*>.*?</div>`)
	reDivTag   = regexp.MustCompile(`(?i)</?div\b[^>]*>`)
	reMDImg    = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	reImgTag   = regexp.MustCompile(`(?i)<img\b[^>]*/?>`)
	reTable    = regexp.MustCompile(`(?is)(<table\b.*?</table>)`)
	reHTMLTag  = regexp.MustCompile(`<[^>]+>`)
	rePageNo   = regexp.MustCompile(`^[\s\v\p{Z}\x{0085}\-\x{2013}\x{2014}\x{FF0D}_]*[0-9]{1,3}[\s\v\p{Z}\x{0085}\-\x{2013}\x{2014}\x{FF0D}_]*$`)
	reHeading  = regexp.MustCompile(`^#{1,6}\s*`)
	reStruct   = regexp.MustCompile(`^(?:[一二三四五六七八九十]+、|[（(][一二三四五六七八九十]+[）)]|[0-9]{1,2}[.、]|附件|承诺书|变更前|变更后|现向|省政府国资委)`)
	reSection1 = regexp.MustCompile(`^[一二三四五六七八九十]+、`)
	reSection2 = regexp.MustCompile(`^二、`)
	reCompSub  = regexp.MustCompile(`^[（(][一二三四五六七八九十]+[）)]`)
	reOrgSuf   = regexp.MustCompile(`(?:公司|厂|矿|中心|集团|研究院|研究所|科研所|医院|学校|合作社|银行|支行|事务所|码头|营业部|设计院|供销社|工作站|客运站|商行|商店|商场|总店|基地)$`)

	reTableCell = regexp.MustCompile(`(?is)<(/?)(tr|td|th)\b([^>]*)>`)
	reEntity    = regexp.MustCompile(`&(#[xX]?[0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]{1,10});`)
)

const terminalPunct = "。：；！？"

// MarkdownToExtracted 对应 markdown_to_extracted。
func MarkdownToExtracted(md string, path string) *extract.Extracted {
	md = reImgDiv.ReplaceAllStringFunc(md, func(block string) string {
		if strings.Contains(strings.ToLower(block), "<img") {
			return ""
		}
		return reDivTag.ReplaceAllString(block, "")
	})
	md = reMDImg.ReplaceAllString(md, "")
	md = reImgTag.ReplaceAllString(md, "")

	var paragraphs []string
	var tables [][][]string
	var blocks []extract.Block

	emit := func(text string) {
		para := extract.NormalizeCN(text)
		if para != "" {
			paragraphs = append(paragraphs, para)
			blocks = append(blocks, extract.Block{Kind: "p", Text: para})
		}
	}

	inSec2 := false
	subN := 0
	for _, seg := range splitByTable(md) {
		if strings.TrimSpace(seg.text) == "" {
			continue
		}
		if seg.isTable {
			grid := parseHTMLTable(seg.text)
			if len(grid) > 0 {
				tables = append(tables, grid)
				blocks = append(blocks, extract.Block{Kind: "tbl", Index: len(tables) - 1})
			}
			continue
		}
		text := reHTMLTag.ReplaceAllString(seg.text, "")
		text = strings.ReplaceAll(text, "**", "")

		// 一遍：按空行切块，记录块首是否为 markdown 标题
		type rawBlock struct {
			heading bool
			lines   []string
		}
		var raw []rawBlock
		var curLines []string
		curHeading := false
		for _, line := range strings.Split(text, "\n") {
			s := strings.TrimSpace(line)
			if s == "" || rePageNo.MatchString(s) {
				if len(curLines) > 0 {
					raw = append(raw, rawBlock{curHeading, curLines})
					curLines, curHeading = nil, false
				}
				continue
			}
			heading := reHeading.MatchString(s)
			s = reHeading.ReplaceAllString(s, "")
			if len(curLines) == 0 {
				curHeading = heading
			}
			curLines = append(curLines, s)
		}
		if len(curLines) > 0 {
			raw = append(raw, rawBlock{curHeading, curLines})
		}

		// 二遍：合并被 OCR 空行拆散的段落（上段未以句末标点结束且本块非结构性开头）
		type mergedBlock struct {
			heading bool
			body    string
		}
		var merged []mergedBlock
		for _, rb := range raw {
			body := strings.Join(rb.lines, "")
			structural := rb.heading || reStruct.MatchString(body)
			if len(merged) > 0 && !structural {
				prev := &merged[len(merged)-1]
				if !prev.heading && prev.body != "" &&
					!strings.ContainsRune(terminalPunct, lastRune(prev.body)) {
					prev.body = joinLine(prev.body, body)
					continue
				}
			}
			merged = append(merged, mergedBlock{rb.heading, body})
		}

		// 三遍：二、产权变动登记事项 内的裸标题补编号（1.增资 2.企业名称变更…）
		for _, mb := range merged {
			heading, body := mb.heading, mb.body
			if reSection2.MatchString(body) {
				inSec2, subN = true, 0
			} else if reSection1.MatchString(body) {
				inSec2 = false
			}
			isCompanyMarker := reCompSub.MatchString(body) || reOrgSuf.MatchString(body)
			if inSec2 && isCompanyMarker {
				subN = 0
			}
			if inSec2 && heading && !reStruct.MatchString(body) &&
				!reOrgSuf.MatchString(body) && runeLen(body) <= 30 {
				subN++
				body = strconv.Itoa(subN) + "." + body
			}
			emit(body)
		}
	}

	return &extract.Extracted{
		Path:       path,
		Kind:       "pdf",
		Paragraphs: paragraphs,
		Tables:     tables,
		Blocks:     blocks,
		Warnings:   []string{"扫描件经 PaddleOCR-VL 识别，全部要素请逐项人工核对。"},
	}
}

type mdSegment struct {
	text    string
	isTable bool
}

// splitByTable 对应 _TABLE.split(md)（带捕获组：表格段含 <table>…</table>）。
func splitByTable(md string) []mdSegment {
	locs := reTable.FindAllStringSubmatchIndex(md, -1)
	var segs []mdSegment
	prev := 0
	for _, loc := range locs {
		if mid := md[prev:loc[0]]; mid != "" {
			segs = append(segs, mdSegment{text: mid})
		}
		segs = append(segs, mdSegment{text: md[loc[0]:loc[1]], isTable: true})
		prev = loc[1]
	}
	if rest := md[prev:]; rest != "" {
		segs = append(segs, mdSegment{text: rest})
	}
	return segs
}

// joinLine 软换行拼接：OCR 常在换行处重复边界字（"信用"+"用代码"），去重。
// 注意 _is_cjk 只认 4E00–9FFF（与提取层的判定范围不同，属参照实现原貌）。
func joinLine(prev, line string) string {
	if prev != "" && line != "" {
		pr := []rune(prev)
		lr := []rune(line)
		last := pr[len(pr)-1]
		if last >= 0x4E00 && last <= 0x9FFF && last == lr[0] {
			line = string(lr[1:])
		}
	}
	return prev + line
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func runeLen(s string) int { return len([]rune(s)) }

// ---- HTML 表格 → 网格 ----

// parseHTMLTable 对应 _TableParser：合并单元格按 python-docx 语义重复填充文本。
func parseHTMLTable(html string) [][]string {
	var rows [][]string
	occupied := map[int]map[int]bool{}
	row := -1
	col := 0
	inCell := false
	var cellBuf strings.Builder
	colSpan, rowSpan := 1, 1

	flushCell := func() {
		text := stripAllSpace(cellBuf.String())
		cellBuf.Reset()
		for occupied[row][col] {
			col++
		}
		for dr := 0; dr < rowSpan; dr++ {
			occ := occupied[row+dr]
			if occ == nil {
				occ = map[int]bool{}
				occupied[row+dr] = occ
			}
			for dc := 0; dc < colSpan; dc++ {
				occ[col+dc] = true
				for len(rows) <= row+dr {
					rows = append(rows, []string{})
				}
				r := rows[row+dr]
				for len(r) <= col+dc {
					r = append(r, "")
				}
				rows[row+dr] = r
				r[col+dc] = text
			}
		}
		col += colSpan
	}

	last := 0
	for _, loc := range reTableCell.FindAllStringSubmatchIndex(html, -1) {
		if inCell && loc[0] > last {
			cellBuf.WriteString(stripTagsDecode(html[last:loc[0]]))
		}
		closing := html[loc[2]:loc[3]] == "/"
		tag := strings.ToLower(html[loc[4]:loc[5]])
		attrs := ""
		if loc[6] >= 0 {
			attrs = html[loc[6]:loc[7]]
		}
		switch tag {
		case "tr":
			if !closing {
				row++
				col = 0
				for len(rows) <= row {
					rows = append(rows, []string{})
				}
			}
		case "td", "th":
			if closing {
				if inCell {
					flushCell()
					inCell = false
				}
			} else {
				// 参照实现：td 开始无条件重置 _cell（未闭合的上一格内容丢弃）
				if inCell {
					cellBuf.Reset()
				}
				inCell = true
				cellBuf.Reset()
				colSpan = maxInt(1, parseIntDefault(attrVal(attrs, "colspan"), 1))
				rowSpan = maxInt(1, parseIntDefault(attrVal(attrs, "rowspan"), 1))
			}
		}
		last = loc[1]
	}
	// 过滤整行空白行（对应 [r for r in parser.rows if any(c.strip() for c in r)]）
	var out [][]string
	for _, r := range rows {
		keep := false
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				keep = true
				break
			}
		}
		if keep {
			out = append(out, r)
		}
	}
	return out
}

// stripTagsDecode 去掉数据段里的其他标签并解码 HTML 实体
// （对应 HTMLParser convert_charrefs=True 的数据语义）。
func stripTagsDecode(s string) string {
	return decodeEntities(reHTMLTag.ReplaceAllString(s, ""))
}

var namedEntities = map[string]string{
	"amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'",
	"nbsp": " ", "ensp": " ", "emsp": " ", "thinsp": " ",
	"mdash": "—", "ndash": "–", "hellip": "…", "middot": "·",
	"times": "×", "divide": "÷", "laquo": "«", "raquo": "»",
	"ldquo": "“", "rdquo": "”", "lsquo": "‘", "rsquo": "’",
	"copy": "©", "reg": "®", "deg": "°", "plusmn": "±",
}

func decodeEntities(s string) string {
	return reEntity.ReplaceAllStringFunc(s, func(m string) string {
		body := m[1 : len(m)-1]
		if body[0] == '#' {
			num := body[1:]
			var n int64
			if len(num) > 0 && (num[0] == 'x' || num[0] == 'X') {
				v, err := strconv.ParseInt(num[1:], 16, 32)
				if err != nil {
					return m
				}
				n = v
			} else {
				v, err := strconv.ParseInt(num, 10, 32)
				if err != nil {
					return m
				}
				n = v
			}
			return string(rune(n))
		}
		if v, ok := namedEntities[body]; ok {
			return v
		}
		return m
	})
}

// attrVal 从属性串里取指定属性值（不带引号/单引号/双引号）。
func attrVal(attrs, name string) string {
	re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"/>]+))`)
	m := re.FindStringSubmatch(attrs)
	if m == nil {
		return ""
	}
	for _, v := range m[1:] {
		if v != "" {
			return v
		}
	}
	return ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func parseIntDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// stripAllSpace 与提取层同语义：去所有空白（Python \s+ → ""）。
func stripAllSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
