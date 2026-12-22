package extract

import (
	"strings"
	"unicode"
)

// 中文文本规范化（对应 Python 参照实现 normalize_cn）：
// 去多余空白、合并中文字符间空格、半角标点转全角。
// PDF 取出的文字层常带"武汉 新港 示例商贸"这种排版空格以及半角逗号，
// 这里统一处理，避免同一句话在不同来源下形态不一致。
func normalizeCN(text string) string {
	if text == "" {
		return ""
	}
	t := strings.ReplaceAll(text, "\u3000", " ")
	t = strings.ReplaceAll(t, "\u00a0", " ")
	t = collapseSpaceTab(t)
	t = strings.TrimSpace(t)
	t = stripCJKSpaces(t)
	t = halfToFull(t)
	t = strings.TrimSpace(t)
	if containsCJK(t) {
		t = strings.NewReplacer(
			"(", "（", ")", "）",
			"[", "〔", "]", "〕",
		).Replace(t)
	}
	return t
}

func collapseSpaceTab(t string) string {
	var b strings.Builder
	b.Grow(len(t))
	prevSpace := false
	for _, r := range t {
		if r == ' ' || r == '\t' {
			if !prevSpace {
				b.WriteRune(' ')
			}
			prevSpace = true
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return b.String()
}

// cjkPunctSet 是参照实现空格删除规则里与 CJK 同等对待的中文标点。
const cjkPunctSet = "、，。；：（）《》【】"

// stripCJKSpaces 删去紧挨中文/中文标点的空格。
//
// 参照实现按顺序执行两条规则（"空格后是中文→删"与"空格前是中文→删"，
// 另两条数字规则被这两条覆盖）；由于空格串已被折叠为单个空格，
// 各规则的判定只依赖原始邻居，因此可用单趟合并判定等价实现。
func stripCJKSpaces(t string) string {
	runes := []rune(t)
	var b strings.Builder
	b.Grow(len(t))
	for i, r := range runes {
		if r == ' ' {
			var prev, next rune
			if i > 0 {
				prev = runes[i-1]
			}
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if isCJKOrPunct(prev) || isCJKOrPunct(next) {
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

var halfToFullMap = map[rune]rune{
	',': '，', ';': '；', ':': '：', '(': '（', ')': '）',
}

// halfToFull 把中文语境下的半角标点转全角（前或后紧邻中文汉字才转）。
func halfToFull(t string) string {
	runes := []rune(t)
	out := make([]rune, len(runes))
	for i, r := range runes {
		if full, ok := halfToFullMap[r]; ok {
			var prev, next rune
			if i > 0 {
				prev = runes[i-1]
			}
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if isCJK(prev) || isCJK(next) {
				out[i] = full
				continue
			}
		}
		out[i] = r
	}
	return string(out)
}

func isCJK(r rune) bool {
	return (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF)
}

func isCJKOrPunct(r rune) bool {
	return isCJK(r) || strings.ContainsRune(cjkPunctSet, r)
}

func containsCJK(t string) bool {
	for _, r := range t {
		if isCJK(r) {
			return true
		}
	}
	return false
}

// stripAllSpace 去掉所有空白（对应 Python 参照实现的 re.sub(r"\s+", "")，
// 用于表格单元格与字符数统计）。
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

// NormalizeCN 导出规范化入口，供 ocr 等兄弟包复用（同一实现，保持一致）。
func NormalizeCN(text string) string { return normalizeCN(text) }
