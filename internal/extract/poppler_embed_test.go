//go:build embedpoppler

package extract

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedPopplerZip(t *testing.T) {
	zr, err := zip.NewReader(bytes.NewReader(embeddedPopplerZip), int64(len(embeddedPopplerZip)))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("内嵌条目数: %d, zip 大小: %.1f MB", len(zr.File), float64(len(embeddedPopplerZip))/1024/1024)
	if len(zr.File) < 100 {
		t.Fatalf("内嵌条目过少（%d）——embed 模式未生效", len(zr.File))
	}
	has := false
	for _, f := range zr.File {
		if filepath.Base(f.Name) == "pdftotext.exe" {
			has = true
		}
	}
	if !has {
		t.Fatal("内嵌 zip 缺少 pdftotext.exe")
	}
}

func TestEmbeddedPopplerRelease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, err := embeddedPopplerDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pdftotext.exe")); err != nil {
		t.Fatalf("释放目录缺少 pdftotext.exe: %v", err)
	}
	// 二次调用应走 .tag-ok 复用，不再重释放
	dir2, err := embeddedPopplerDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir2 != dir {
		t.Fatalf("二次释放路径不一致: %s != %s", dir2, dir)
	}
}
