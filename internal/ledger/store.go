package ledger

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// ImportsDir 返回导入台账存放目录（<配置目录>/ledger）。
func ImportsDir(configDir string) string {
	return filepath.Join(configDir, "ledger")
}

// ImportedFiles 列出已导入的台账文件（文件名含时间戳前缀，升序=导入顺序）。
func ImportedFiles(configDir string) []string {
	entries, err := os.ReadDir(ImportsDir(configDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".xlsx") &&
			strings.HasPrefix(e.Name(), "导入-") {
			out = append(out, filepath.Join(ImportsDir(configDir), e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// SaveImported 把上传的台账保存到导入目录，返回落盘路径。
// 文件名加时间戳前缀避免同名覆盖；导入顺序即文件名排序顺序。
func SaveImported(configDir, originalName string, data []byte) (string, error) {
	dir := ImportsDir(configDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := filepath.Base(originalName)
	if base == "" || base == "." || base == "/" {
		base = "台账.xlsx"
	}
	name := time.Now().Format("20060102-150405") + "-" + base
	return filepath.Join(dir, "导入-"+name), os.WriteFile(filepath.Join(dir, "导入-"+name), data, 0o600)
}

// DeleteImported 删除一份导入台账。
func DeleteImported(configDir, path string) error {
	if !strings.HasPrefix(path, ImportsDir(configDir)+string(os.PathSeparator)) {
		return fmt.Errorf("路径不在导入目录内")
	}
	return os.Remove(path)
}

// TemplateMainColumns 标准模板主表列（与导入器的同义口径一一对应）。
var TemplateMainColumns = []string{
	"统一社会信用代码", "企业名称", "企业产权级次", "企业类型", "企业组织形式",
	"直接上级管理单位名称", "成立日期", "注册地址", "注册资本万元", "注册资本币种",
	"实收资本万元", "实收资本币种", "主要行业",
}

// TemplateShareholderColumns 标准模板股东明细列。
var TemplateShareholderColumns = []string{
	"统一社会信用代码", "企业全称", "出资人", "持股比例", "股东出资金额万元",
	"出资人类别", "出资人统一信用代码",
}

// WriteTemplate 生成标准导入模板 xlsx（三页：企业信息台账、股东信息明细、填写说明），
// 示例行全部为虚构企业。
func WriteTemplate() (*excelize.File, error) {
	f := excelize.NewFile()
	main := "企业信息台账"
	sh := "股东信息明细"
	f.SetSheetName("Sheet1", main)
	if err := f.SetColWidth(main, "A", "M", 18); err != nil {
		return nil, err
	}
	for i, h := range TemplateMainColumns {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(main, cell, h); err != nil {
			return nil, err
		}
	}
	mainRows := [][]any{
		{"91110000MA01X0001A", "示例控股集团有限公司", "一级", "国有全资", "有限责任公司",
			"示例省人民政府国有资产监督管理委员会", "1992-03-15", "示例市云谷大道 1 号",
			500000, "人民币", 500000, "人民币", "软件和信息技术服务业"},
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "二级", "国有控股", "有限责任公司",
			"示例控股集团有限公司", "2008-10-20", "示例市软件园路 8 号",
			12000, "人民币", 12000, "人民币", "信息系统集成服务"},
	}
	for r, row := range mainRows {
		for i, v := range row {
			cell, _ := excelize.CoordinatesToCellName(i+1, r+2)
			if err := f.SetCellValue(main, cell, v); err != nil {
				return nil, err
			}
		}
	}
	if _, err := f.NewSheet(sh); err != nil {
		return nil, err
	}
	if err := f.SetColWidth(sh, "A", "G", 18); err != nil {
		return nil, err
	}
	for i, h := range TemplateShareholderColumns {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(sh, cell, h); err != nil {
			return nil, err
		}
	}
	shRows := [][]any{
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "示例控股集团有限公司",
			0.85, 10200, "国有全资企业", "91110000MA01X0001A"},
		{"91110000MA01X0002B", "示例控股集团数字科技有限公司", "示例城市建设投资有限公司",
			0.15, 1800, "国有控股企业", "91110000MA01X0009Z"},
	}
	for r, row := range shRows {
		for i, v := range row {
			cell, _ := excelize.CoordinatesToCellName(i+1, r+2)
			if err := f.SetCellValue(sh, cell, v); err != nil {
				return nil, err
			}
		}
	}
	help := "填写说明"
	if _, err := f.NewSheet(help); err != nil {
		return nil, err
	}
	lines := []string{
		"台账导入模板 · 填写说明",
		"",
		"1. 「企业信息台账」每行一家企业：企业名称、统一社会信用代码必填，其余列尽量填写。",
		"2. 表头名称请保持与模板一致（常见别名如「公司名称」「注册地」也可识别，但推荐照抄模板）。",
		"3. 成立日期格式：2008-10-20 / 2008/10/20 / 2008年10月20日 均可。",
		"4. 注册资本万元、实收资本万元填数字（单位万元），币种列填「人民币」等。",
		"5. 「股东信息明细」每行一名出资人，可有多行：按企业统一社会信用代码与主表关联。",
		"6. 持股比例填小数（0.85 表示 85%）或百分数（85%）均可。",
		"7. 出资人为自然人时，出资人统一信用代码留空。",
		"8. 不需要的行可在「是否移除」列填「是」，导入时自动跳过。",
		"9. 上传入口：本工具「配置」页签 → 台账导入。数据仅存本机，绝不上传网络。",
	}
	for i, line := range lines {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetCellValue(help, cell, line); err != nil {
			return nil, err
		}
	}
	return f, nil
}
