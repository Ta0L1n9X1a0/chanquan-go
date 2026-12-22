// Package ledger 读取官方台账 xlsx（企业名称/信用代码索引及整行字段）。
// 对应 Python 参照实现 ledger.py：第 2 行表头、第 3 行起数据，
// C 列（下标 2）为企业名称、A 列（下标 0）为信用代码。
package ledger

import (
	"strings"

	"github.com/xuri/excelize/v2"
)

// Index 是台账索引：by_name 名称→代码、by_code 代码→名称、
// rows_by_name 名称→整行字段（表头→值，供后续 autofill）；
// shareholders 企业键（信用代码优先，回退名称）→出资人列表（导入台账）。
type Index struct {
	ByName       map[string]string
	ByCode       map[string]string
	RowsByName   map[string]map[string]string
	Shareholders map[string][]Shareholder
	Order        []string // 企业名出现顺序（报告与遍历用）
	// RawRows 全部原始行（含重名行——质检需逐行，重名是待检问题）
	RawRows []map[string]string
	Count   int
}

// LoadIndex 打开台账 xlsx 并建立索引。
func LoadIndex(path string) (*Index, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(f.GetActiveSheetIndex())
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	idx := &Index{
		ByName:     map[string]string{},
		ByCode:     map[string]string{},
		RowsByName: map[string]map[string]string{},
	}
	if len(rows) < 2 {
		return idx, nil
	}
	var headers []string
	for _, c := range rows[1] {
		headers = append(headers, strings.TrimSpace(c))
	}
	for _, row := range rows[2:] {
		if len(row) < 3 || strings.TrimSpace(row[2]) == "" {
			continue
		}
		name := strings.TrimSpace(row[2])
		if name == "" {
			continue
		}
		code := ""
		if len(row) > 0 {
			code = strings.TrimSpace(row[0])
		}
		idx.Count++
		record := map[string]string{}
		for i, h := range headers {
			if h == "" {
				continue
			}
			if i < len(row) {
				record[h] = row[i]
			} else {
				record[h] = ""
			}
		}
		idx.RowsByName[name] = record
		idx.Order = append(idx.Order, name)
		idx.RawRows = append(idx.RawRows, record)
		if code != "" {
			idx.ByName[name] = code
			idx.ByCode[code] = name
		}
	}
	return idx, nil
}
