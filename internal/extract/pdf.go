// Package extract —— PDF 提取：pdftotext 文字层 + bbox 坐标重建出资人表。
// 对应 Python 参照实现 提取.py 的 PDF 部分，行为逐条对应。
package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const minTextChars = 200 // PDF 文字层字符数下限（低于此值视为扫描件）

var (
	reUSCCToken   = regexp.MustCompile(`^[0-9A-Z]{18}$`) // 18 位统一社会信用代码（整串）
	reUSCCInText  = regexp.MustCompile(`[0-9A-Z]{18}`)   // 文本里的 18 位片段（左最匹配）
	rePageNoLine  = regexp.MustCompile(`^[\s\v\p{Z}\x{0085}\-\x{2013}\x{2014}\x{FF0D}_]*[0-9]{1,3}[\s\v\p{Z}\x{0085}\-\x{2013}\x{2014}\x{FF0D}_]*$`)
	rePageNoStrip = regexp.MustCompile(`^[\-\x{2013}\x{2014}\x{FF0D}_]{1,2}[0-9]{1,3}[\-\x{2013}\x{2014}\x{FF0D}_]{1,2}$`)
	reSectionHead = regexp.MustCompile(`^[\s\v\p{Z}\x{0085}]*[一二三四五六七八九十]{1,3}[\s\v\p{Z}\x{0085}]*、`)
	reParenCnHead = regexp.MustCompile(`^[\s\v\p{Z}\x{0085}]*[（(][一二三四五六七八九十]+[）)]`)
)

// columnLabels 是出资人表 7 列的列名（用于在 PDF 里定位列坐标）：
// 先精确匹配、再前缀匹配。
var columnLabels = []struct{ cands []string }{
	{[]string{"序号"}},
	{[]string{"出资人名称"}},
	{[]string{"统一社会信用代码"}},
	{[]string{"出资人类别", "类别"}},
	{[]string{"实缴注册资本", "实缴"}},
	{[]string{"认缴注册资本", "认缴"}},
	{[]string{"股权比例", "股权"}},
}

var tableHeader = []string{"序号", "出资人名称", "统一社会信用代码", "出资人类别",
	"实缴注册资本（万元）", "认缴注册资本（万元）", "股权比例（%）"}

// ---- pdftotext 调用 ----

// pdftotextPath 解析 pdftotext 可执行文件：PATH 优先，其次 Windows 分发包的
// 便携位置（exe 同目录 / poppler\bin\），保证单文件夹分发即可用。
func pdftotextPath() (string, error) {
	if p, err := exec.LookPath("pdftotext"); err == nil {
		return p, nil
	}
	name := "pdftotext"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exeDir, err := os.Executable(); err == nil {
		dir := filepath.Dir(exeDir)
		for _, cand := range []string{
			filepath.Join(dir, name),
			filepath.Join(dir, "poppler", "bin", name),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand, nil
			}
		}
	}
	if dir, err := embeddedPopplerDir(); err == nil {
		return filepath.Join(dir, name), nil
	}
	return "", &ExtractError{"系统中缺少命令 pdftotext，无法读取该文件。" +
		"（Windows 分发包请保留 poppler\\bin\\pdftotext.exe 与 cq.exe 同目录）"}
}

func runPdftotext(args []string) (string, error) {
	exe, err := pdftotextPath()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return "", &ExtractError{fmt.Sprintf("读取 PDF 超时（文件过大或已损坏）：%s", args[len(args)-1])}
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			code := -1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			}
			msg = fmt.Sprintf("pdftotext 返回码 %d", code)
		}
		return "", &ExtractError{"PDF 读取失败：" + msg}
	}
	// 对应 Python text=True, errors="replace"：非法字节替换为 U+FFFD
	return strings.ToValidUTF8(string(out), "\uFFFD"), nil
}

func pdfLayoutLines(path string) ([]string, error) {
	raw, err := runPdftotext([]string{"-layout", "-enc", "UTF-8", path, "-"})
	if err != nil {
		return nil, err
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	return strings.Split(raw, "\n"), nil
}

// ---- bbox 坐标 ----

type bboxWord struct {
	page int
	x    float64
	x2   float64
	y    float64
	text string
}

// pdfWords 用 pdftotext -bbox 取每个词的坐标，供出资人表重建。
// XML 解析失败时不重建表格（对应 Python 的 all-or-nothing 行为）。
func pdfWords(path string) ([]bboxWord, error) {
	raw, err := runPdftotext([]string{"-bbox", "-enc", "UTF-8", path, "-"})
	if err != nil {
		return nil, err
	}
	dec := newXMLDecoder(strings.NewReader(raw))
	var words []bboxWord
	page := 0
	inWord := false
	var cur bboxWord
	var textBuf strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return words, nil
		}
		if err != nil {
			return nil, nil // 解析失败 → 拿不到坐标就不重建表格
		}
		switch t := tok.(type) {
		case xmlStartElement:
			switch t.Name.Local {
			case "page":
				page++
			case "word":
				inWord = true
				textBuf.Reset()
				cur = bboxWord{page: page}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "xMin":
						cur.x, _ = strconv.ParseFloat(a.Value, 64)
					case "xMax":
						cur.x2, _ = strconv.ParseFloat(a.Value, 64)
					case "yMin":
						cur.y, _ = strconv.ParseFloat(a.Value, 64)
					}
				}
			}
		case xmlCharData:
			if inWord {
				textBuf.Write(t)
			}
		case xmlEndElement:
			if t.Name.Local == "word" && inWord {
				inWord = false
				txt := strings.TrimSpace(textBuf.String())
				if txt != "" {
					cur.text = txt
					words = append(words, cur)
				}
			}
		}
	}
}

// ---- 段落合并 ----

// mergePDFParagraphs 把版面行合并回段落：缩进行/章节标题开新段，其余行接着上一段。
func mergePDFParagraphs(lines []string) []string {
	var paras []string
	buf := ""
	for _, line := range lines {
		s := strings.TrimRightFunc(line, unicode.IsSpace)
		if strings.TrimSpace(s) == "" {
			continue
		}
		if rePageNoLine.MatchString(s) {
			continue
		}
		body := strings.TrimSpace(s)
		indented := strings.HasPrefix(s, "  ") || strings.HasPrefix(s, "\t")
		startsPara := indented || reSectionHead.MatchString(s)
		switch {
		case buf == "":
			buf = body
		case startsPara:
			paras = append(paras, buf)
			buf = body
		default:
			buf += body
		}
	}
	if buf != "" {
		paras = append(paras, buf)
	}
	var out []string
	for _, p := range paras {
		if strings.TrimSpace(p) != "" {
			out = append(out, normalizeCN(p))
		}
	}
	return out
}

// ---- 视觉行与表格重建 ----

type pdfRow struct {
	page  int
	y     float64
	words []bboxWord
	text  string
}

// groupRows 按页面 + y 坐标把词聚成视觉行（容差 8.0，锚点取行首词的 y）。
func groupRows(words []bboxWord) []pdfRow {
	ws := make([]bboxWord, len(words))
	copy(ws, words)
	sort.SliceStable(ws, func(i, j int) bool {
		a, b := ws[i], ws[j]
		if a.page != b.page {
			return a.page < b.page
		}
		if a.y != b.y {
			return a.y < b.y
		}
		return a.x < b.x
	})
	rows := make([]pdfRow, 0, len(ws)/4+1)
	for _, w := range ws {
		if n := len(rows); n > 0 && rows[n-1].page == w.page && math.Abs(w.y-rows[n-1].y) <= 8.0 {
			rows[n-1].words = append(rows[n-1].words, w)
		} else {
			rows = append(rows, pdfRow{page: w.page, y: w.y, words: []bboxWord{w}})
		}
	}
	for i := range rows {
		r := &rows[i]
		sort.SliceStable(r.words, func(a, b int) bool { return r.words[a].x < r.words[b].x })
		var sb strings.Builder
		for _, w := range r.words {
			sb.WriteString(w.text)
		}
		r.text = sb.String()
	}
	return rows
}

// headerAnchors 定位表头行并返回 7 列的起始 x 坐标；返回 nil 表示未定位到。
func headerAnchors(rows []pdfRow) ([]float64, int) {
	headIdx := -1
	for i, r := range rows {
		hasXH, hasCZR := false, false
		for _, w := range r.words {
			if w.text == "序号" {
				hasXH = true
			}
			if w.text == "出资人名称" || strings.Contains(w.text, "出资人") {
				hasCZR = true
			}
		}
		if hasXH && hasCZR {
			headIdx = i
			break
		}
	}
	if headIdx < 0 {
		return nil, -1
	}
	// 表头常分两三行（列名换行），把表头附近的词都算进来
	lo := headIdx - 1
	if lo < 0 {
		lo = 0
	}
	hi := headIdx + 4
	if hi > len(rows) {
		hi = len(rows)
	}
	var band []bboxWord
	for i := lo; i < hi; i++ {
		band = append(band, rows[i].words...)
	}
	anchors := make([]float64, len(columnLabels))
	known := make([]bool, len(columnLabels))
	for ci, col := range columnLabels {
		x := 0.0
		found := false
		for _, cand := range col.cands { // 先精确
			for _, w := range band {
				if w.text == cand {
					if !found || w.x < x {
						x = w.x
						found = true
					}
				}
			}
		}
		if !found { // 再前缀
			for _, cand := range col.cands {
				for _, w := range band {
					if strings.HasPrefix(w.text, cand) {
						if !found || w.x < x {
							x = w.x
							found = true
						}
					}
				}
			}
		}
		if found {
			anchors[ci] = x
			known[ci] = true
		}
	}
	var knownIdx []int
	for i, ok := range known {
		if ok {
			knownIdx = append(knownIdx, i)
		}
	}
	if len(knownIdx) < 4 {
		return nil, -1
	}
	// 缺失列用相邻已知列线性插值
	for i := range anchors {
		if known[i] {
			continue
		}
		li, ri := -1, -1
		for _, k := range knownIdx {
			if k < i {
				li = k
			}
		}
		for _, k := range knownIdx {
			if k > i {
				ri = k
				break
			}
		}
		switch {
		case li >= 0 && ri >= 0:
			x0, x1 := anchors[li], anchors[ri]
			anchors[i] = x0 + (x1-x0)*float64(i-li)/float64(ri-li)
		case li >= 0:
			anchors[i] = anchors[li] + 40.0
		default:
			anchors[i] = anchors[knownIdx[0]] - 40.0
		}
	}
	return anchors, headIdx
}

// rowCells 把一个视觉行按列坐标切成 7 列，并摘出混入其他列的信用代码。
func rowCells(r pdfRow, anchors []float64) []string {
	cells := make([]string, len(anchors))
	for _, w := range r.words {
		best := 0
		bestDist := math.Abs(anchors[0] - w.x)
		for i := 1; i < len(anchors); i++ {
			if d := math.Abs(anchors[i] - w.x); d < bestDist {
				best, bestDist = i, d
			}
		}
		cells[best] += w.text
	}
	for i := range cells {
		if i == 2 || cells[i] == "" {
			continue
		}
		loc := reUSCCInText.FindStringIndex(cells[i])
		if loc == nil {
			continue
		}
		token := cells[i][loc[0]:loc[1]]
		left, right := cells[i][:loc[0]], cells[i][loc[1]:]
		if cells[2] == "" {
			cells[2] = token
		}
		cells[i] = left + right
	}
	// 信用代码列里可能粘着名称末字（"逻9142…"）
	if cell2 := cells[2]; cell2 != "" && !reUSCCToken.MatchString(cell2) {
		if loc := reUSCCInText.FindStringIndex(cell2); loc != nil {
			cells[1] += cell2[:loc[0]]
			cells[2] = cell2[loc[0]:loc[1]]
		}
	}
	return cells
}

type pdfRecord struct {
	cells []string
	end   bool
}

// pdfTables 从坐标还原出资人表：表头 → 数据行（含换行的公司名）→ 合计行。
func pdfTables(words []bboxWord) ([][][]string, []string) {
	var warnings []string
	rows := groupRows(words)
	anchors, headIdx := headerAnchors(rows)
	if anchors == nil {
		for _, r := range rows {
			if strings.Contains(r.text, "出资人") {
				warnings = append(warnings, "PDF 中疑似有出资人表，但未能定位表头，表格未还原。")
				break
			}
		}
		return nil, warnings
	}
	var records []pdfRecord
	var record []string
	closeRecord := func() {
		if record != nil {
			records = append(records, pdfRecord{cells: record})
			record = nil
		}
	}
	closed := false
	for _, row := range rows[headIdx+1:] {
		text := row.text
		if strings.TrimSpace(text) == "" || rePageNoStrip.MatchString(stripAllSpace(text)) {
			continue
		}
		if reSectionHead.MatchString(text) || reParenCnHead.MatchString(text) {
			closeRecord()
			if len(records) > 0 && !records[len(records)-1].end {
				records = append(records, pdfRecord{end: true})
			}
			closed = true
			continue
		}
		if closed {
			continue
		}
		cells := rowCells(row, anchors)
		hasUSCC := false
		for _, c := range cells {
			if reUSCCToken.MatchString(c) {
				hasUSCC = true
				break
			}
		}
		isTotal := false
		for _, c := range cells {
			if strings.Contains(c, "合计") {
				isTotal = true
				break
			}
		}
		if hasUSCC {
			closeRecord()
			record = cells
			continue
		}
		if isTotal {
			closeRecord()
			records = append(records, pdfRecord{cells: []string{"合计", "", "", "", cells[4], cells[5], cells[6]}})
			records = append(records, pdfRecord{end: true})
			closed = true
			continue
		}
		if record != nil {
			for i, c := range cells {
				if c != "" {
					record[i] += c
				}
			}
		}
	}
	closeRecord()
	if len(records) > 0 && !records[len(records)-1].end {
		records = append(records, pdfRecord{end: true})
	}
	var tables [][][]string
	var cur [][]string
	for _, rc := range records {
		if rc.end {
			if len(cur) > 0 {
				tables = append(tables, append([][]string{tableHeader}, cur...))
				cur = nil
			}
			continue
		}
		cur = append(cur, rc.cells)
	}
	if len(cur) > 0 {
		tables = append(tables, append([][]string{tableHeader}, cur...))
	}
	return tables, warnings
}

// ---- 入口 ----

func extractPDF(path string) (*Extracted, error) {
	lines, err := pdfLayoutLines(path)
	if err != nil {
		return nil, err
	}
	var compact strings.Builder
	for _, ln := range lines {
		compact.WriteString(stripAllSpace(ln))
	}
	if len([]rune(compact.String())) < minTextChars {
		return nil, &ExtractError{"该PDF无文字层（扫描件），请提供带文字层的PDF或原始docx"}
	}
	paragraphs := mergePDFParagraphs(lines)
	words, err := pdfWords(path)
	if err != nil {
		return nil, err
	}
	var tables [][][]string
	var warnings []string
	if len(words) > 0 {
		tables, warnings = pdfTables(words)
	} else {
		warnings = []string{"未能读取 PDF 文字坐标，出资人表未还原。"}
	}
	blocks := make([]Block, 0, len(paragraphs))
	for _, p := range paragraphs {
		blocks = append(blocks, Block{Kind: "p", Text: p})
	}
	return &Extracted{
		Path:       path,
		Kind:       "pdf",
		Paragraphs: paragraphs,
		Tables:     tables,
		Blocks:     blocks,
		Warnings:   warnings,
	}, nil
}
