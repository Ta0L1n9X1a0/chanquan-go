// 生成入口：文件名、承诺书整页自适应（soffice 实测页数逐档收紧）、落盘。
// 对应 转换.py 的 out_filename / safe_filename / _fit_promise / generate。
package render

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

var filenameBad = regexp.MustCompile(`[\\/:*?"<>|\x0b\x0c]`)

// SafeFilename 标题 → 安全文件名：去换行/控制符/非法字符、压空格、超长截断。
func SafeFilename(title string) string {
	t := regexp.MustCompile(`[\r\n\t]+`).ReplaceAllString(title, "")
	t = filenameBad.ReplaceAllString(t, "")
	t = regexp.MustCompile(` {2,}`).ReplaceAllString(t, " ")
	t = strings.Trim(t, " .")
	if runeLen(t) > 120 {
		t = cutTail(t, runeLen(t)-117) + "…"
	}
	const limit = 200 - len(".docx") // 按字节兜底（ext4/Windows 上限 255 字节）
	for len(t) > limit && t != "" {
		t = cutTail(t, 1)
	}
	t = strings.Trim(t, " .")
	if t == "" {
		t = "集团请示"
	}
	return t + ".docx"
}

func cutTail(s string, n int) string {
	r := []rune(s)
	if n >= len(r) {
		return ""
	}
	return string(r[:len(r)-n])
}

// OutFilename 集团请示文件名（一企一户不写户数，多户保留 N户子公司）。
func OutFilename(group, kind string, companies []parse.Company) string {
	n := len(companies)
	var title string
	if n == 1 {
		title = fmt.Sprintf("%s关于办理所属%s%s的请示", group, companies[0].Name, parse.TypePhrase[kind])
	} else {
		var who string
		if n == 2 {
			who = companies[0].Name + "、" + companies[1].Name
		} else {
			who = fmt.Sprintf("%s、%s等", companies[0].Name, companies[1].Name)
		}
		title = fmt.Sprintf("%s关于办理所属%s%d户子公司%s的请示", group, who, n, parse.TypePhrase[kind])
	}
	return SafeFilename(title)
}

// pageNoJunkLine 与参照实现 _promise_page_count 的正则逐字一致
// （原实现即为 "s*—s*d+s*—s*"，缺反斜杠——移植保持原貌以保证分页判定一致）。
var pageNoJunkLine = regexp.MustCompile(`^s*—s*d+s*—s*$`)

// sofficePath 解析 LibreOffice soffice：PATH → Windows 常见安装位置。
func sofficePath() (string, bool) {
	if p, err := exec.LookPath("soffice"); err == nil {
		return p, true
	}
	name := "soffice"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exeDir, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exeDir), name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, true
		}
	}
	if runtime.GOOS == "windows" {
		for _, cand := range []string{
			`C:\Program Files\LibreOffice\program\soffice.exe`,
			`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand, true
			}
		}
	}
	return "", false
}

// promisePageCount 转 PDF 实测：承诺书从"附件"那页起共占几页。无法判定返回 -1。
func promisePageCount(docxPath string) int {
	soffice, ok := sofficePath()
	if !ok {
		return -1
	}
	workdir, err := os.MkdirTemp("", "cq_fit_")
	if err != nil {
		return -1
	}
	defer os.RemoveAll(workdir)
	pdf := filepath.Join(workdir, filepath.Base(docxPath))
	pdf = pdf[:len(pdf)-len(".docx")] + ".pdf"
	cmd := exec.Command(soffice, "--headless", "--convert-to", "pdf", "--outdir", workdir, docxPath)
	if err := cmd.Run(); err != nil {
		return -1
	}
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		return -1
	}
	out, err := exec.Command(pdftotext, "-layout", pdf, "-").Output()
	if err != nil {
		return -1
	}
	pages := strings.Split(string(out), "\f")
	start := -1
	for i, page := range pages {
		if strings.Contains(page, "并郑重承诺") {
			start = i
			break
		}
	}
	if start < 0 {
		return -1
	}
	count := 0
	for _, page := range pages[start:] {
		hasLine := false
		for _, l := range strings.Split(page, "\n") {
			if strings.TrimSpace(l) != "" && !pageNoJunkLine.MatchString(l) {
				hasLine = true
				break
			}
		}
		if hasLine {
			count++
		}
	}
	return count
}

// Generate 渲染 + 逐档收紧承诺书行距 + 落盘；行距告警写回 req.Warnings。
// 集团→国资委跳（材料清单列明、无妥否句）。
func Generate(req *parse.Request, outDir, group, target, contact, dateCN string) (string, error) {
	return generateWith(req, outDir, dateCN,
		func(pt float64) *docxBuilder {
			return Render(req, group, target, dateCN, contact, pt)
		},
		OutFilename(group, req.Kind, req.Companies))
}

// GenerateSub 二级→集团跳（《二级单位请示模版规格》确认稿）。
func GenerateSub(req *parse.Request, outDir, sender, recipient, contact, dateCN string) (string, error) {
	// 起草模式下发文单位即企业本身（发文方=所属企业），文件名去掉
	// "A关于办理所属A"的重复拼接；转换模式（上级发文）仍保留"所属"
	return generateWith(req, outDir, dateCN,
		func(pt float64) *docxBuilder {
			return RenderSubRequest(req, sender, recipient, dateCN, contact, pt)
		},
		subOutFilename(sender, req.Kind, req.Companies))
}

// subOutFilename 二级跳文件名：发文方与所属企业同名（起草单户）时
// 输出"X关于办理X占有产权登记的请示"，否则沿用标准格式。
func subOutFilename(sender, kind string, companies []parse.Company) string {
	if len(companies) == 1 && companies[0].Name == sender {
		return SafeFilename(fmt.Sprintf("%s关于办理%s%s的请示",
			sender, sender, parse.TypePhrase[kind]))
	}
	return OutFilename(sender, kind, companies)
}

// generateWith 共用入口：文件名 → 逐档收紧承诺书行距（soffice 实测）→ 落盘。
func generateWith(req *parse.Request, outDir, dateCN string,
	build func(pt float64) *docxBuilder, filename string) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	outPath := filepath.Join(outDir, filename)
	last := promiseSpacings[0]
	for _, pt := range promiseSpacings {
		doc := build(pt)
		data, err := doc.buildZip()
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return "", err
		}
		last = pt
		pages := promisePageCount(outPath)
		if pages < 0 { // 没有 soffice 等校验手段：按估算值直接用
			return outPath, nil
		}
		if pages <= len(req.Companies) { // 每户一页，全部放得下
			return outPath, nil
		}
	}
	req.Warnings = append(req.Warnings, fmt.Sprintf(
		"承诺书在 %.0f 磅行距下仍无法整页放下，已按最小行距输出，请人工核对（未截断任何文字）。", last))
	return outPath, nil
}
