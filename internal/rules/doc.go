// Package rules 管理数据驱动的规则资产（compliance_matrix / field_dictionary /
// situations），Phase 3 用 go:embed 内嵌。
//
// 种子数据暂不导入：rules/*.json 由 Python 参照实现直接复用，但其中
// field_dictionary.json 含集团名称等敏感衍生信息，须待 P3 脱敏审计后再入库。
package rules
