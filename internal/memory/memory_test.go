package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tempStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "memory.json")
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestCorrectionRoundtrip(t *testing.T) {
	s, path := tempStore(t)
	s.RecordCorrection("name", "示例商贸新应收账款", "示例商贸新零售有限公司应收账款")
	s.RecordCorrection("name", "示例商贸新应收账款", "示例商贸新零售有限公司应收账款") // 再采纳一次
	if got, ok := s.ApplyCorrection("name", "示例商贸新应收账款"); !ok ||
		got != "示例商贸新零售有限公司应收账款" {
		t.Fatalf("纠错查询失败: %q %v", got, ok)
	}
	if s.Corrections[0].Count != 2 {
		t.Errorf("采纳次数应累计: %d", s.Corrections[0].Count)
	}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	s2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Corrections) != 1 || s2.Corrections[0].Count != 2 {
		t.Errorf("落盘重载不一致: %+v", s2.Corrections)
	}
	// 不同字段同模式不互通
	if _, ok := s2.ApplyCorrection("uscc", "示例商贸新应收账款"); ok {
		t.Error("字段隔离失效")
	}
}

func TestRecordCorrectionRejectsNoop(t *testing.T) {
	s, _ := tempStore(t)
	s.RecordCorrection("name", "  ", "X") // 空模式
	s.RecordCorrection("name", "A", "  ") // 空修正
	s.RecordCorrection("name", "A", "A")  // 原值=修正值
	if len(s.Corrections) != 0 {
		t.Errorf("无意义记录不应入库: %+v", s.Corrections)
	}
}

func TestCompanyMergeFillsOnlyMissing(t *testing.T) {
	s, path := tempStore(t)
	s.UpsertCompany(CompanyFacts{Name: "甲公司", Uscc: "91420100MA1111111X", Level: ""})
	s.UpsertCompany(CompanyFacts{Name: "甲公司", Uscc: "91420100MA2222222X", Level: "三级"})
	f, ok := s.CompanyByName("甲公司")
	if !ok {
		t.Fatal("档案缺失")
	}
	if f.Uscc != "91420100MA1111111X" {
		t.Errorf("已有值被覆盖: %q", f.Uscc)
	}
	if f.Level != "三级" {
		t.Errorf("缺失值未补: %q", f.Level)
	}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	s2, _ := Load(path)
	if f2, ok := s2.CompanyByName("甲公司"); !ok || f2.Level != "三级" {
		t.Errorf("档案落盘重载不一致: %+v", f2)
	}
}

func TestConventionHistory(t *testing.T) {
	s, path := tempStore(t)
	s.SetConvention("依据文号", "鄂国资规〔2012〕8号")
	s.SetConvention("依据文号", "鄂国资规〔2013〕1号")
	v, ok := s.Convention("依据文号")
	if !ok || v != "鄂国资规〔2013〕1号" {
		t.Fatalf("惯例值: %q", v)
	}
	if len(s.Conventions["依据文号"].History) != 1 ||
		s.Conventions["依据文号"].History[0] != "鄂国资规〔2012〕8号" {
		t.Errorf("历史未入档: %+v", s.Conventions["依据文号"].History)
	}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
}

func TestSaveCreatesBackupAndAtomicFile(t *testing.T) {
	s, path := tempStore(t)
	s.SetConvention("k", "v1")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("落盘失败: %v", err)
	}
	s.SetConvention("k", "v2")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("备份缺失: %v", err)
	}
	if !strings.Contains(string(bak), `"v1"`) {
		t.Error("备份应为旧版本内容")
	}
	cur, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(cur), `"v2"`) {
		t.Error("当前文件应为新版本")
	}
}

func TestCorruptFileRecovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.json")
	if err := os.WriteFile(path, []byte("{这不是JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatalf("损坏文件不应阻塞: %v", err)
	}
	if len(s.Corrections) != 0 {
		t.Error("应重建为空库")
	}
	entries, _ := os.ReadDir(dir)
	found := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "memory.json.corrupt-") {
			found = true
		}
	}
	if !found {
		t.Error("损坏原文件应被移存保留")
	}
}

func TestNoTelemetryFields(t *testing.T) {
	// 红线自检：记忆库结构不得包含任何上传/同步/遥测语义字段
	s, path := tempStore(t)
	s.RecordCorrection("name", "a", "b")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	joined := string(data)
	for _, banned := range []string{"upload", "sync", "telemetry", "remote", "endpoint"} {
		if strings.Contains(strings.ToLower(joined), banned) {
			t.Errorf("记忆库出现禁止语义字段: %q", banned)
		}
	}
}
