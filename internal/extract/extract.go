// Package extract 把 .pdf/.docx 读成统一的中间结构（段落＋表格＋块序），
// 不做任何业务判断。对应 Python 参照实现 engine/提取.py。
//
// 设计要点（与参照实现逐条对应）：
//   - .pdf 走系统命令 pdftotext -layout 取文字层；文字层字符数 < 200 判为
//     扫描件，返回 ExtractError 中止（上层不得产出任何文件）。
//   - .pdf 另跑一次 pdftotext -bbox 取每个词的坐标，用于重建出资人表。
//   - .docx 解 zip 后直读 word/document.xml，段落/表格按 body 顺序产出；
//     文本语义复刻 python-docx 1.2（超链接并入段落、w:br 仅换行转 \n、
//     noBreakHyphen→"-"、ptab→"\t"、gridSpan 展开、vMerge 向上取根单元格）。
package extract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExtractError 面向用户的提取失败：消息可直接展示给人看。
type ExtractError struct{ Msg string }

func (e *ExtractError) Error() string { return e.Msg }

// Block 是块序列里的一个元素：段落（"p"）或表格引用（"tbl"）。
// JSON 形态与 Python 参照实现一致：["p", 文本] 或 ["tbl", 表格下标]。
type Block struct {
	Kind  string
	Text  string
	Index int
}

func (b Block) MarshalJSON() ([]byte, error) {
	if b.Kind == "tbl" {
		return json.Marshal([]any{"tbl", b.Index})
	}
	return json.Marshal([]any{"p", b.Text})
}

func (b *Block) UnmarshalJSON(data []byte) error {
	var arr []json.RawMessage
	if err := json.Unmarshal(data, &arr); err != nil {
		return err
	}
	if len(arr) != 2 {
		return fmt.Errorf("block 元素个数异常: %s", data)
	}
	if err := json.Unmarshal(arr[0], &b.Kind); err != nil {
		return err
	}
	switch b.Kind {
	case "p":
		return json.Unmarshal(arr[1], &b.Text)
	case "tbl":
		return json.Unmarshal(arr[1], &b.Index)
	default:
		return fmt.Errorf("未知块类型: %q", b.Kind)
	}
}

// Extracted 是提取结果：paragraphs 是"段落"级文本（PDF 已按缩进/标题合并回段落）。
type Extracted struct {
	Path       string       `json:"path"`
	Kind       string       `json:"kind"` // "pdf" | "docx"
	Paragraphs []string     `json:"paragraphs"`
	Tables     [][][]string `json:"tables"`
	Blocks     []Block      `json:"blocks"`
	Warnings   []string     `json:"warnings"`
}

// Extract 是对外入口：按后缀分派到 PDF / DOCX 提取。
func Extract(path string) (*Extracted, error) {
	p := path
	if st, err := os.Stat(p); err != nil {
		if os.IsNotExist(err) {
			return nil, &ExtractError{fmt.Sprintf("文件不存在：%s", p)}
		}
		return nil, &ExtractError{fmt.Sprintf("读取文件失败：%s", err)}
	} else if st.IsDir() {
		return nil, &ExtractError{fmt.Sprintf("不是一个文件：%s", p)}
	}
	switch suffix := strings.ToLower(filepath.Ext(p)); suffix {
	case ".pdf":
		return extractPDF(p)
	case ".docx":
		return extractDOCX(p)
	case ".doc":
		return nil, &ExtractError{"暂不支持老版 .doc，请先用 WPS/Word 另存为 .docx 或导出 PDF 后再转换。"}
	default:
		name := suffix
		if name == "" {
			name = "无扩展名"
		}
		return nil, &ExtractError{fmt.Sprintf("不支持的文件类型「%s」，仅支持 .pdf 与 .docx。", name)}
	}
}
