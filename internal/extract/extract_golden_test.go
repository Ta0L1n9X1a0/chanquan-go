// 金样回归：逐例对照 Python 参照实现冻结的 extracted.json。
// 金样仅存本机（含真实业务数据，绝不入库）；目录不存在时跳过，
// 保证公开 CI 上 go test ./... 依然全绿。
//
// 扫描件金样走 OCR 路径（与冻结时的 Python extract_smart 同款缓存），
// 需要本机 settings.json 配有 OCR Token（缓存命中时不发起网络调用）。
// 本文件为外部测试包：pipeline 依赖 extract，只有 _test 包能反向引用它。
package extract_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
)

// 金样回归：逐例对照 Python 参照实现冻结的 extracted.json。
// 金样仅存本机（含真实业务数据，绝不入库）；目录不存在时跳过，
// 保证公开 CI 上 go test ./... 依然全绿。
func TestGoldenExtraction(t *testing.T) {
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
		t.Skipf("金样目录不可用（%s），本机之外跳过：%v", goldenDir, err)
	}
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
	settings := config.LoadSettings()
	total, passed, skipped := 0, 0, 0
	for _, c := range index.Cases {
		if c.Status != "ok" && c.Status != "ok_already_group" {
			continue
		}
		total++
		c := c
		t.Run(c.ID, func(t *testing.T) {
			goldenData, err := os.ReadFile(filepath.Join(goldenDir, c.ID, "extracted.json"))
			if err != nil {
				skipped++
				t.Skipf("无金样 extracted.json: %v", err)
			}
			var want extract.Extracted
			if err := json.Unmarshal(goldenData, &want); err != nil {
				t.Fatalf("金样 JSON 解析失败: %v", err)
			}
			src := filepath.Join(absCorpus, filepath.FromSlash(c.Source))
			got, err := extract.Extract(src)
			if err != nil {
				var ee *extract.ExtractError
				if !errors.As(err, &ee) || !strings.Contains(ee.Msg, "扫描件") {
					t.Fatalf("Go 提取失败（参照实现能成功，即为不一致）：%v", err)
				}
				// 扫描件金样 = OCR 路径：走与 Python extract_smart 相同的缓存
				if settings.PaddleOCRToken == "" {
					skipped++
					t.Skip("本机未配置 OCR Token，无法对照 OCR 路径金样")
				}
				got, err = pipeline.SmartExtract(src, settings)
				if err != nil {
					t.Fatalf("Go OCR 路径提取失败（缓存命中应为离线成功）：%v", err)
				}
			}
			normalizeEmpty(&want)
			normalizeEmpty(got)
			if !reflect.DeepEqual(got, &want) {
				reportDiff(t, &want, got)
				return
			}
			passed++
		})
	}
	t.Logf("金样对照完成：共 %d 例，通过 %d，跳过 %d，失败 %d", total, passed, skipped, total-passed-skipped)
	if total > 0 && passed+skipped < total {
		t.Errorf("金样回归未全绿：失败 %d 例", total-passed-skipped)
	}
}

func normalizeEmpty(e *extract.Extracted) {
	if e.Paragraphs == nil {
		e.Paragraphs = []string{}
	}
	if e.Tables == nil {
		e.Tables = [][][]string{}
	}
	if e.Blocks == nil {
		e.Blocks = []extract.Block{}
	}
	if e.Warnings == nil {
		e.Warnings = []string{}
	}
}

func reportDiff(t *testing.T, want, got *extract.Extracted) {
	t.Helper()
	switch {
	case got.Kind != want.Kind:
		t.Errorf("kind 不一致：got %q want %q", got.Kind, want.Kind)
	case got.Path != want.Path:
		t.Errorf("path 不一致：got %q want %q", got.Path, want.Path)
	case !reflect.DeepEqual(got.Paragraphs, want.Paragraphs):
		t.Errorf("段落不一致（got %d 段 / want %d 段）\n%s",
			len(got.Paragraphs), len(want.Paragraphs), firstStrDiff(want.Paragraphs, got.Paragraphs))
	case !reflect.DeepEqual(got.Tables, want.Tables):
		t.Errorf("表格不一致（got %d 表 / want %d 表）\n%s",
			len(got.Tables), len(want.Tables), firstTableDiff(want.Tables, got.Tables))
	case !reflect.DeepEqual(got.Blocks, want.Blocks):
		t.Errorf("块序不一致（got %d 块 / want %d 块）\n%s",
			len(got.Blocks), len(want.Blocks), firstBlockDiff(want.Blocks, got.Blocks))
	case !reflect.DeepEqual(got.Warnings, want.Warnings):
		t.Errorf("告警不一致：got %q want %q", got.Warnings, want.Warnings)
	default:
		t.Errorf("存在未分类差异（DeepEqual 不等但逐项比较未命中）")
	}
}

func firstStrDiff(want, got []string) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if want[i] != got[i] {
			return fmt.Sprintf("第 %d 段:\n  want: %q\n  got : %q", i, want[i], got[i])
		}
	}
	if len(want) != len(got) {
		n := len(want)
		if len(got) < n {
			n = len(got)
		}
		var b strings.Builder
		if len(want) > n {
			fmt.Fprintf(&b, "want 多出 %d 段，如: %q", len(want)-n, want[n])
		} else {
			fmt.Fprintf(&b, "got 多出 %d 段，如: %q", len(got)-n, got[n])
		}
		return b.String()
	}
	return "（长度相同但内容不同）"
}

func firstTableDiff(want, got [][][]string) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if !reflect.DeepEqual(want[i], got[i]) {
			wj, _ := json.Marshal(want[i])
			gj, _ := json.Marshal(got[i])
			return fmt.Sprintf("第 %d 张表:\n  want: %s\n  got : %s", i, wj, gj)
		}
	}
	return fmt.Sprintf("表数不同 want=%d got=%d", len(want), len(got))
}

func firstBlockDiff(want, got []extract.Block) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if want[i] != got[i] {
			return fmt.Sprintf("第 %d 块: want %+v got %+v", i, want[i], got[i])
		}
	}
	return fmt.Sprintf("块数不同 want=%d got=%d", len(want), len(got))
}
