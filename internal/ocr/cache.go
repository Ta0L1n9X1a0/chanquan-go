// OCR 结果按文件哈希缓存（对应 pipeline._ocr_cached）：key = sha1(文件字节)
// 前 16 位 + "_" + model（"/"→"_"），与 Python 参照实现完全同键，
// 两版共享 ~/.cache/chanquan-workbench/ocr/ 下的缓存。
package ocr

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// CacheDir 返回 OCR 缓存目录。
func CacheDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".cache", "chanquan-workbench", "ocr")
	}
	return filepath.Join(home, ".cache", "chanquan-workbench", "ocr")
}

func cachedMDPath(pdfPath, model string) (string, error) {
	data, err := os.ReadFile(pdfPath)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum(data)
	key := hex.EncodeToString(sum[:])[:16] + "_" + strings.ReplaceAll(model, "/", "_")
	return filepath.Join(CacheDir(), key+".md"), nil
}

// OCRMarkdown 取扫描件的 OCR markdown：缓存命中直接返回（离线可用），
// 未命中且无 Token 报错，有 Token 才发起真实调用并写缓存。
func OCRMarkdown(pdfPath, token, model string, useCache bool) (string, error) {
	cachePath, err := cachedMDPath(pdfPath, model)
	if err == nil && useCache {
		if b, rerr := os.ReadFile(cachePath); rerr == nil {
			return string(b), nil
		}
	}
	md, err := ocrMarkdownLive(pdfPath, token, model)
	if err != nil {
		return "", err
	}
	if cachePath != "" {
		_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
		_ = os.WriteFile(cachePath, []byte(md), 0o644)
	}
	return md, nil
}

// ocrMarkdownLive 对应 ocr_pdf_markdown：调用 API 并拼接各页 markdown。
func ocrMarkdownLive(pdfPath, token, model string) (string, error) {
	if token == "" {
		return "", &OcrError{"未配置 PaddleOCR Token，无法识别扫描件。请在设置中填写。"}
	}
	client, err := NewClient(token)
	if err != nil {
		return "", &OcrError{"PaddleOCR 认证失败，请检查 Token：" + err.Error()}
	}
	pages, err := client.ParseDocument(model, pdfPath)
	if err != nil {
		var ae *AuthError
		if asAuth(err, &ae) {
			return "", &OcrError{"PaddleOCR 认证失败，请检查 Token：" + err.Error()}
		}
		return "", &OcrError{"PaddleOCR 识别失败：" + err.Error()}
	}
	var parts []string
	for _, p := range pages {
		if strings.TrimSpace(p.MarkdownText) != "" {
			parts = append(parts, p.MarkdownText)
		}
	}
	md := strings.Join(parts, "\n\n")
	if strings.TrimSpace(md) == "" {
		return "", &OcrError{"PaddleOCR 未返回任何文本，请检查文件是否为空白页。"}
	}
	return md, nil
}

func asAuth(err error, target **AuthError) bool {
	ae, ok := err.(*AuthError)
	if ok {
		*target = ae
	}
	return ok
}
