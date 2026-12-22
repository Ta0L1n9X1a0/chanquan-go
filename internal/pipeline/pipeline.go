// Package pipeline 串起提取/OCR/解析/校验各层（对应 Python 参照实现 pipeline.py）。
package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/autofill"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/memory"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ocr"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/validate"
)

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// SmartExtract 对应 pipeline.extract_smart：
// 文字层 PDF/docx 直接提取；扫描件自动转 PaddleOCR-VL（结果按文件哈希缓存）。
func SmartExtract(path string, settings config.Settings) (*extract.Extracted, error) {
	ex, err := extract.Extract(path)
	if err == nil {
		return ex, nil
	}
	var ee *extract.ExtractError
	if errors.As(err, &ee) && strings.Contains(ee.Msg, "扫描件") && settings.PaddleOCRToken != "" {
		md, oerr := ocr.OCRMarkdown(path, settings.PaddleOCRToken, settings.PaddleOCRModel, true)
		if oerr != nil {
			return nil, oerr
		}
		return ocr.MarkdownToExtracted(md, path), nil
	}
	return nil, err
}

// EngineCfg 对应 engine/配置.json 的解析侧字段（组织配置包将取代该文件）。
type EngineCfg struct {
	GroupName string `json:"集团公司名称"`
	SubmitTo  string `json:"主送机关"`

	// Role 发起单位角色："group"（集团本部，默认）|"sub"（二级单位）。
	// 决定配置界面显隐与起草模式默认链条跳，不影响渲染逻辑。
	Role string `json:"发起单位,omitempty"`

	ContactName   string `json:"集团联系人"` // 参照实现回退链：集团联系人 → 联系人
	ContactName2  string `json:"联系人"`
	ContactPhone  string `json:"集团联系电话"`
	ContactPhone2 string `json:"联系电话"`

	// SplitPerCompany 一户一文拆分开关（组织策略，并非所有企业都要求拆分）。
	// nil=未配置（默认开，与参照实现行为一致）；false=多户合并在一份里渲染。
	SplitPerCompany *bool `json:"一户一文"`

	// 二级→集团跳的发文方默认值（起草模式；集团本部用户可留空）。
	SubOrgName      string `json:"二级单位名称"`
	SubContactName  string `json:"二级联系人"`
	SubContactPhone string `json:"二级联系电话"`
}

// ProfilePath 组织配置包默认路径（cq serve 未显式指定 -profile 时使用）。
func ProfilePath() string {
	return filepath.Join(config.Dir(), "profile.json")
}

// ShouldSplit 报告是否按一户一文拆分。
func (c *EngineCfg) ShouldSplit() bool {
	return c.SplitPerCompany == nil || *c.SplitPerCompany
}

// SetSplit 显式设置拆分策略（供配置向导使用）。
func (c *EngineCfg) SetSplit(v bool) { c.SplitPerCompany = &v }

// GroupContact 对应 转换.group_contact：集团自己的联系人（不继承源件经办人）。
// 参照实现有内置默认姓名兜底，Go 版不内置（空则调用方决定省略联系人行）。
func (c *EngineCfg) GroupContact() string {
	name := c.ContactName
	if name == "" {
		name = c.ContactName2
	}
	phone := c.ContactPhone
	if phone == "" {
		phone = c.ContactPhone2
	}
	if name == "" {
		return ""
	}
	return "（联系人：" + name + "；联系电话：" + phone + "）"
}

// LoadEngineCfg 读取引擎配置 JSON（键名与 Python 配置.json 一致）。
func LoadEngineCfg(path string) (*EngineCfg, error) {
	var raw struct {
		GroupName       string `json:"集团公司名称"`
		SubmitTo        string `json:"主送机关"`
		ContactName     string `json:"集团联系人"`
		ContactName2    string `json:"联系人"`
		ContactPhone    string `json:"集团联系电话"`
		ContactPhone2   string `json:"联系电话"`
		Split           *bool  `json:"一户一文"`
		SubOrgName      string `json:"二级单位名称"`
		SubContactName  string `json:"二级联系人"`
		SubContactPhone string `json:"二级联系电话"`
	}
	if err := readJSON(path, &raw); err != nil {
		return nil, err
	}
	return &EngineCfg{
		GroupName:       raw.GroupName,
		SubmitTo:        raw.SubmitTo,
		ContactName:     raw.ContactName,
		ContactName2:    raw.ContactName2,
		ContactPhone:    raw.ContactPhone,
		ContactPhone2:   raw.ContactPhone2,
		SplitPerCompany: raw.Split,
		SubOrgName:      raw.SubOrgName,
		SubContactName:  raw.SubContactName,
		SubContactPhone: raw.SubContactPhone,
	}, nil
}

// ApplySettings 对应 ENGINE_OVERRIDE_KEYS：设置里的组织字段覆盖配置文件。
func (c *EngineCfg) ApplySettings(settings config.Settings) {
	if v := settings.Get("集团公司名称"); v != "" {
		c.GroupName = v
	}
	if v := settings.Get("主送机关"); v != "" {
		c.SubmitTo = v
	}
	if v := settings.Get("集团联系人"); v != "" {
		c.ContactName = v
	}
	if v := settings.Get("集团联系电话"); v != "" {
		c.ContactPhone = v
	}
}

// ParseRequest 对应 pipeline.parse_request：解析 → 信用代码/台账校验告警。
func ParseRequest(ex *extract.Extracted, cfg *EngineCfg, settings config.Settings,
	forceKind, ledgerPath string) (*parse.Request, error) {
	req, err := parse.Parse(ex, cfg.GroupName, cfg.SubmitTo, forceKind)
	if err != nil {
		return nil, err
	}
	req.Warnings = append(req.Warnings, validate.CheckRequest(req, resolveLedger(settings, ledgerPath))...)
	return req, nil
}

// PrepareRequests 对应 pipeline.prepare_requests：解析 → （按组织策略）一户一文
// 拆分 → 台账补全 → 校验告警合并。
func PrepareRequests(ex *extract.Extracted, cfg *EngineCfg, settings config.Settings,
	forceKind, ledgerPath string) ([]*parse.Request, error) {
	req, err := ParseRequest(ex, cfg, settings, forceKind, ledgerPath)
	if err != nil {
		return nil, err
	}
	idx := resolveLedger(settings, ledgerPath)
	var reqs []*parse.Request
	if cfg.ShouldSplit() && len(req.Companies) > 1 {
		reqs, err = parse.SplitRequests(req, ex, cfg.GroupName, cfg.SubmitTo)
		if err != nil {
			return nil, err
		}
	} else {
		reqs = []*parse.Request{req}
	}
	autofill.AutofillRequests(reqs, idx)
	for _, r := range reqs {
		for _, iss := range validate.InspectRequest(r, idx) {
			if !containsStr(r.Warnings, iss.Message) {
				r.Warnings = append(r.Warnings, iss.Message)
			}
		}
	}
	return reqs, nil
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// resolveLedger 对应 _ledger_index：显式路径优先，其次设置里的台账路径；失败返回 nil。
func resolveLedger(settings config.Settings, ledgerPath string) *ledger.Index {
	if ledgerPath == "" {
		ledgerPath = settings.Get("台账路径")
	}
	var idx *ledger.Index
	if ledgerPath != "" && fileExists(ledgerPath) {
		if li, err := ledger.LoadIndex(ledgerPath); err == nil {
			idx = li
		}
	}
	// 导入台账（用户在界面上传的自有台账）：按文件名（含时间戳前缀）升序合并，
	// 后导入的覆盖先导入的
	for _, p := range ledger.ImportedFiles(config.Dir()) {
		if li, err := ledger.LoadIndexFlexible(p); err == nil {
			if idx == nil {
				idx = li
			} else {
				ledger.Merge(idx, li)
			}
		}
	}
	return idx
}

// ApplyIssue 把一条校验建议应用到请求（界面"一键采纳"），并把修正写入
// 记忆（纠错记忆：原值→修正值）。二级单位来文表格里的信用代码错误即由此修复。
func ApplyIssue(req *parse.Request, iss validate.Issue, mem *memory.Store) error {
	if iss.Suggestion == "" {
		return errors.New("该问题没有可采纳的修复建议")
	}
	ci, _ := iss.Locator["ci"].(int)
	if ci < 0 || ci >= len(req.Companies) {
		return fmt.Errorf("定位越界: ci=%d", ci)
	}
	kind, _ := iss.Locator["kind"].(string)
	var old string
	switch kind {
	case "uscc":
		old = req.Companies[ci].Uscc
		req.Companies[ci].Uscc = iss.Suggestion
	case "investor":
		table, _ := iss.Locator["table"].(string)
		row, _ := iss.Locator["row"].(int)
		var rows [][]string
		switch table {
		case "main":
			rows = req.Companies[ci].Investors
		case "before":
			rows = req.Companies[ci].InvestorsBefore
		case "after":
			rows = req.Companies[ci].InvestorsAfter
		default:
			return fmt.Errorf("未知出资人表: %q", table)
		}
		if row < 0 || row >= len(rows) || len(rows[row]) < 3 {
			return fmt.Errorf("定位越界: %s[%d]", table, row)
		}
		old = rows[row][2]
		rows[row][2] = iss.Suggestion
	default:
		return fmt.Errorf("未知定位类型: %q", kind)
	}
	if mem != nil {
		mem.RecordCorrection("uscc", old, iss.Suggestion)
	}
	return nil
}

// ResolveLedger 供界面层复用：显式路径优先，其次设置里的台账路径；失败返回 nil。
func ResolveLedger(settings config.Settings, ledgerPath string) *ledger.Index {
	return resolveLedger(settings, ledgerPath)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
