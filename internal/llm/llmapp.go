// 提示词与两个 LLM 应用：全文校对（L1 脱敏/L2 全文）与起草助手（说明段草稿）。
// 输出一律为"建议"，不落盘、不自动修改；界面语气是"建议"而非"纠错"。
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ReviewIssue 是一条全文校对建议。
type ReviewIssue struct {
	Type       string `json:"type"`       // 语言/一致性/逻辑/用词/结构
	Original   string `json:"original"`   // 原文片段（空串表示整段建议）
	Suggestion string `json:"suggestion"` // 建议改法
	Reason     string `json:"reason"`     // 为什么建议改
}

const reviewSystem = `你是公文校对助手，服务对象是国企经办人员。任务：对给定的一段产权登记请示文字提出"改进建议"。

重要原则：
1. 语气是"建议"而非"纠错"——原作者的写法没有错，只是也许可以更好；
2. 只提具体、可执行的修改建议，每条给出原文片段与建议改法；
3. 不要改写人名、机构名、金额、日期等事实（它们以 {ORG1}{AMT1}{DATE1}{CODE1} 等占位符出现，请原样保留占位符）；
4. 关注：语句通顺、公文语体、前后一致性、日期与数字的逻辑合理性、重复啰嗦、错别字与公文用词；
5. 没有值得提的建议就返回空数组，不要为凑数硬找；
6. 只输出 JSON 数组，格式：[{"type":"语言|一致性|逻辑|用词|结构","original":"原文片段","suggestion":"建议改法","reason":"简短理由"}]，不要输出任何其他文字。`

// Review 对文本做全文校对。mode=L1 时先脱敏（orgNames 为已知机构名），
// 返回的建议已映射回原文。styleSamples 为单位历史文书片段（few-shot，
// 让建议贴合本单位行文习惯）。
func Review(ctx context.Context, c *Client, text string, orgNames []string,
	mode string, styleSamples []string) ([]ReviewIssue, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("没有可校对的文本")
	}
	payload := text
	var mapping []Mapping
	if mode != "L2" {
		payload, mapping = Desensitize(text, orgNames)
	}
	user := "待校对文本：\n```\n" + payload + "\n```"
	if len(styleSamples) > 0 {
		user += "\n\n本单位历史文书片段（供参考其行文习惯，建议应与其风格一致）："
		for i, s := range styleSamples {
			user += fmt.Sprintf("\n【样本%d】\n```\n%s\n```", i+1, s)
		}
	}
	user += "\n\n请输出 JSON 数组。"
	reply, err := c.Chat(ctx, reviewSystem, user)
	if err != nil {
		return nil, err
	}
	issues, err := parseReviewJSON(reply)
	if err != nil {
		return nil, err
	}
	if len(mapping) > 0 {
		for i := range issues {
			issues[i].Original = Unmask(issues[i].Original, mapping)
			issues[i].Suggestion = Unmask(issues[i].Suggestion, mapping)
			issues[i].Reason = Unmask(issues[i].Reason, mapping)
		}
	}
	return issues, nil
}

func parseReviewJSON(reply string) ([]ReviewIssue, error) {
	s := strings.TrimSpace(reply)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	// 兼容模型包了一层对象的情形
	if strings.HasPrefix(s, "{") {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}"))
		if strings.HasPrefix(s, "\"issues\"") || strings.HasPrefix(s, "'issues'") {
			s = s[strings.Index(s, "["):]
		}
	}
	if !strings.HasPrefix(s, "[") {
		return nil, fmt.Errorf("大模型返回的不是 JSON 数组：%s", truncate(s, 120))
	}
	var issues []ReviewIssue
	if err := json.Unmarshal([]byte(s), &issues); err != nil {
		return nil, fmt.Errorf("校对建议解析失败: %w", err)
	}
	return issues, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// DraftNarration 起草助手：根据批文/决议原文生成"经济行为说明"段草稿。
// styleSamples 提供本单位行文习惯（few-shot）；orgLines 为组织口径与惯例
// （发文口径/抬头/主送/惯用语），AI 措辞须与其一致；这是显式触发的送审。
func DraftNarration(ctx context.Context, c *Client, sourceText, kind,
	companyName string, facts map[string]string, styleSamples, orgLines []string) (string, error) {
	if strings.TrimSpace(sourceText) == "" {
		return "", fmt.Errorf("请先粘贴批文/决议原文")
	}
	system := `你是国企公文起草助手。任务：根据给定的批文/决议原文，为产权登记请示起草"相关经济行为说明"段落。

要求：
1. 公文语体，庄重平实，第三人称叙述，句句有依据（只使用给定原文中的事实，不得编造）；
2. 按"经济行为的发生背景 → 决策程序（董事会/股东会决议及日期）→ 实施情况（协议签订/审批/登记等）"的顺序组织；
3. 涉及日期、金额、比例时必须与原文完全一致；
4. 篇幅 120—250 字，一到两段；直接输出段落正文，不要任何解释、标题或前后缀。`
	user := fmt.Sprintf("登记类型：%s\n企业名称：%s\n", kind, companyName)
	if len(facts) > 0 {
		user += "企业要素（可自然融入，不得虚构）：\n"
		for k, v := range facts {
			user += fmt.Sprintf("- %s: %s\n", k, v)
		}
	}
	user += "\n批文/决议原文：\n```\n" + sourceText + "\n```"
	if len(orgLines) > 0 {
		user += "\n\n组织口径（抬头、称谓与措辞必须与其一致）："
		for _, line := range orgLines {
			user += "\n- " + line
		}
	}
	if len(styleSamples) > 0 {
		user += "\n\n本单位历史文书片段（起草风格应与其保持一致）："
		for i, s := range styleSamples {
			user += fmt.Sprintf("\n【样本%d】\n```\n%s\n```", i+1, s)
		}
	}
	reply, err := c.Chat(ctx, system, user)
	if err != nil {
		return "", err
	}
	reply = strings.TrimSpace(reply)
	reply = strings.Trim(reply, "```")
	reply = strings.TrimSpace(strings.TrimPrefix(reply, "```json"))
	if reply == "" {
		return "", fmt.Errorf("大模型未返回草稿内容")
	}
	return reply, nil
}
