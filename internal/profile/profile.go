// Package profile 实现组织配置包：全省各单位的差异（集团名称、主送机关、
// 联系人等）全部外置于 JSON，程序零改动适配新单位（2027 开发计划 §2
// "全省通用"的定义）。
//
// JSON 键名与 Python 参照实现 engine/配置.json 的用户侧字段保持一致，便于迁移。
package profile

import (
	"encoding/json"
	"fmt"
	"os"
)

// OrgProfile 是一个单位的组织配置。
type OrgProfile struct {
	GroupName    string `json:"集团公司名称"`
	SubmitTo     string `json:"主送机关"`
	ContactName  string `json:"集团联系人"`
	ContactPhone string `json:"集团联系电话"`
	DefaultDate  string `json:"默认日期"`
}

// Load 从 JSON 文件读取并校验组织配置。
func Load(path string) (OrgProfile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return OrgProfile{}, fmt.Errorf("读取组织配置失败: %w", err)
	}
	var p OrgProfile
	if err := json.Unmarshal(data, &p); err != nil {
		return OrgProfile{}, fmt.Errorf("解析组织配置失败（%s）: %w", path, err)
	}
	return p, p.Validate()
}

// Validate 检查必填字段：集团名称、主送机关、集团联系人。
func (p OrgProfile) Validate() error {
	var missing []string
	if p.GroupName == "" {
		missing = append(missing, "集团公司名称")
	}
	if p.SubmitTo == "" {
		missing = append(missing, "主送机关")
	}
	if p.ContactName == "" {
		missing = append(missing, "集团联系人")
	}
	if len(missing) > 0 {
		return fmt.Errorf("组织配置缺少必填字段: %v", missing)
	}
	return nil
}
