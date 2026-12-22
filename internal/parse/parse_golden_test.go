// 金样回归：逐例对照 Python 参照实现冻结的 parsed.json。
// 金样仅存本机；解析输入与冻结时同源（文字层或 OCR 缓存路径）。
// group/target 取 Python 仓 engine/配置.json（仅本机），缺失时跳过。
package parse_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
)

func engineCfgFor(t *testing.T, settings config.Settings) *pipeline.EngineCfg {
	t.Helper()
	path := os.Getenv("CHANQUAN_PARSE_CONFIG")
	if path == "" {
		path = "../../../src/chanquan/engine/配置.json"
	}
	cfg, err := pipeline.LoadEngineCfg(path)
	if err != nil {
		t.Skipf("本机无参照实现配置（%s），跳过：%v", path, err)
	}
	cfg.ApplySettings(settings)
	return cfg
}

func TestGoldenParse(t *testing.T) {
	goldenDir := os.Getenv("CHANQUAN_GOLDEN_DIR")
	if goldenDir == "" {
		goldenDir = "../../../golden"
	}
	corpusDir := os.Getenv("CHANQUAN_CORPUS_DIR")
	if corpusDir == "" {
		corpusDir = "../../../资料/样例"
	}
	idxData, err := os.ReadFile(filepath.Join(goldenDir, "index.json"))
	if err != nil {
		t.Skipf("金样目录不可用（%s）：%v", goldenDir, err)
	}
	settings := config.LoadSettings()
	engineCfg := engineCfgFor(t, settings)
	var index struct {
		Cases []struct {
			ID     string `json:"id"`
			Source string `json:"source"`
			Status string `json:"status"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(idxData, &index); err != nil {
		t.Fatalf("index.json 解析失败: %v", err)
	}
	absCorpus, err := filepath.Abs(corpusDir)
	if err != nil {
		t.Fatal(err)
	}
	total, passed, skipped := 0, 0, 0
	for _, c := range index.Cases {
		if c.Status != "ok" && c.Status != "ok_already_group" {
			continue
		}
		total++
		c := c
		t.Run(c.ID, func(t *testing.T) {
			goldenData, err := os.ReadFile(filepath.Join(goldenDir, c.ID, "parsed.json"))
			if err != nil {
				skipped++
				t.Skipf("无金样 parsed.json: %v", err)
			}
			var want parse.Request
			if err := json.Unmarshal(goldenData, &want); err != nil {
				t.Fatalf("金样 JSON 解析失败: %v", err)
			}
			src := filepath.Join(absCorpus, filepath.FromSlash(c.Source))
			ex, err := extract.Extract(src)
			if err != nil {
				var ee *extract.ExtractError
				if !errors.As(err, &ee) || !strings.Contains(ee.Msg, "扫描件") {
					t.Fatalf("Go 提取失败: %v", err)
				}
				if settings.PaddleOCRToken == "" {
					skipped++
					t.Skip("本机未配置 OCR Token")
				}
				ex, err = pipeline.SmartExtract(src, settings)
				if err != nil {
					t.Fatalf("Go OCR 提取失败: %v", err)
				}
			}
			got, err := pipeline.ParseRequest(ex, engineCfg, settings, "", "")
			if err != nil {
				t.Fatalf("Go 解析失败（参照实现能成功，即为不一致）：%v", err)
			}
			normalizeReq(&want)
			normalizeReq(got)
			if !reflect.DeepEqual(got, &want) {
				reportParseDiff(t, &want, got)
				return
			}
			passed++
		})
	}
	t.Logf("解析金样对照完成：共 %d 例，通过 %d，跳过 %d，失败 %d",
		total, passed, skipped, total-passed-skipped)
	if total > 0 && passed+skipped < total {
		t.Errorf("解析金样回归未全绿：失败 %d 例", total-passed-skipped)
	}
}

func normalizeReq(r *parse.Request) {
	if r.Companies == nil {
		r.Companies = []parse.Company{}
	}
	if r.Materials == nil {
		r.Materials = []string{}
	}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
	for i := range r.Companies {
		c := &r.Companies[i]
		if c.Investors == nil {
			c.Investors = [][]string{}
		}
		if c.InvestorsBefore == nil {
			c.InvestorsBefore = [][]string{}
		}
		if c.InvestorsAfter == nil {
			c.InvestorsAfter = [][]string{}
		}
		if c.Subsections == nil {
			c.Subsections = []parse.SubSection{}
		}
	}
}

func reportParseDiff(t *testing.T, want, got *parse.Request) {
	t.Helper()
	switch {
	case got.Kind != want.Kind:
		t.Errorf("kind: got %q want %q", got.Kind, want.Kind)
	case !reflect.DeepEqual(got.Companies, want.Companies):
		t.Errorf("companies 不一致（got %d 户 / want %d 户）\n%s",
			len(got.Companies), len(want.Companies), firstCompanyDiff(want.Companies, got.Companies))
	case !reflect.DeepEqual(got.Materials, want.Materials):
		t.Errorf("materials: got %v want %v", got.Materials, want.Materials)
	case got.MainTo != want.MainTo:
		t.Errorf("main_to: got %q want %q", got.MainTo, want.MainTo)
	case got.Signer != want.Signer:
		t.Errorf("signer: got %q want %q", got.Signer, want.Signer)
	case got.TitleOrg != want.TitleOrg:
		t.Errorf("title_org: got %q want %q", got.TitleOrg, want.TitleOrg)
	case !reflect.DeepEqual(got.Warnings, want.Warnings):
		t.Errorf("warnings（got %d / want %d）:\n%s", len(got.Warnings), len(want.Warnings),
			firstStrDiff(want.Warnings, got.Warnings))
	case got.AlreadyGroup != want.AlreadyGroup:
		t.Errorf("already_group: got %v want %v", got.AlreadyGroup, want.AlreadyGroup)
	case got.BankRuptcy != want.BankRuptcy:
		t.Errorf("bank_ruptcy: got %v want %v", got.BankRuptcy, want.BankRuptcy)
	case got.Contact != want.Contact:
		t.Errorf("contact: got %q want %q", got.Contact, want.Contact)
	case got.NoticeNo != want.NoticeNo:
		t.Errorf("notice_no: got %q want %q", got.NoticeNo, want.NoticeNo)
	default:
		t.Errorf("存在未分类差异")
	}
}

func firstStrDiff(want, got []string) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if want[i] != got[i] {
			return "第 " + strconv.Itoa(i) + " 条:\n  want: " + want[i] + "\n  got : " + got[i]
		}
	}
	if len(want) != len(got) {
		n := len(want)
		if len(got) < n {
			n = len(got)
		}
		if len(want) > n {
			return "want 多出 " + strconv.Itoa(len(want)-n) + " 条，如: " + want[n]
		}
		return "got 多出 " + strconv.Itoa(len(got)-n) + " 条，如: " + got[n]
	}
	return "（长度相同但内容不同）"
}

func firstCompanyDiff(want, got []parse.Company) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if !reflect.DeepEqual(want[i], got[i]) {
			return firstFieldDiff(&want[i], &got[i], i)
		}
	}
	return "户数不同"
}

func firstFieldDiff(w, g *parse.Company, i int) string {
	switch {
	case w.Name != g.Name:
		return "第 " + itoa(i) + " 户 name: want " + w.Name + " got " + g.Name
	case w.Basis != g.Basis:
		return "第 " + itoa(i) + " 户 basis:\n  want: " + w.Basis + "\n  got : " + g.Basis
	case w.Est != g.Est:
		return "第 " + itoa(i) + " 户 est: want " + w.Est + " got " + g.Est
	case w.RegPlace != g.RegPlace:
		return "第 " + itoa(i) + " 户 reg_place: want " + w.RegPlace + " got " + g.RegPlace
	case w.Level != g.Level:
		return "第 " + itoa(i) + " 户 level: want " + w.Level + " got " + g.Level
	case w.Relation != g.Relation:
		return "第 " + itoa(i) + " 户 relation: want " + w.Relation + " got " + g.Relation
	case w.RegCapital != g.RegCapital:
		return "第 " + itoa(i) + " 户 reg_capital: want " + w.RegCapital + " got " + g.RegCapital
	case w.PaidCapital != g.PaidCapital:
		return "第 " + itoa(i) + " 户 paid_capital: want " + w.PaidCapital + " got " + g.PaidCapital
	case w.Uscc != g.Uscc:
		return "第 " + itoa(i) + " 户 uscc: want " + w.Uscc + " got " + g.Uscc
	case w.OrgForm != g.OrgForm:
		return "第 " + itoa(i) + " 户 org_form: want " + w.OrgForm + " got " + g.OrgForm
	case w.Category != g.Category:
		return "第 " + itoa(i) + " 户 category: want " + w.Category + " got " + g.Category
	case w.Industries != g.Industries:
		return "第 " + itoa(i) + " 户 industries:\n  want: " + w.Industries + "\n  got : " + g.Industries
	case w.BasicRaw != g.BasicRaw:
		return "第 " + itoa(i) + " 户 basic_raw:\n  want: " + w.BasicRaw + "\n  got : " + g.BasicRaw
	case !reflect.DeepEqual(w.Investors, g.Investors):
		return "第 " + itoa(i) + " 户 investors 行数: want " + itoa(len(w.Investors)) +
			" got " + itoa(len(g.Investors))
	case !reflect.DeepEqual(w.InvestorsBefore, g.InvestorsBefore):
		return "第 " + itoa(i) + " 户 investors_before 不同"
	case !reflect.DeepEqual(w.InvestorsAfter, g.InvestorsAfter):
		return "第 " + itoa(i) + " 户 investors_after 不同"
	case w.Narration != g.Narration:
		return "第 " + itoa(i) + " 户 narration:\n  want: " + w.Narration + "\n  got : " + g.Narration
	case w.BankRuptcy != g.BankRuptcy:
		return "第 " + itoa(i) + " 户 bank_ruptcy: want " + boolStr(w.BankRuptcy) + " got " + boolStr(g.BankRuptcy)
	case !reflect.DeepEqual(w.Subsections, g.Subsections):
		return "第 " + itoa(i) + " 户 subsections 不同"
	}
	return "第 " + itoa(i) + " 户存在未分类差异"
}

func itoa(n int) string { return strconv.Itoa(n) }

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
