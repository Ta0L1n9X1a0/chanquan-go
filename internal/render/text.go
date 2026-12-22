// 各章节文字构建：标题词块、首段、基本情况句、请示事项、承诺书条款。
// 对应 渲染.py 的 title_tokens / build_lead / build_basic / build_request_text /
// promise_clauses / split_title，措辞逐字一致。
package render

import (
	"fmt"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
)

func namesPhrase(companies []parse.Company) string {
	names := make([]string, len(companies))
	for i, c := range companies {
		names[i] = c.Name
	}
	if len(names) <= 2 {
		return strings.Join(names, "、")
	}
	return fmt.Sprintf("%s、%s等", names[0], names[1])
}

// TitleTokens 标题词块（按词意断行的输入）。
// 一企一户（国资委相关处室确认）：单户写请示不写户数，多户保留。
func TitleTokens(group, kind string, companies []parse.Company) []string {
	n := len(companies)
	tokens := []string{group + "关于办理所属"}
	if n == 1 {
		tokens = append(tokens, companies[0].Name)
	} else {
		tokens = append(tokens, companies[0].Name)
		tokens = append(tokens, companies[1].Name)
		if n > 2 {
			tokens[len(tokens)-1] += "等"
		}
		tokens = append(tokens, fmt.Sprintf("%d户子公司", n))
	}
	tokens = append(tokens, parse.TypePhrase[kind]+"的请示")
	return tokens
}

// BuildLead 首段。
func BuildLead(kind string, companies []parse.Company) string {
	n := len(companies)
	if n == 1 {
		return fmt.Sprintf("按照%s规定，我公司现申请办理%s%s。有关情况报告如下：",
			BasisLaw, companies[0].Name, parse.TypePhrase[kind])
	}
	return fmt.Sprintf("按照%s规定，我公司现申请办理%s%d户子公司%s。有关情况报告如下：",
		BasisLaw, namesPhrase(companies), n, parse.TypePhrase[kind])
}

// BuildBasic 分句有则拼、无则整句跳过——绝不留下"成立于，""注册资本万元"这类残句。
func BuildBasic(group, kind string, c *parse.Company) string {
	var segs []string
	switch {
	case c.Est != "":
		segs = append(segs, fmt.Sprintf("%s成立于%s", c.Name, c.Est))
	case c.Level != "":
		// 没有成立日期时用"系…级子公司"承接，避免出现"X公司，是…"这种断句
		segs = append(segs, fmt.Sprintf("%s系%s的%s子公司", c.Name, group, c.Level))
	default:
		segs = append(segs, c.Name)
	}
	if (kind == "注销" || kind == "变动") && c.RegPlace != "" {
		segs = append(segs, "注册地"+c.RegPlace)
	}
	if c.Level != "" && c.Est != "" {
		segs = append(segs, fmt.Sprintf("是%s的%s子公司", group, c.Level))
	}
	if c.Relation != "" {
		segs = append(segs, fmt.Sprintf("与%s关系为%s", group, c.Relation))
	}
	if c.RegCapital != "" {
		segs = append(segs, "注册资本"+c.RegCapital)
	}
	if c.PaidCapital != "" {
		segs = append(segs, "实收资本"+c.PaidCapital)
	}
	if (kind == "注销" || kind == "变动") && c.Uscc != "" {
		segs = append(segs, "统一社会信用代码为"+c.Uscc)
	}
	if c.OrgForm != "" {
		segs = append(segs, "组织形式为"+c.OrgForm)
	}
	if (kind == "注销" || kind == "占有") && c.Category != "" {
		segs = append(segs, "企业类别为"+c.Category)
	}
	if c.Industries != "" {
		segs = append(segs, "公司主要行业为"+c.Industries)
	}
	return c.Basis + strings.Join(segs, "，") + "。"
}

// BuildRequestText 四、请示事项整段。
func BuildRequestText(group string, materials []string, kind string, companies []parse.Company) string {
	n := len(companies)
	mats := ""
	if len(materials) > 0 {
		var valid []string
		for _, m := range materials {
			if strings.TrimSpace(m) != "" {
				valid = append(valid, m)
			}
		}
		mats = strings.Join(valid, "、")
	}
	if mats == "" {
		mats = defaultMaterials[kind]
	}
	mats = strings.TrimSuffix(mats, "等")
	if n == 1 {
		return fmt.Sprintf("经%s审核并出具承诺书，承诺报送的%s产权登记时点产权清晰，"+
			"经济行为履行了必要的决策程序，系统数据填写无误，资料真实、准确、齐全，"+
			"内容包括：%s等，符合%s等相关国资监管规定，现申请办理上述子公司%s。",
			group, companies[0].Name, mats, BasisLaw, parse.TypePhrase[kind])
	}
	return fmt.Sprintf("经%s审核并出具承诺书，承诺报送的%s%d户子公司产权登记时点产权清晰，"+
		"经济行为履行了必要的决策程序，系统数据填写无误，资料真实、准确、齐全，"+
		"内容包括：%s等，符合%s等相关国资监管规定，现申请办理上述%d户子公司%s。",
		group, namesPhrase(companies), n, mats, BasisLaw, n, parse.TypePhrase[kind])
}

// BuildRequestTextSub 二级版"四、请示事项"：无材料清单句（作者校订 #6），
// 审核并出具承诺书的主体为二级单位（Sender）。
func BuildRequestTextSub(sender, kind string, companies []parse.Company) string {
	n := len(companies)
	if n == 1 {
		return fmt.Sprintf("经%s审核并出具承诺书，承诺报送的%s产权登记时点产权清晰，"+
			"经济行为履行了必要的决策程序，系统数据填写无误，资料真实、准确、齐全，"+
			"符合%s等相关国资监管规定，现申请办理上述子公司%s。",
			sender, companies[0].Name, BasisLaw, parse.TypePhrase[kind])
	}
	return fmt.Sprintf("经%s审核并出具承诺书，承诺报送的%s%d户子公司产权登记时点产权清晰，"+
		"经济行为履行了必要的决策程序，系统数据填写无误，资料真实、准确、齐全，"+
		"符合%s等相关国资监管规定，现申请办理上述%d户子公司%s。",
		sender, namesPhrase(companies), n, BasisLaw, n, parse.TypePhrase[kind])
}

// PromiseClauses 承诺书条款（按类型分口径；注销分破产/普通）。
func PromiseClauses(group, kind string, c *parse.Company, noticeNo string) []string {
	law := fmt.Sprintf("严格按照%s等相关国资监管规定", BasisLaw)
	if kind == "占有" {
		notice := "名称自主申报告知书"
		if noticeNo != "" {
			notice = fmt.Sprintf("名称自主申报告知书（文件编号：%s）", noticeNo)
		}
		return []string{
			fmt.Sprintf("一、%s%s，相关经济行为合规，履行了必要的决策程序，经济行为决策（批复）文件、"+
				"公司章程相关信息与市场监督管理局出具了%s一致。", group, law, notice),
			fmt.Sprintf("二、%s在湖北省国资委产权管理综合信息系统内提交的资料真实、准确、齐全，系统填报的占有产权登记信息无误。"+
				"产权登记时点的企业名称、注册资本等基本信息和国有股东、认缴资本、出资人类型等股东信息与公司章程等载明的信息一致。", group),
			fmt.Sprintf("三、%s在办理完市场主体登记后，在3个工作日内，通过湖北省国资委产权管理综合信息系统“三证合一修改”模块（暂定），"+
				"上传新办理的统一信用代码证书，据实补录填报统一社会信用编码、注册日期和登记企业名称等信息。", group),
		}
	}
	if kind == "变动" {
		return []string{
			fmt.Sprintf("一、%s%s，相关经济行为合规，履行了必要的决策程序。", group, law),
			fmt.Sprintf("二、%s在湖北省国资委产权管理综合信息系统内提交的资料真实、准确、齐全，系统填报的变动产权登记信息无误。"+
				"产权登记时点的企业名称、注册资本等基本信息和国有股东、实缴资本、出资人类型等股东信息与经济行为决策文件、"+
				"评估报告、审计报告、评估备案表等载明的信息一致。", group),
			fmt.Sprintf("三、%s在办理完市场主体变更登记后，在3个工作日内，通过湖北省国资委产权管理综合信息系统“三证合一修改”模块（暂定），"+
				"上传新办理的统一信用代码证书，据实补录填报统一社会信用编码、注册日期和登记企业名称等信息。", group),
		}
	}
	// 注销
	var tail string
	if c.BankRuptcy {
		tail = "公司注销解散、注销公告、破产清算流程合规，剩余财产分配情况按照法院裁定及法定清偿顺序执行。"
	} else {
		tail = "公司注销解散、注销公告、清算流程合规，剩余财产分配情况按照股东的出资比例分配。"
	}
	return []string{
		fmt.Sprintf("一、%s%s，相关经济行为合规，履行了必要的决策程序，%s", group, law, tail),
		fmt.Sprintf("二、%s在湖北省国资委产权管理综合信息系统内提交的资料真实、准确、齐全，系统填报的注销产权登记信息无误。"+
			"产权登记时点的企业名称、注册资本等基本信息和国有股东、实缴资本、出资人类型等股东信息与经济行为决策文件、"+
			"清算审计报告、剩余财产分配等载明的信息一致。", group),
	}
}

// SplitTitle 按词意断行：只在词块之间换行，末行不留 2—3 字。
func SplitTitle(tokens []string, width int) []string {
	if width <= 0 {
		width = 18
	}
	var lines []string
	buf := ""
	for _, tok := range tokens {
		tr := []rune(tok)
		for len(tr) > width {
			if buf != "" {
				lines = append(lines, buf)
				buf = ""
			}
			lines = append(lines, string(tr[:width]))
			tr = tr[width:]
		}
		tok = string(tr)
		if runeLen(buf)+runeLen(tok) <= width {
			buf += tok
		} else {
			if buf != "" {
				lines = append(lines, buf)
			}
			buf = tok
		}
	}
	if buf != "" {
		lines = append(lines, buf)
	}
	for len(lines) >= 2 {
		last := runeLen(lines[len(lines)-1])
		prev := runeLen(lines[len(lines)-2])
		if !(last >= 1 && last <= 4 && prev > 6) {
			break
		}
		move := 5 - last
		if prev-6 < move {
			move = prev - 6
		}
		if move <= 0 {
			break
		}
		pr := []rune(lines[len(lines)-2])
		lines[len(lines)-1] = string(pr[prev-move:]) + lines[len(lines)-1]
		lines[len(lines)-2] = string(pr[:prev-move])
	}
	return lines
}

func runeLen(s string) int { return len([]rune(s)) }
