// 多户输入拆分（一户一文）：按企业标记切分段落/表格，为每户重建单户中间
// 结构再解析。对应 Python 参照实现 split.py 逐条移植。
package parse

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
)

var (
	splitSectionHead = regexp.MustCompile(`^[一二三四五六七八九十]{1,3}\s*、`)
	splitParenPrefix = regexp.MustCompile(`^[（(][一二三四五六七八九十]+[）)]\s*`)
)

// firstParaFmt 拆分后重建的首段（与参照实现 FIRST_PARA 一致）。
const firstParaFmt = "按照《湖北省国家出资企业产权登记管理实施办法》（鄂国资规〔2012〕8号）规定，" +
	"我公司现申请办理%s%s。有关情况报告如下："

// markerIndex 判断段落属于哪个企业（剥掉（一）前缀后等于/以前缀开头）。
func markerIndex(text string, names []string) int {
	t := splitParenPrefix.ReplaceAllString(strings.TrimSpace(text), "")
	for i, n := range names {
		if t == n || strings.HasPrefix(t, n) {
			return i
		}
	}
	return -1
}

// owners 块流状态机：返回 (段落归属, 表格归属)。-1=全局。
// 标题/红头/主送/首段强制全局；四、请示事项之后除承诺书首段外均全局。
func owners(ex *extract.Extracted, names []string) (map[int]int, map[int]int) {
	paraOwner := map[int]int{}
	tableOwner := map[int]int{}
	cur := -1
	curTail := -1
	inTail := false
	pi := 0
	for _, b := range ex.Blocks {
		if b.Kind == "p" {
			t := strings.TrimSpace(b.Text)
			forcedGlobal := (strings.Contains(t, "关于办理") && strings.Contains(t, "请示") && runeLen(t) < 90) ||
				strings.HasSuffix(t, "文件") ||
				strings.HasPrefix(t, "按照《") ||
				(runeLen(t) <= 25 && (strings.HasSuffix(t, "：") || strings.HasSuffix(t, ":")))
			switch {
			case forcedGlobal:
				paraOwner[pi] = -1
			case inTail:
				if t == "附件" || t == "承诺书" || strings.HasPrefix(t, "附件：") {
					paraOwner[pi] = -1
				} else if strings.HasPrefix(t, "现向") {
					mi := -1
					for i, n := range names {
						if strings.Contains(t, n) {
							mi = i
							break
						}
					}
					curTail = mi
					paraOwner[pi] = mi
				} else {
					paraOwner[pi] = curTail
				}
			default:
				mi := markerIndex(t, names)
				if mi >= 0 {
					cur = mi
					paraOwner[pi] = mi
				} else if splitSectionHead.MatchString(t) {
					cur = -1
					paraOwner[pi] = -1
					if strings.Contains(t, "请示事项") {
						inTail = true
					}
				} else {
					paraOwner[pi] = cur
				}
			}
			pi++
		} else {
			tableOwner[b.Index] = cur
		}
	}
	return paraOwner, tableOwner
}

// buildSingle 为第 i 户重建单户中间结构。
func buildSingle(ex *extract.Extracted, i int, names []string, kind string) *extract.Extracted {
	paraOwner, tableOwner := owners(ex, names)
	phrase := TypePhrase[kind]
	newTitle := "关于办理所属" + names[i] + phrase + "的请示"
	newFirst := fmt.Sprintf(firstParaFmt, names[i], phrase)

	var paragraphs []string
	var tables [][][]string
	var blocks []extract.Block
	pi := 0
	for _, b := range ex.Blocks {
		if b.Kind == "p" {
			owner, ok := paraOwner[pi]
			pi++
			if !(owner == -1 || owner == i) && ok {
				continue
			}
			text := b.Text
			if strings.Contains(text, "关于办理") && strings.Contains(text, "请示") && runeLen(text) < 90 {
				text = newTitle
			} else if strings.HasPrefix(strings.TrimSpace(text), "按照《") && strings.Contains(text, "现申请办理") {
				text = newFirst
			}
			paragraphs = append(paragraphs, text)
			blocks = append(blocks, extract.Block{Kind: "p", Text: text})
		} else {
			if tableOwner[b.Index] != i {
				continue
			}
			tables = append(tables, ex.Tables[b.Index])
			blocks = append(blocks, extract.Block{Kind: "tbl", Index: len(tables) - 1})
		}
	}
	return &extract.Extracted{
		Path:       ex.Path,
		Kind:       ex.Kind,
		Paragraphs: paragraphs,
		Tables:     tables,
		Blocks:     blocks,
		Warnings:   append([]string(nil), ex.Warnings...),
	}
}

// SplitRequests 一户一文：n>1 时拆成 n 个单户 Request。应在人工核对之前调用。
func SplitRequests(req *Request, ex *extract.Extracted, group, target string) ([]*Request, error) {
	if len(req.Companies) <= 1 {
		return []*Request{req}, nil
	}
	names := make([]string, len(req.Companies))
	for i, c := range req.Companies {
		names[i] = c.Name
	}
	var out []*Request
	for i, name := range names {
		single := buildSingle(ex, i, names, req.Kind)
		r, err := Parse(single, group, target, req.Kind)
		if err != nil {
			return nil, err
		}
		r.Materials = append([]string(nil), req.Materials...)
		r.NoticeNo = req.NoticeNo
		r.Warnings = append(r.Warnings,
			fmt.Sprintf("多户输入已按一户一文拆分：第 %d/%d 份（%s）。", i+1, len(names), name))
		out = append(out, r)
	}
	return out, nil
}
