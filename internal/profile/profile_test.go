package profile

import (
	"path/filepath"
	"testing"
)

func TestLoadExampleProfile(t *testing.T) {
	p, err := Load(filepath.Join("..", "..", "profiles", "example-org.json"))
	if err != nil {
		t.Fatalf("加载示例组织配置失败: %v", err)
	}
	if p.GroupName == "" || p.SubmitTo == "" || p.ContactName == "" {
		t.Fatalf("必填字段缺失: %+v", p)
	}
}

func TestValidateMissing(t *testing.T) {
	if err := (OrgProfile{GroupName: "某港务集团"}).Validate(); err == nil {
		t.Fatal("缺主送机关与联系人时应报错")
	}
}
