// Package parse 把提取出的段落/表格整理成结构化数据模型（登记类型、企业、
// 出资人、叙述、材料）。规则来自《模版规格.md》，对应 Python 参照实现
// engine/解析.py 逐条移植。
//
// 关键约定（与参照实现一致）：
//   - 登记类型按关键词判定，优先级 注销 > 变动 > 占有（只看标题与首段）；
//   - 公司名称四路兜底：①标题 ②首段 ③"（一）X公司"小节 ④承诺书；
//   - 全部落空 → ParseError，绝不产出 0 户文件。
//
// ⚠️ 移植注记：DUP_TOKEN 在 Python 里用了反向引用，Go regexp(RE2) 不支持，
// DedupeTokens 为手写等价实现（见 clean.go）。
package parse

// SubSection 是变动类"产权变动登记事项"下的小节。
type SubSection struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Company 是解析出的单户企业要素。
type Company struct {
	Name            string       `json:"name"`
	Basis           string       `json:"basis"`
	Est             string       `json:"est"`
	RegPlace        string       `json:"reg_place"`
	Level           string       `json:"level"`
	Relation        string       `json:"relation"`
	RegCapital      string       `json:"reg_capital"`
	PaidCapital     string       `json:"paid_capital"`
	Uscc            string       `json:"uscc"`
	OrgForm         string       `json:"org_form"`
	Category        string       `json:"category"`
	Industries      string       `json:"industries"`
	BasicRaw        string       `json:"basic_raw"`
	Investors       [][]string   `json:"investors"`
	InvestorsBefore [][]string   `json:"investors_before"`
	InvestorsAfter  [][]string   `json:"investors_after"`
	Narration       string       `json:"narration"`
	BankRuptcy      bool         `json:"bank_ruptcy"`
	Subsections     []SubSection `json:"subsections"`
}

// Request 是一份请示的完整结构化数据（渲染层的唯一输入）。
type Request struct {
	Kind         string    `json:"kind"`
	Companies    []Company `json:"companies"`
	Materials    []string  `json:"materials"`
	MainTo       string    `json:"main_to"`
	Signer       string    `json:"signer"`
	TitleOrg     string    `json:"title_org"`
	Warnings     []string  `json:"warnings"`
	AlreadyGroup bool      `json:"already_group"`
	BankRuptcy   bool      `json:"bank_ruptcy"`
	Contact      string    `json:"contact"`
	NoticeNo     string    `json:"notice_no"`
}

// ParseError 面向用户的解析失败：消息可直接展示给人看。
type ParseError struct{ Msg string }

func (e *ParseError) Error() string { return e.Msg }
