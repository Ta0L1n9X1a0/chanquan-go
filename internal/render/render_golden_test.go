// 渲染金样回归：对照 Python 参照实现冻结的 outputs/*.docx 文本层。
// 流程与冻结完全同源：SmartExtract → PrepareRequests（拆分策略默认同参照）→
// Generate（含承诺书行距自适应）→ 输出文件名应与金样一致 → 文本层逐段对照。
// 行距数值不影响文本层，故 _fit_promise 的分页判定差异不会误报。
package render_test

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/render"
)

// docxText 是 docx 正文文本层的语义抽取（段落＋表格行/单元格）。
type docxText struct {
	Paras  []string
	Tables [][][]string
}

type xnode struct {
	local    string
	text     strings.Builder
	children []*xnode
}

func parseTree(r io.Reader) (*xnode, error) {
	dec := xml.NewDecoder(r)
	var stack []*xnode
	var root *xnode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{local: t.Name.Local}
			if len(stack) == 0 {
				root = n
			} else {
				top := stack[len(stack)-1]
				top.children = append(top.children, n)
			}
			stack = append(stack, n)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return root, nil
}

func findChild(n *xnode, local string) *xnode {
	for _, c := range n.children {
		if c.local == local {
			return c
		}
	}
	return nil
}

func allText(n *xnode) string {
	var sb strings.Builder
	var walk func(*xnode)
	walk = func(x *xnode) {
		if x.local == "t" || x.local == "instrText" {
			sb.WriteString(x.text.String())
		}
		for _, c := range x.children {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

// extractDocxText 读取 docx 正文文本层（只看 body 直接子级：段落/表格）。
func extractDocxText(path string) (*docxText, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var docXML *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docXML = f
			break
		}
	}
	if docXML == nil {
		return nil, errors.New("缺少 word/document.xml")
	}
	rc, err := docXML.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	root, err := parseTree(rc)
	if err != nil {
		return nil, err
	}
	body := findChild(root, "body")
	if body == nil {
		return nil, errors.New("缺少 body")
	}
	out := &docxText{}
	for _, child := range body.children {
		switch child.local {
		case "p":
			out.Paras = append(out.Paras, allText(child))
		case "tbl":
			var rows [][]string
			for _, tr := range child.children {
				if tr.local != "tr" {
					continue
				}
				var row []string
				for _, tc := range tr.children {
					if tc.local != "tc" {
						continue
					}
					cell := ""
					for _, p := range tc.children {
						if p.local == "p" {
							if cell != "" {
								cell += "\n"
							}
							cell += allText(p)
						}
					}
					row = append(row, cell)
				}
				rows = append(rows, row)
			}
			out.Tables = append(out.Tables, rows)
		}
	}
	return out, nil
}

func TestGoldenRender(t *testing.T) {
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
	var index struct {
		Meta struct {
			DateCN string `json:"date_cn"`
		} `json:"meta"`
		Cases []struct {
			ID     string `json:"id"`
			Source string `json:"source"`
			Status string `json:"status"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(idxData, &index); err != nil {
		t.Fatalf("index.json 解析失败: %v", err)
	}
	dateCN := index.Meta.DateCN
	if dateCN == "" {
		dateCN = "2026年12月21日"
	}

	cfgPath := os.Getenv("CHANQUAN_PARSE_CONFIG")
	if cfgPath == "" {
		cfgPath = "../../../src/chanquan/engine/配置.json"
	}
	engineCfg, err := pipeline.LoadEngineCfg(cfgPath)
	if err != nil {
		t.Skipf("本机无参照实现配置：%v", err)
	}
	settings := config.LoadSettings()
	engineCfg.ApplySettings(settings)
	contact := engineCfg.GroupContact()

	absCorpus, err := filepath.Abs(corpusDir)
	if err != nil {
		t.Fatal(err)
	}
	total, passed, skipped := 0, 0, 0
	outRoot := t.TempDir()
	for _, c := range index.Cases {
		if c.Status != "ok" && c.Status != "ok_already_group" {
			continue
		}
		goldenOutDir := filepath.Join(goldenDir, c.ID, "outputs")
		entries, err := os.ReadDir(goldenOutDir)
		if err != nil || len(entries) == 0 {
			continue
		}
		total++
		c := c
		t.Run(c.ID, func(t *testing.T) {
			src := filepath.Join(absCorpus, filepath.FromSlash(c.Source))
			ex, err := extract.Extract(src)
			if err != nil {
				var ee *extract.ExtractError
				if !errors.As(err, &ee) || !strings.Contains(ee.Msg, "扫描件") {
					t.Fatalf("提取失败: %v", err)
				}
				ex, err = pipeline.SmartExtract(src, settings)
				if err != nil {
					skipped++
					t.Skipf("OCR 路径提取失败: %v", err)
				}
			}
			reqs, err := pipeline.PrepareRequests(ex, engineCfg, settings, "", "")
			if err != nil {
				t.Fatalf("准备失败: %v", err)
			}
			outDir := filepath.Join(outRoot, c.ID)
			var gotFiles []string
			for _, req := range reqs {
				outPath, err := render.Generate(req, outDir, engineCfg.GroupName,
					engineCfg.SubmitTo, contact, dateCN)
				if err != nil {
					t.Fatalf("生成失败: %v", err)
				}
				gotFiles = append(gotFiles, filepath.Base(outPath))
			}
			// 文件名一致（确定性；ReadDir 为字母序，双方排序后对比）
			var wantFiles []string
			for _, e := range entries {
				wantFiles = append(wantFiles, e.Name())
			}
			sort.Strings(gotFiles)
			sort.Strings(wantFiles)
			if !reflect.DeepEqual(gotFiles, wantFiles) {
				t.Errorf("输出文件名不一致:\n  got : %v\n  want: %v", gotFiles, wantFiles)
				return
			}
			// 文本层逐段对照
			for _, wf := range wantFiles {
				want, err := extractDocxText(filepath.Join(goldenOutDir, wf))
				if err != nil {
					t.Fatalf("金样读取失败: %v", err)
				}
				got, err := extractDocxText(filepath.Join(outDir, wf))
				if err != nil {
					t.Fatalf("Go 输出读取失败: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("文本层不一致（%s）:\n%s", wf,
						firstTextDiff(want, got))
					return
				}
			}
			passed++
		})
	}
	t.Logf("渲染金样对照完成：共 %d 例，通过 %d，跳过 %d，失败 %d",
		total, passed, skipped, total-passed-skipped)
	if total > 0 && passed+skipped < total {
		t.Errorf("渲染金样回归未全绿：失败 %d 例", total-passed-skipped)
	}
}

func firstTextDiff(want, got *docxText) string {
	switch {
	case len(want.Paras) != len(got.Paras):
		return "段落数不同: want " + itoa(len(want.Paras)) + " got " + itoa(len(got.Paras))
	case len(want.Tables) != len(got.Tables):
		return "表格数不同: want " + itoa(len(want.Tables)) + " got " + itoa(len(got.Tables))
	}
	for i := range want.Paras {
		if want.Paras[i] != got.Paras[i] {
			return "第 " + itoa(i) + " 段:\n  want: " + want.Paras[i] + "\n  got : " + got.Paras[i]
		}
	}
	for ti := range want.Tables {
		if len(want.Tables[ti]) != len(got.Tables[ti]) {
			return "第 " + itoa(ti) + " 表行数不同"
		}
		for ri := range want.Tables[ti] {
			if !reflect.DeepEqual(want.Tables[ti][ri], got.Tables[ti][ri]) {
				return "第 " + itoa(ti) + " 表第 " + itoa(ri) + " 行:\n  want: " +
					strings.Join(want.Tables[ti][ri], "|") + "\n  got : " +
					strings.Join(got.Tables[ti][ri], "|")
			}
		}
	}
	return "存在未分类差异"
}

func itoa(n int) string { return strconv.Itoa(n) }

// TestRenderMultiCompany 多户合并（不拆分）时每户应有（一）（二）…二级标题，
// 且一/二/三各章节内序号重新起算；承诺书仍逐户整页。
func TestRenderMultiCompany(t *testing.T) {
	mk := func(name, est string, reg string, invName, invUscc string) parse.Company {
		return parse.Company{
			Name: name, Est: est, Level: "三级", Relation: "全资",
			RegCapital: reg, PaidCapital: reg, OrgForm: "有限责任公司",
			Investors: [][]string{
				{"", invName, invUscc, "国有全资企业", reg, reg, "100"},
				{"合计", "", "", "", reg, reg, "100"},
			},
			Narration: "经股东会决议解散" + name + "，已依法清算。",
		}
	}
	req := &parse.Request{
		Kind: "注销",
		Companies: []parse.Company{
			mk("示例商贸公司", "2017年12月", "2000万元", "示例商贸控股有限公司", "91420000AAAA0A0A0A"),
			mk("咸宁示例商贸再生资源公司", "2018年3月", "800万元", "示例商贸公司", "91420000BBBB0B0B0B"),
		},
	}
	d := render.Render(req, "示例控股集团有限公司", "省政府国资委", "2026年12月21日", "", 29)
	data, err := d.BuildZip()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "multi.docx")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	txt, err := extractDocxText(path)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(txt.Paras, "\n")
	// 三个章节（基本情况/出资人/经济行为）里每户都应有 （一）（二），且各自重新起算
	for _, want := range []string{"（一）示例商贸公司", "（二）咸宁示例商贸再生资源公司"} {
		if got := strings.Count(joined, want); got != 3 {
			t.Errorf("二级标题 %q 出现 %d 次，应为 3 次（三个章节各一次）", want, got)
		}
	}
	if !strings.Contains(joined, "附件：承诺书") || !strings.Contains(joined, "并郑重承诺：") {
		t.Error("多户合并版缺少承诺书（附件页）")
	}
}

// TestRenderSubRequest 二级→集团跳结构断言（规格确认稿：妥否请批示、
// 无材料清单句、责任句主体=本公司、落款（盖章）、上级表述=主送方）。
func TestRenderSubRequest(t *testing.T) {
	req := &parse.Request{
		Kind: "占有",
		Companies: []parse.Company{{
			Name: "示例商贸公司", Est: "2017年12月", Level: "三级",
			Relation: "全资", RegCapital: "2000万元", Category: "国有控股企业",
		}},
	}
	d := render.RenderSubRequest(req, "示例控股集团云谷科技有限公司",
		"示例控股集团有限公司", "2026年12月21日", "", 29)
	data, err := d.BuildZip()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sub.docx")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	txt, err := extractDocxText(path)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(txt.Paras, "\n")
	for _, want := range []string{
		"妥否，请批示。",
		"三、相关经济行为说明",
		"是示例控股集团有限公司的三级子公司",
		"本公司对上述企业产权登记的真实性",
		"示例控股集团云谷科技有限公司（盖章）",
		"现向示例控股集团有限公司申请办理所属示例商贸公司占有产权登记",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("二级版缺少要素: %q", want)
		}
	}
	if strings.Contains(joined, "内容包括：") {
		t.Error("二级版不应列明材料清单")
	}
	if strings.Contains(joined, "本集团对上述企业产权登记") {
		t.Error("二级版责任句应为本公司")
	}
}
