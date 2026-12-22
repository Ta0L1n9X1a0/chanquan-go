// 解析主逻辑：标题/主送/落款 → 类型判定 → 企业名称四路兜底 → 章节
// 切分 → 基本情况字段 → 出资人表 → 变动小节 → 说明段 → 材料清单。
// 对应 解析.py 的 parse() 及各子函数，逐条对应。
package parse

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
)

// ---- 标题 / 主送 / 落款 ----

// findTitle 标题：从"关于办理"到最近的"请示"，可跨行（PDF 常被折成两行）。
// 全程字符索引（与 Python 语义一致）。
func findTitle(flat []rune) string {
	start := indexRuneFrom(flat, []rune("关于办理"), 0)
	for start != -1 {
		end := indexRuneFrom(flat, []rune("请示"), start)
		if end != -1 && end-start <= 120 {
			return string(flat[start : end+2])
		}
		next := indexRuneFrom(flat, []rune("关于办理"), start+1)
		if next == -1 {
			break
		}
		start = next
	}
	return ""
}

// findContact 原件落款下的联系人行，原样保留并统一成全角括号。
func findContact(flat string) string {
	m := reContact.FindStringSubmatch(flat)
	if m == nil {
		return ""
	}
	return "（联系人：" + strings.TrimSpace(m[1]) + "；联系电话：" + strings.TrimSpace(m[2]) + "）"
}

func findNoticeNo(flat string) string {
	m := reNoticeNo.FindStringSubmatch(flat)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// findMainTo 主送机关：标题之后、正文之前出现的那一行。
func findMainTo(flat, group, target string) string {
	for _, cand := range []string{target, group} {
		pat := regexp.MustCompile(regexp.QuoteMeta(cand) + `[：:]`)
		if pat.MatchString(flat) {
			return cand
		}
	}
	return ""
}

// findSigner 落款（发文机关）：紧跟着成文日期、且自身像公司名的短段。
func findSigner(paras []string, group string) string {
	for i := 0; i < len(paras)-1; i++ {
		t := strings.TrimSpace(paras[i])
		if !IsCompanyName(t) || runeLen(t) > 30 {
			continue
		}
		for _, q := range paras[i+1 : minInt(i+3, len(paras))] {
			if reDateLine.MatchString(stripSpaces(q)) {
				return t
			}
		}
	}
	return ""
}

func stripSpaces(s string) string {
	b := []rune{}
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\u3000' && r != '\u00a0' {
			b = append(b, r)
		}
	}
	return string(b)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- 企业名称四路兜底 ----

func nameFromTitle(title string) []string {
	if title == "" {
		return []string{}
	}
	tr := []rune(title)
	var tail []rune
	if indexRuneFrom(tr, []rune("关于办理"), 0) >= 0 {
		tail = tr[4:] // len("关于办理") == 4（参照实现原貌：假定标题以"关于办理"开头）
	} else {
		tail = tr
	}
	tailStr := regexp.MustCompile(`^所属`).ReplaceAllString(string(tail), "")
	tail = []rune(tailStr)
	// 截到类型短语之前
	cuts := []int{}
	for _, phrase := range titleCutPhrases {
		pos := indexRuneFrom(tail, []rune(phrase), 0)
		if pos > 0 {
			cuts = append(cuts, pos)
		}
	}
	if len(cuts) > 0 {
		minCut := cuts[0]
		for _, c := range cuts[1:] {
			if c < minCut {
				minCut = c
			}
		}
		tail = tail[:minCut]
	}
	tailStr = regexp.MustCompile(`(?:等)?[0-9一二三四五六七八九十]+户(?:子公司|子企业|企业)?$`).
		ReplaceAllString(string(tail), "")
	tailStr = strings.Trim(tailStr, "等、和及 　")
	return SplitNames(tailStr)
}

func nameFromFirstPara(flat string) []string {
	for _, pat := range firstParaPatterns {
		for _, m := range pat.FindAllStringSubmatch(flat, -1) {
			names := SplitNames(strings.Trim(m[1], "等、和及 "))
			if len(names) > 0 {
				return names
			}
		}
	}
	return []string{}
}

// nameFromSubsection ③"（一）X公司"小节标题；PDF 里有时是没有编号的裸公司名行。
func nameFromSubsection(paras []string) []string {
	inSection := false
	for _, p := range paras {
		t := strings.TrimSpace(p)
		if m := reParenHeadName.FindStringSubmatch(t); m != nil {
			cand := CleanCompanyName(m[1])
			if IsCompanyName(cand) {
				return []string{cand}
			}
		}
		if reSectionHeadShort.MatchString(t) {
			inSection = strings.Contains(t, "企业基本情况") ||
				strings.Contains(t, "出资人情况") || strings.Contains(t, "经济行为")
			continue
		}
		if inSection {
			cand := CleanCompanyName(t)
			if IsCompanyName(cand) {
				return []string{cand}
			}
		}
	}
	return []string{}
}

func nameFromPromise(flat string) []string {
	m := rePromise.FindStringSubmatch(flat)
	if m == nil {
		return []string{}
	}
	names := SplitNames(strings.Trim(m[1], "等、和及 "))
	if len(names) > 0 {
		return names
	}
	return []string{}
}

func extractCompanyNames(paras []string, title string, flat []rune, warnings *[]string) []string {
	flatStr := string(flat)
	routes := []struct {
		label string
		names []string
	}{
		{"标题", nameFromTitle(title)},
		{"首段", nameFromFirstPara(flatStr)},
		{"小节标题", nameFromSubsection(paras)},
		{"承诺书", nameFromPromise(flatStr)},
	}
	for _, r := range routes {
		if len(r.names) > 0 {
			*warnings = append(*warnings, "企业名称取自："+r.label)
			return r.names
		}
	}
	return []string{}
}

// ---- 登记类型 ----

// DetectKind 类型判定：标题关键词 → 正文头部关键词；force 优先。
func DetectKind(title, flat, force string) string {
	if _, ok := TypePhrase[force]; ok {
		return force
	}
	for _, kw := range typeKeywords {
		for _, w := range kw.Words {
			if strings.Contains(title, w) {
				return kw.Kind
			}
		}
	}
	head := strings.Split(flat, "有关情况报告如下")[0]
	hr := []rune(head)
	if len(hr) > 400 {
		hr = hr[:400]
	}
	headStr := string(hr)
	for _, kw := range typeKeywords {
		for _, w := range kw.Words {
			if strings.Contains(headStr, w) {
				return kw.Kind
			}
		}
	}
	return ""
}

// ---- 章节切分 ----

// sectionTexts 返回以第 index 段（章节标题）开头、到下一个一级标题为止的各段。
func sectionTexts(paras []string, index int) []string {
	out := []string{paras[index]}
	for _, p := range paras[index+1:] {
		if reSectionHeadShort.MatchString(strings.TrimSpace(p)) {
			break
		}
		out = append(out, p)
	}
	return out
}

func findSection(paras []string, keyword string) int {
	for i, p := range paras {
		t := strings.TrimSpace(p)
		if m := reSectionHeadFull.FindStringSubmatch(t); m != nil && strings.Contains(m[1], keyword) {
			return i
		}
	}
	return -1
}

// ---- 基本情况字段 ----

func parseBasic(company *Company, section []string, kind string, warnings *[]string) {
	body := strings.Join(section[1:], "")
	body = reParenPrefix.ReplaceAllString(body, "")
	if strings.HasPrefix(body, company.Name) {
		body = cutFrom(body, runeLen(company.Name))
	}
	company.BasicRaw = body

	// 依据句（"根据《…》，" / "根据…决议，"）原样保留
	if m := reBasis.FindStringSubmatch(body); m != nil {
		company.Basis = m[1] + "，"
	}

	if m := reEst.FindStringSubmatch(body); m != nil {
		mo, _ := strconv.Atoi(m[2])
		est := m[1] + "年" + strconv.Itoa(mo) + "月"
		if m[3] != "" && kind != "注销" {
			d, _ := strconv.Atoi(m[3])
			est += strconv.Itoa(d) + "日"
		}
		company.Est = est
	}
	if m := reRegPlace.FindStringSubmatch(body); m != nil {
		company.RegPlace = strings.TrimSpace(m[1])
	}
	if m := reLevel.FindStringSubmatch(body); m != nil {
		company.Level = m[1] + "级"
	}
	if m := reRelation.FindStringSubmatch(body); m != nil {
		rel := strings.TrimSpace(m[1])
		rel = reRelSuffix.ReplaceAllString(rel, "")
		company.Relation = rel
	}
	if m := reRegCapital.FindStringSubmatch(body); m != nil {
		company.RegCapital = strings.TrimRight(m[1], ".") + "万元"
	}
	if m := rePaid.FindStringSubmatch(body); m != nil {
		company.PaidCapital = strings.TrimRight(m[1], ".") + "万元"
	}
	if m := reUSCC.FindStringSubmatch(body); m != nil {
		code := stripAllSpaceGo(m[1])
		cr := []rune(code)
		if len(cr) > 18 {
			cr = cr[:18]
		}
		company.Uscc = string(cr)
	}
	if m := reOrgForm.FindStringSubmatch(body); m != nil {
		company.OrgForm = strings.TrimSpace(m[1])
	}
	if m := reCategory.FindStringSubmatch(body); m != nil {
		company.Category = NormalizeCategory(m[1])
	}
	if m := reIndustries.FindStringSubmatch(body); m != nil {
		company.Industries = NormalizeIndustries(m[1])
	}

	need := []string{"est", "level", "relation", "reg_capital", "org_form"}
	if kind == "注销" || kind == "变动" {
		need = append(need, "reg_place", "uscc")
	}
	if kind != "变动" {
		need = append(need, "category")
	}
	labels := map[string]string{
		"est": "成立日期", "reg_place": "注册地", "level": "子公司层级", "relation": "与集团关系",
		"reg_capital": "注册资本", "uscc": "统一社会信用代码", "org_form": "组织形式",
		"category": "企业类别",
	}
	getters := map[string]func() string{
		"est":         func() string { return company.Est },
		"reg_place":   func() string { return company.RegPlace },
		"level":       func() string { return company.Level },
		"relation":    func() string { return company.Relation },
		"reg_capital": func() string { return company.RegCapital },
		"uscc":        func() string { return company.Uscc },
		"org_form":    func() string { return company.OrgForm },
		"category":    func() string { return company.Category },
	}
	var missing []string
	for _, k := range need {
		if getters[k]() == "" {
			missing = append(missing, labels[k])
		}
	}
	if kind != "占有" && company.PaidCapital == "" {
		missing = append(missing, "实收资本")
	}
	if kind != "占有" && company.Industries == "" {
		missing = append(missing, "主要行业")
	}
	if len(missing) > 0 {
		*warnings = append(*warnings,
			"「"+company.Name+"」基本情况缺少："+strings.Join(missing, "、")+"（已按缺失处理）")
	}
}

func stripAllSpaceGo(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\u3000' && r != '\u00a0' &&
			r != '\v' && r != '\f' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- 叙述段 / 材料清单 ----

func parseNarration(company *Company, section []string, warnings *[]string) {
	var parts []string
	reNameLabel := regexp.MustCompile(`^(?:` + regexp.QuoteMeta(company.Name) + `)[：:]\s*(.{0,12})$`)
	for _, p := range section[1:] {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		t = reParenPrefix.ReplaceAllString(t, "")
		// "X公司：解散注销" 这类小节标签（公司名 + 冒号 + 情形标签）
		if m := reNameLabel.FindStringSubmatch(t); m != nil {
			label := strings.TrimSpace(m[1])
			if label != "" {
				if strings.Contains(label, "破产") {
					company.BankRuptcy = true
				}
				*warnings = append(*warnings, "已把情形标签「"+label+"」并入说明，不单独成句。")
			}
			continue
		}
		if t == company.Name ||
			(strings.HasPrefix(t, company.Name) && runeLen(t) <= runeLen(company.Name)+2) {
			continue
		}
		// "破产清算注销""解散注销"这类短标签：只作为情形标记，不进正文
		if runeLen(t) <= 12 && reShortLabel.MatchString(t) && !strings.Contains(t, "。") {
			if strings.Contains(t, "破产") {
				company.BankRuptcy = true
			}
			*warnings = append(*warnings, "已把情形标签「"+t+"」并入说明，不单独成句。")
			continue
		}
		parts = append(parts, t)
	}
	narration := strings.Join(parts, "")
	for _, sub := range company.Subsections {
		title := sub.Title
		if title != "" && strings.HasPrefix(narration, title) {
			narration = strings.TrimLeft(cutFrom(narration, runeLen(title)), "：:，, ")
		}
	}
	// 文本清洗：重复字、被截断的企业名
	before := narration
	narration = DedupeTokens(narration)
	var fixedName bool
	narration, fixedName = CompleteNameFragments(narration, company.Name)
	if narration != before {
		extra := ""
		if fixedName {
			extra = "、补全截断企业名"
		}
		*warnings = append(*warnings, "说明段已清洗（去重复字"+extra+"）。")
	}
	company.Narration = narration
	if company.Narration == "" {
		*warnings = append(*warnings, "「"+company.Name+"」未取到相关经济行为说明，正文留空。")
	}
}

func parseMaterials(sectionText string) []string {
	m := reMaterial1.FindStringSubmatch(sectionText)
	if m == nil {
		m = reMaterial2.FindStringSubmatch(sectionText)
	}
	if m == nil {
		return nil
	}
	var items []string
	for _, x := range strings.Split(m[1], "、") { // 参照实现仅按顿号切分
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		if n := runeLen(x); n >= 2 && n <= 30 {
			items = append(items, x)
		}
	}
	return items
}

// ---- 出资人表 ----

func normTable(table [][]string) [][]string {
	var rows [][]string
	for _, row := range table {
		cells := make([]string, len(row))
		any := false
		for i, c := range row {
			cells[i] = strings.TrimSpace(c)
			if cells[i] != "" {
				any = true
			}
		}
		if !any {
			continue
		}
		header := false
		for _, c := range cells {
			if strings.Contains(c, "出资人名称") {
				header = true
				break
			}
		}
		if header {
			continue // 表头由渲染层统一生成
		}
		rows = append(rows, cells)
	}
	return rows
}

// tableHasData 表里是否真有数据行：18 位信用代码，或一行里出现 2 个以上数字单元格。
func tableHasData(table [][]string) bool {
	if len(table) < 2 {
		return false
	}
	for _, row := range table {
		joined := strings.Join(row, "")
		if reUSCC18.MatchString(joined) {
			return true
		}
		nums := 0
		for _, c := range row {
			if reNumCell.MatchString(strings.TrimSpace(c)) {
				nums++
			}
		}
		if nums >= 2 {
			return true
		}
	}
	return false
}

// pickTables 返回 (主表, 变更前表, 变更后表)。纯表头表（只有 1 行）一律跳过。
func pickTables(tables [][][]string, kind string) ([][]string, [][]string, [][]string) {
	var seven [][][]string
	for _, t := range tables {
		if len(t) > 0 && len(t[0]) >= 7 && tableHasData(t) {
			seven = append(seven, t)
		}
	}
	if len(seven) == 0 {
		return nil, nil, nil
	}
	if kind == "变动" {
		if len(seven) >= 2 {
			return nil, normTable(seven[0]), normTable(seven[1])
		}
		return nil, normTable(seven[0]), nil
	}
	return normTable(seven[0]), nil, nil
}

// ---- 变动类"二、产权变动登记事项"的小节 ----

func parseSubsection(company *Company, section []string) {
	var sub *SubSection
	for _, p := range section[1:] {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		t = reParenPrefix.ReplaceAllString(t, "")
		if t == company.Name {
			continue
		}
		if m := reNumTitle.FindStringSubmatch(t); m != nil {
			company.Subsections = append(company.Subsections, SubSection{Title: m[1] + "." + m[2]})
			sub = &company.Subsections[len(company.Subsections)-1]
			continue
		}
		if strings.HasPrefix(t, "变更前") || strings.HasPrefix(t, "变更后") {
			continue
		}
		if sub == nil {
			company.Subsections = append(company.Subsections, SubSection{})
			sub = &company.Subsections[len(company.Subsections)-1]
		}
		sub.Body += t
	}
	for i := range company.Subsections {
		company.Subsections[i].Body = strings.TrimSpace(
			reTrailingAsFoll.ReplaceAllString(company.Subsections[i].Body, "${1}"))
	}
}

// ---- 主入口 ----

// Parse 把提取中间结构解析为 Request。
func Parse(extracted *extract.Extracted, group, target string, forceKind string) (*Request, error) {
	paras := extracted.Paragraphs
	flat := strings.Join(paras, "")
	flatRunes := []rune(flat)
	warnings := append([]string(nil), extracted.Warnings...)

	title := findTitle(flatRunes)
	if title == "" {
		return nil, &ParseError{"未能找到标题（含「关于办理…请示」的段落），请确认文件是产权登记请示。"}
	}

	mainTo := findMainTo(flat, group, target)
	signer := findSigner(paras, group)
	titleOrg := ""
	if tpos := indexRuneFrom(flatRunes, []rune("关于办理"), 0); tpos > 0 {
		head := string(flatRunes[:tpos])
		if cands := reTitleOrg.FindAllString(head, -1); len(cands) > 0 {
			titleOrg = cands[len(cands)-1]
		}
	}

	kind := DetectKind(title, flat, forceKind)
	if kind == "" {
		return nil, &ParseError{"未能识别登记类型（注销 / 变动 / 占有），标题为：" + title}
	}

	names := extractCompanyNames(paras, title, flatRunes, &warnings)
	if len(names) == 0 {
		shown := title
		if shown == "" {
			shown = "（无）"
		}
		return nil, &ParseError{"未能识别企业名称：标题、首段、小节标题、承诺书四种方式都没取到。\n标题识别为：" + shown}
	}

	stated := 0
	if m := reStated.FindStringSubmatch(flat); m != nil {
		raw := m[1]
		if allDigits(raw) {
			stated, _ = strconv.Atoi(raw)
		} else if idx := strings.Index(CNNum, raw); idx >= 0 {
			stated = idx + 1
		}
	}
	if stated != 0 && stated != len(names) {
		warnings = append(warnings, "文件自称 "+strconv.Itoa(stated)+" 户，实际识别到 "+
			strconv.Itoa(len(names))+" 户，已按识别结果生成。")
	}

	companies := make([]Company, 0, len(names))
	for _, n := range names {
		companies = append(companies, Company{Name: n})
	}

	idx1 := findSection(paras, "企业基本情况")
	idx2 := findSection(paras, "出资人情况")
	if idx2 == -1 {
		idx2 = findSection(paras, "产权变动登记事项")
	}
	idx3 := findSection(paras, "经济行为")
	idx4 := findSection(paras, "请示事项")

	if idx1 == -1 {
		return nil, &ParseError{"未找到「一、企业基本情况」章节，无法解析。"}
	}
	if idx2 == -1 {
		return nil, &ParseError{"未找到「二、企业出资人情况 / 产权变动登记事项」章节，无法解析。"}
	}
	if idx4 == -1 {
		warnings = append(warnings, "未找到「四、请示事项」章节，材料清单改用模版默认。")
	}

	sec1 := sectionTexts(paras, idx1)
	sec2 := sectionTexts(paras, idx2)
	var sec3, sec4 []string
	if idx3 != -1 {
		sec3 = sectionTexts(paras, idx3)
	}
	if idx4 != -1 {
		sec4 = sectionTexts(paras, idx4)
	}

	mainTable, beforeTable, afterTable := pickTables(extracted.Tables, kind)
	if len(mainTable) == 0 && kind != "变动" {
		warnings = append(warnings, "未取到出资人表，表格将只有表头与合计。")
	}
	if kind == "变动" && len(beforeTable) == 0 && len(afterTable) == 0 {
		warnings = append(warnings, "未取到变更前/变更后出资人表。")
	}

	materials := parseMaterials(strings.Join(sec4, ""))
	if len(materials) == 0 {
		warnings = append(warnings, "未取到材料清单，改用模版默认清单。")
	}

	for i := range companies {
		company := &companies[i]
		parseBasic(company, sec1, kind, &warnings)
		company.Investors = mainTable
		company.InvestorsBefore = beforeTable
		company.InvestorsAfter = afterTable
		if kind == "变动" {
			parseSubsection(company, sec2)
		}
		if len(sec3) > 0 {
			parseNarration(company, sec3, &warnings)
		} else {
			warnings = append(warnings, "未找到「三、相关经济行为说明」章节。")
		}
		if company.BankRuptcy {
			warnings = append(warnings,
				"「"+company.Name+"」为破产清算注销，承诺书第一条按破产清算口径改写。")
		}
	}

	alreadyGroup := mainTo != "" && mainTo == target && (signer == group || titleOrg == group)

	anyBankrupt := false
	for i := range companies {
		if companies[i].BankRuptcy {
			anyBankrupt = true
			break
		}
	}

	return &Request{
		Kind:         kind,
		Companies:    companies,
		Materials:    materials,
		MainTo:       mainTo,
		Signer:       signer,
		TitleOrg:     titleOrg,
		Warnings:     warnings,
		AlreadyGroup: alreadyGroup,
		BankRuptcy:   anyBankrupt,
		Contact:      findContact(flat),
		NoticeNo:     findNoticeNo(flat),
	}, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
