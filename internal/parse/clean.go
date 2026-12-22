// 文本清洗：重复字去重、被截断企业名补全、公司名清洗与合法性判断。
// 对应 解析.py 的 dedupe_tokens / complete_name_fragments / clean_company_name 等。
package parse

import (
	"sort"
	"strconv"
	"strings"
)

func runeLen(s string) int { return len([]rune(s)) }

// isCJKStrict 只认 4E00–9FFF（DUP_TOKEN 字符类范围，与提取层的判定不同）。
func isCJKStrict(r rune) bool { return r >= 0x4E00 && r <= 0x9FFF }

// DedupeTokens 去掉紧邻重复的词（"继续继续" → "继续"）。
// 参照实现用正则反向引用 ([\u4e00-\u9fff]{2,4})\1，RE2 不支持，此处手写等价：
// 左最优先、组内贪婪（先试 4 字再试 3/2 字），替换后从匹配结束处继续扫描，
// 外层循环至不动点——与 re.sub 循环语义一致。
func DedupeTokens(s string) string {
	if s == "" {
		return s
	}
	prev := ""
	text := s
	for prev != text {
		prev = text
		text = dedupeOnce(text)
	}
	return text
}

func dedupeOnce(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(runes) {
		matched := false
		for L := 4; L >= 2; L-- {
			if i+2*L <= len(runes) &&
				allCJKStrict(runes[i:i+L]) &&
				sameRunes(runes[i:i+L], runes[i+L:i+2*L]) {
				b.WriteString(string(runes[i : i+L]))
				i += 2 * L
				matched = true
				break
			}
		}
		if !matched {
			b.WriteRune(runes[i])
			i++
		}
	}
	return b.String()
}

func allCJKStrict(rs []rune) bool {
	for _, r := range rs {
		if !isCJKStrict(r) {
			return false
		}
	}
	return true
}

func sameRunes(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// indexRuneFrom 在 rs[from:] 里找 sub（字符索引），返回绝对下标或 -1。
func indexRuneFrom(rs []rune, sub []rune, from int) int {
	if len(sub) == 0 {
		return from
	}
	for i := from; i+len(sub) <= len(rs); i++ {
		if sameRunes(rs[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// CompleteNameFragments 把原件里被截断的企业名补全
// （"示例商贸新应收账款" → "示例商贸新零售有限公司应收账款"）。
// 只处理"公司名片段 + 业务名词"这种组合，且片段左侧不属于同一名称的一部分。
func CompleteNameFragments(text, name string) (string, bool) {
	if text == "" || name == "" || runeLen(name) < 5 {
		return text, false
	}
	nr := []rune(name)
	fragSet := map[string]bool{}
	for i := 0; i < len(nr); i++ {
		for j := i + 3; j < len(nr); j++ {
			frag := string(nr[i:j])
			if genericFrags[frag] {
				continue
			}
			fragSet[frag] = true
		}
	}
	var frags []string
	for f := range fragSet {
		frags = append(frags, f)
	}
	// 参照实现按长度降序；同长碎片处理顺序不影响结果（替换互不重叠），
	// 这里以字典序定序保证确定性。
	sort.Slice(frags, func(a, b int) bool {
		if runeLen(frags[a]) != runeLen(frags[b]) {
			return runeLen(frags[a]) > runeLen(frags[b])
		}
		return frags[a] < frags[b]
	})

	changed := false
	tr := []rune(text)
	for _, frag := range frags {
		for _, noun := range businessNouns {
			key := frag + noun
			kr := []rune(key)
			if indexRuneFrom(tr, kr, 0) < 0 {
				continue
			}
			var out []rune
			idx := 0
			for {
				pos := indexRuneFrom(tr, kr, idx)
				if pos < 0 {
					out = append(out, tr[idx:]...)
					break
				}
				leftStart := pos - 8
				if leftStart < 0 {
					leftStart = 0
				}
				left := tr[leftStart:pos]
				inside := false
				for k := len(left); k >= 1; k-- {
					if strings.Contains(name, string(left[len(left)-k:])+frag) {
						inside = true // 左侧已属同一名称，跳过
						break
					}
				}
				out = append(out, tr[idx:pos]...)
				if inside {
					out = append(out, kr...)
				} else {
					out = append(out, []rune(name+noun)...)
					changed = true
				}
				idx = pos + len(kr)
			}
			tr = out
		}
	}
	return string(tr), changed
}

// NormalizeCategory 「国有控股」→「国有控股企业」：模版固定写法带"企业"。
func NormalizeCategory(value string) string {
	v := strings.TrimSpace(value)
	if v != "" && reCatTail.MatchString(v) {
		v += "企业"
	}
	return v
}

// NormalizeIndustries 行业名内部连接号统一成一字线。
func NormalizeIndustries(value string) string {
	return reDashIndustry.ReplaceAllString(strings.TrimSpace(value), "—")
}

// CleanCompanyName 剥掉名称前后的量词/结构词："所属X公司子企业" → "X公司"。
func CleanCompanyName(raw string) string {
	t := strings.TrimSpace(raw)
	t = strings.Trim(t, "　 ")
	t = strings.Trim(t, "（()）")
	t = reParenPrefix.ReplaceAllString(t, "")
	changed := true
	for changed && t != "" {
		changed = false
		for _, w := range nameLeadWords {
			if strings.HasPrefix(t, w) && runeLen(t) > runeLen(w)+3 {
				t = cutFrom(t, runeLen(w))
				changed = true
			}
		}
		if strings.HasPrefix(t, "公司") && runeLen(t) > 8 && IsCompanyName(cutFrom(t, 2)) {
			t = cutFrom(t, 2)
			changed = true
		}
		for _, pat := range nameTailPatterns {
			newT := pat.ReplaceAllString(t, "")
			if newT != t && runeLen(newT) >= 4 {
				t = newT
				changed = true
			}
		}
		for _, dup := range []string{"公司", "企业", "集团"} {
			if strings.HasSuffix(t, dup+dup) {
				t = cutTail(t, runeLen(dup))
				changed = true
			}
		}
	}
	return strings.Trim(t, "　 ，。")
}

func cutFrom(s string, n int) string {
	r := []rune(s)
	if n >= len(r) {
		return ""
	}
	return string(r[n:])
}

func cutTail(s string, n int) string {
	r := []rune(s)
	if n >= len(r) {
		return ""
	}
	return string(r[:len(r)-n])
}

// IsCompanyName 名称合法性：4—50 字、无顿号等标点、非量词结尾、组织后缀结尾。
func IsCompanyName(text string) bool {
	t := strings.TrimSpace(text)
	t = strings.Trim(t, "（）()　 ")
	n := runeLen(t)
	if n < 4 || n > 50 {
		return false
	}
	if reNamePunct.MatchString(t) {
		return false
	}
	if strings.HasSuffix(t, "子企业") || strings.HasSuffix(t, "子公司") ||
		strings.HasSuffix(t, "等") || strings.HasSuffix(t, "的") {
		return false
	}
	for _, s := range nameTails {
		if strings.HasSuffix(t, s) {
			return true
		}
	}
	return false
}

// SplitNames 按顿号/及所属切分并逐个清洗；清洗后不合法就丢弃。
func SplitNames(text string) []string {
	text = reCountHomes.ReplaceAllString(text, "")
	parts := reNameSplit.Split(text, -1)
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			continue
		}
		name := CleanCompanyName(p)
		if IsCompanyName(name) {
			out = append(out, name)
		}
	}
	return out
}

// dateKey 提取句内日期（年月日，缺日为 0），供按时间顺序插句。
func dateKey(text string) *[3]int {
	m := reDateAny.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d := 0
	if m[3] != "" {
		d, _ = strconv.Atoi(m[3])
	}
	return &[3]int{y, mo, d}
}

func dateGreater(a, b *[3]int) bool {
	if a[0] != b[0] {
		return a[0] > b[0]
	}
	if a[1] != b[1] {
		return a[1] > b[1]
	}
	return a[2] > b[2]
}

// InsertNarrationLine 把补充句按时间顺序插进说明段
// （句内日期可比时按日期，否则追加到末尾）。转换层 --add-line 用。
func InsertNarrationLine(narration, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return narration
	}
	if !strings.HasSuffix(extra, "。") {
		extra += "。"
	}
	if narration == "" {
		return extra
	}
	key := dateKey(extra)
	if key == nil {
		return narration + extra
	}
	sentences := reSentence.FindAllString(narration, -1)
	if len(sentences) == 0 {
		sentences = []string{narration}
	}
	for i, sent := range sentences {
		k := dateKey(sent)
		if k != nil && dateGreater(k, key) {
			return strings.Join(sentences[:i], "") + extra + strings.Join(sentences[i:], "")
		}
	}
	return narration + extra
}
