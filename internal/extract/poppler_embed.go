//go:build embedpoppler

// 内嵌 poppler（构建脚本将 dist/poppler/bin/* 打包为 poppler_embedded.zip 后
// 以 -tags embedpoppler 构建）。zip 内嵌相比散文件可显著减小 exe 体积；
// 运行期首次使用 PDF 转换时释放到用户工作目录。
package extract

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
)

//go:embed poppler_embedded.zip
var embeddedPopplerZip []byte

const embeddedPopplerTag = "v26.09.0-0"

// embeddedPopplerDir 释放内嵌 poppler 到用户工作目录并返回其路径。
func embeddedPopplerDir() (string, error) {
	outDir := filepath.Join(config.Dir(), "poppler-embedded", embeddedPopplerTag)
	marker := filepath.Join(outDir, ".tag-ok")
	if data, err := os.ReadFile(marker); err == nil &&
		strings.TrimSpace(string(data)) == embeddedPopplerTag {
		return outDir, nil // 已释放过，直接复用
	}
	zr, err := zip.NewReader(bytes.NewReader(embeddedPopplerZip), int64(len(embeddedPopplerZip)))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		dest := filepath.Join(outDir, f.Name)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, data, 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(marker, []byte(embeddedPopplerTag), 0o644); err != nil {
		return "", err
	}
	return outDir, nil
}
