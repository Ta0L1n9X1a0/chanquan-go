// 最小 OOXML 构建器：直接拼装 document.xml/styles.xml/footer1.xml 并打包 zip。
// XML 形态逐项对照金样 docx（python-docx 产物）实测定值。
package render

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
)

// paraOpts 是 add_para 的选项（默认值即参照实现的默认：仿宋三号两端对齐、
// 首行缩进 2 字符、固定行距 29 磅）。
type paraOpts struct {
	font            string
	size            float64
	align           string // "both" | "center" | "right"；空串取默认 both
	indentChars     float64
	rightChars      float64
	leftChars       float64
	firstLinePt     float64 // 固定磅值首行缩进（写 firstLineChars=0，对照金样）
	linePt          float64
	bold            bool
	keepNext        bool
	pageBreakBefore bool
	spaceBefore     float64 // 磅
}

func defaultOpts() paraOpts {
	return paraOpts{font: FontBody, size: SizeBody, align: "both",
		indentChars: 2, linePt: LineBody}
}

type docxBuilder struct {
	body strings.Builder
}

func newDocx() *docxBuilder {
	b := &docxBuilder{}
	// 页脚引用写在 sectPr 里，document.xml 组装时追加
	return b
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
	return r.Replace(s)
}

// para 对应 add_para：单段单 run（表格多行单元格另行处理）。
// size/linePt 未显式给值时兜底为正文三号/29 磅——绝不允许写出 sz=0/line=0
// （0 磅字体在固定行距里会被 Word 渲染成不可见的小点）。
func (b *docxBuilder) para(text string, o paraOpts) {
	if o.size <= 0 {
		o.size = SizeBody
	}
	if o.linePt <= 0 {
		o.linePt = LineBody
	}
	if o.font == "" {
		o.font = FontBody
	}
	var p strings.Builder
	p.WriteString("<w:p><w:pPr>")
	if o.keepNext {
		p.WriteString("<w:keepNext/>")
	}
	if o.pageBreakBefore {
		p.WriteString("<w:pageBreakBefore/>")
	}
	p.WriteString(fmt.Sprintf(
		`<w:spacing w:line="%d" w:lineRule="exact" w:before="%d" w:after="0"/>`,
		ptTwips(o.linePt), ptTwips(o.spaceBefore)))
	// 缩进：参照实现 indent_chars>0 时写 firstLine+firstLineChars；
	// firstLinePt>0 写固定磅值首行缩进（firstLineChars=0）；有左右缩进时写 left/right
	ind := ""
	if o.firstLinePt > 0 {
		ind += fmt.Sprintf(` w:firstLine="%d" w:firstLineChars="0"`, ptTwips(o.firstLinePt))
	}
	if o.indentChars > 0 {
		ind += fmt.Sprintf(` w:firstLine="%d" w:firstLineChars="%d"`,
			ptTwips(o.size*o.indentChars), int(o.indentChars*100))
	}
	if o.leftChars > 0 {
		ind += fmt.Sprintf(` w:left="%d"`, ptTwips(o.size*o.leftChars))
	}
	if o.rightChars > 0 {
		ind += fmt.Sprintf(` w:right="%d"`, ptTwips(o.size*o.rightChars))
	}
	if ind != "" {
		p.WriteString("<w:ind" + ind + "/>")
	}
	align := o.align
	if align == "" {
		align = "both"
	}
	p.WriteString(`<w:jc w:val="` + align + `"/>`)
	p.WriteString("</w:pPr>")
	p.WriteString(`<w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:cs="Times New Roman" w:eastAsia="` +
		o.font + `"/>`)
	if o.bold {
		p.WriteString("<w:b/>")
	} else {
		p.WriteString(`<w:b w:val="0"/>`)
	}
	p.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/>`, int(o.size*2)))
	p.WriteString("</w:rPr>")
	p.WriteString(fmt.Sprintf(`<w:t xml:space="preserve">%s</w:t>`, xmlEscape(text)))
	p.WriteString("</w:r></w:p>")
	b.body.WriteString(p.String())
}

func (b *docxBuilder) blank(size, linePt float64) {
	b.para("", paraOpts{font: FontBody, size: size, indentChars: 0, linePt: linePt})
}

// cellPara 表格单元格段落：居中、单倍行距、多行用 <w:br/>（表头显式断行）。
func cellPara(lines []string, font string, bold bool) string {
	var p strings.Builder
	p.WriteString("<w:p><w:pPr>")
	p.WriteString(`<w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/>`)
	p.WriteString(`<w:ind w:firstLine="0"/>`)
	p.WriteString(`<w:jc w:val="center"/></w:pPr>`)
	for i, line := range lines {
		if i > 0 {
			p.WriteString("<w:r><w:br/></w:r>")
		}
		p.WriteString(`<w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:cs="Times New Roman" w:eastAsia="` +
			font + `"/>`)
		if bold {
			p.WriteString("<w:b/>")
		} else {
			p.WriteString(`<w:b w:val="0"/>`)
		}
		p.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/>`, int(SizeTable*2)))
		p.WriteString("</w:rPr>")
		p.WriteString(fmt.Sprintf(`<w:t xml:space="preserve">%s</w:t>`, xmlEscape(line)))
		p.WriteString("</w:r>")
	}
	p.WriteString("</w:p>")
	return p.String()
}

func tc(width int, span int, content string) string {
	var c strings.Builder
	c.WriteString("<w:tc><w:tcPr>")
	c.WriteString(fmt.Sprintf(`<w:tcW w:type="dxa" w:w="%d"/>`, width))
	if span > 1 {
		c.WriteString(fmt.Sprintf(`<w:gridSpan w:val="%d"/>`, span))
	}
	c.WriteString(`<w:vAlign w:val="center"/>`)
	c.WriteString("</w:tcPr>")
	c.WriteString(content)
	c.WriteString("</w:tc>")
	return c.String()
}

// investorTable 对应 add_investor_table：表头重复、行不跨页、合计行横向合并。
func (b *docxBuilder) investorTable(rows [][]string) {
	var data [][]string
	for _, r := range rows {
		if len(r) > 0 {
			data = append(data, r)
		}
	}
	var t strings.Builder
	t.WriteString("<w:tbl><w:tblPr>")
	t.WriteString(`<w:tblStyle w:val="TableGrid"/><w:tblW w:type="auto" w:w="0"/><w:jc w:val="center"/><w:tblLayout w:type="fixed"/>`)
	t.WriteString(`<w:tblCellMar><w:left w:w="60" w:type="dxa"/><w:right w:w="60" w:type="dxa"/></w:tblCellMar>`)
	t.WriteString("</w:tblPr><w:tblGrid>")
	for _, w := range tableWidths {
		t.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, w))
	}
	t.WriteString("</w:tblGrid>")

	// 表头行
	t.WriteString("<w:tr><w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>")
	for i, text := range tableHeader {
		lines := strings.Split(text, "\n")
		t.WriteString(tc(tableWidths[i], 1, cellPara(lines, FontTable, false)))
	}
	t.WriteString("</w:tr>")

	seq := 0
	for _, raw := range data {
		cells := make([]string, 7)
		copy(cells, raw)
		joined := strings.Join(cells[:4], "")
		isTotal := strings.Contains(joined, "合计")
		if !isTotal {
			seq++
			if strings.TrimSpace(cells[0]) == "" {
				cells[0] = fmt.Sprintf("%d", seq)
			}
		}
		t.WriteString("<w:tr><w:trPr><w:cantSplit/></w:trPr>")
		if strings.Contains(cells[0], "合计") || isTotal {
			t.WriteString(tc(totalCellWidth, 4, cellPara([]string{"合计"}, FontTable, false)))
			for i := 4; i < 7; i++ {
				t.WriteString(tc(tableWidths[i], 1, cellPara([]string{numCell(cells[i])}, FontTable, false)))
			}
		} else {
			for i := 0; i < 7; i++ {
				text := cells[i]
				if i >= 4 {
					text = numCell(text)
				}
				t.WriteString(tc(tableWidths[i], 1, cellPara([]string{text}, FontTable, false)))
			}
		}
		t.WriteString("</w:tr>")
	}
	t.WriteString("</w:tbl>")
	b.body.WriteString(t.String())
	b.blank(SizeBody, LineBody)
}

// numCell 对应 _num：股权比例不带 % 号；金额去掉多余空格。
func numCell(text string) string {
	t := strings.TrimSpace(text)
	var b strings.Builder
	for _, r := range t {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\u3000' && r != '\u00a0' {
			b.WriteRune(r)
		}
	}
	t = b.String()
	if strings.HasSuffix(t, "%") {
		t = t[:len(t)-1]
	}
	if strings.HasSuffix(t, "%%") {
		t = t[:len(t)-2]
	}
	return t
}

// ---- 打包 ----

const docNamespace = `xmlns:wpc="http://schemas.microsoft.com/office/word/2010/wordprocessingCanvas" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:wp14="http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:w10="urn:schemas-microsoft-com:office:word" xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" xmlns:w15="http://schemas.microsoft.com/office/word/2012/wordml" xmlns:wpg="http://schemas.microsoft.com/office/word/2010/wordprocessingGroup" xmlns:wpi="http://schemas.microsoft.com/office/word/2010/wordprocessingInk" xmlns:wne="http://schemas.microsoft.com/office/word/2006/wordml" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape" mc:Ignorable="w14 w15 wp14"`

func (b *docxBuilder) documentXML() string {
	var s strings.Builder
	s.WriteString(`<?xml version='1.0' encoding='UTF-8' standalone='yes'?>`)
	s.WriteString("<w:document " + docNamespace + "><w:body>")
	s.WriteString(b.body.String())
	s.WriteString(`<w:sectPr><w:footerReference w:type="default" r:id="rId2"/>`)
	s.WriteString(fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d"/>`, cmTwips(pageWCm), cmTwips(pageHCm)))
	s.WriteString(fmt.Sprintf(`<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="720" w:footer="%d" w:gutter="0"/>`,
		cmTwips(marginT), cmTwips(marginR), cmTwips(marginB), cmTwips(marginL), footerMC))
	s.WriteString(`<w:cols w:space="720"/><w:docGrid w:linePitch="360"/></w:sectPr>`)
	s.WriteString("</w:body></w:document>")
	return s.String()
}

func footerXML() string {
	rpr := fmt.Sprintf(`<w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="%s"/><w:sz w:val="%d"/></w:rPr>`,
		FontTable, int(SizeFooter*2))
	return `<?xml version='1.0' encoding='UTF-8' standalone='yes'?>` +
		"<w:ftr " + docNamespace + "><w:p><w:pPr><w:ind w:firstLine=\"0\"/><w:jc w:val=\"center\"/></w:pPr>" +
		`<w:r>` + rpr + `<w:t xml:space="preserve">— </w:t></w:r>` +
		`<w:fldSimple w:instr=" PAGE "><w:r>` + rpr + `<w:t>1</w:t></w:r></w:fldSimple>` +
		`<w:r>` + rpr + `<w:t xml:space="preserve"> —</w:t></w:r>` +
		"</w:p></w:ftr>"
}

const stylesXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes'?>` +
	`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/>` +
	`<w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="仿宋_GB2312"/><w:sz w:val="32"/></w:rPr></w:style>` +
	`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/>` +
	`<w:tblPr><w:tblBorders><w:top w:val="single" w:sz="4" w:space="0" w:color="auto"/>` +
	`<w:left w:val="single" w:sz="4" w:space="0" w:color="auto"/><w:bottom w:val="single" w:sz="4" w:space="0" w:color="auto"/>` +
	`<w:right w:val="single" w:sz="4" w:space="0" w:color="auto"/><w:insideH w:val="single" w:sz="4" w:space="0" w:color="auto"/>` +
	`<w:insideV w:val="single" w:sz="4" w:space="0" w:color="auto"/></w:tblBorders></w:tblPr></w:style></w:styles>`

func (b *docxBuilder) buildZip() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data string
	}{
		{"[Content_Types].xml", contentTypesXML()},
		{"_rels/.rels", rootRelsXML()},
		{"word/document.xml", b.documentXML()},
		{"word/_rels/document.xml.rels", docRelsXML()},
		{"word/styles.xml", stylesXML},
		{"word/footer1.xml", footerXML()},
		{"docProps/core.xml", coreXML()},
		{"docProps/app.xml", appXML()},
	}
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.data)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildZip 导出打包入口，供测试与后续阶段（界面/CLI）复用。
func (b *docxBuilder) BuildZip() ([]byte, error) { return b.buildZip() }

func contentTypesXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>` +
		`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
		`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
		`</Types>`
}

func rootRelsXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
		`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
		`</Relationships>`
}

func docRelsXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>` +
		`</Relationships>`
}

func coreXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:creator></dc:creator><cp:lastModifiedBy></cp:lastModifiedBy></cp:coreProperties>`
}

func appXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">` +
		`<Application>cq</Application></Properties>`
}
