package web

import (
	"mime"
	"strings"
	"testing"
)

// 下载头使用真实文件名：中文按 RFC 5987 编码为 filename*=UTF-8''…，
// 且可被浏览器无损还原——不再是占位名 download.docx。
func TestContentDisposition(t *testing.T) {
	name := "示例控股集团有限公司关于办理所属测试公司注销产权登记的请示.docx"
	h := contentDisposition(name)
	if !strings.Contains(strings.ToLower(h), "filename*=utf-8''") {
		t.Fatalf("缺少 RFC 5987 文件名参数: %q", h)
	}
	if strings.Contains(h, "download.docx") {
		t.Fatalf("不得再使用占位名 download.docx: %q", h)
	}
	_, params, err := mime.ParseMediaType(h)
	if err != nil {
		t.Fatalf("下载头解析失败: %v", err)
	}
	if params["filename"] != name {
		t.Fatalf("文件名还原不一致: got %q want %q", params["filename"], name)
	}
}
