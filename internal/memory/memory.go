// Package memory 实现记忆系统（2027 开发计划 §2）：纠错记忆、企业事实
// 档案、组织惯例三层，本机 JSON 存储（原子写＋.bak 备份）。
//
// 定位：数据结构与读写层——P2 起草/核对界面"采纳修改"动作触发写入，
// 解析与渲染前查询应用；本阶段 CLI 不接入。
//
// 红线（计划 §8-5）：记忆积累的是真实企业信息——仅存本机、绝不入库/
// 上传/遥测；任何导出/同步功能默认关闭。
package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
)

// DefaultPath 记忆库默认路径：与设置同目录（chanquan-workbench 工作目录）。
func DefaultPath() string {
	return filepath.Join(config.Dir(), "memory.json")
}

// Correction 一条纠错记忆：某字段上的（模式 → 修正值）对，采纳次数即置信度。
// 典型：企业名残片→全名、信用代码易混字符修正、字段口径修正。
type Correction struct {
	Field    string `json:"field"`
	Pattern  string `json:"pattern"`
	Fixed    string `json:"fixed"`
	Count    int    `json:"count"`
	LastUsed string `json:"last_used"`
}

// CompanyFacts 企业事实档案：历次成功生成沉淀的企业要素，
// 作为台账滞后时的兜底数据源。
type CompanyFacts struct {
	Name        string `json:"name"`
	Uscc        string `json:"uscc,omitempty"`
	RegCapital  string `json:"reg_capital,omitempty"`
	PaidCapital string `json:"paid_capital,omitempty"`
	Level       string `json:"level,omitempty"`
	Relation    string `json:"relation,omitempty"`
	Category    string `json:"category,omitempty"`
	OrgForm     string `json:"org_form,omitempty"`
	RegPlace    string `json:"reg_place,omitempty"`
	Industries  string `json:"industries,omitempty"`
	Updated     string `json:"updated"`
}

// Convention 组织惯例：键值＋变更历史（依据文号更新、惯用语等）。
type Convention struct {
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	History []string `json:"history,omitempty"`
	Updated string   `json:"updated"`
}

const (
	version        = 1
	maxHistory     = 20   // 惯例历史上限
	maxCorrections = 5000 // 纠错记忆容量上限
	overflowKeeps  = 4000 // 超限裁剪后保留数（先进先出）
	maxCompanies   = 10000
)

// Feedback 一条用户主动提交的反馈（显式提交，绝非自动遥测）。
type Feedback struct {
	Time      string           `json:"time"`
	Text      string           `json:"text"`
	Stats     map[string]int64 `json:"stats,omitempty"`
	Delivered bool             `json:"delivered"`
}

// Store 是记忆库的内存表示。
type Store struct {
	Version      int                      `json:"version"`
	Corrections  []Correction             `json:"corrections"`
	Companies    map[string]*CompanyFacts `json:"companies"`
	Conventions  map[string]*Convention   `json:"conventions"`
	Stats        map[string]int64         `json:"stats"`
	StyleSamples []string                 `json:"style_samples"`
	Feedbacks    []Feedback               `json:"feedbacks"`
}

func newStore() *Store {
	return &Store{
		Version:      version,
		Corrections:  []Correction{},
		Companies:    map[string]*CompanyFacts{},
		Conventions:  map[string]*Convention{},
		Stats:        map[string]int64{},
		StyleSamples: []string{},
		Feedbacks:    []Feedback{},
	}
}

func now() string { return time.Now().Format(time.RFC3339) }

// Load 读取记忆库；文件缺失返回空库；损坏时把原文件改名保留并返回空库
// （不丢数据，也不让坏文件阻塞使用）。
func Load(path string) (*Store, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return newStore(), nil
		}
		return nil, err
	}
	var s Store
	if err := json.Unmarshal(data, &s); err != nil {
		keep := path + ".corrupt-" + time.Now().Format("20060102-150405")
		if rerr := os.Rename(path, keep); rerr == nil {
			fmt.Fprintf(os.Stderr, "[记忆] 原文件损坏，已移存为 %s，重建空记忆库。\n", keep)
		}
		return newStore(), nil
	}
	if s.Version == 0 {
		s.Version = version
	}
	if s.Corrections == nil {
		s.Corrections = []Correction{}
	}
	if s.Companies == nil {
		s.Companies = map[string]*CompanyFacts{}
	}
	if s.Conventions == nil {
		s.Conventions = map[string]*Convention{}
	}
	if s.Stats == nil {
		s.Stats = map[string]int64{}
	}
	if s.StyleSamples == nil {
		s.StyleSamples = []string{}
	}
	if s.Feedbacks == nil {
		s.Feedbacks = []Feedback{}
	}
	return &s, nil
}

// LoadDefault 从默认路径读取。
func LoadDefault() (*Store, error) { return Load(DefaultPath()) }

// Save 原子落盘：已有文件先备份为 .bak，临时文件写好后重命名到位。
func (s *Store) Save(path string) error {
	s.Version = version
	s.trim()
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
			return err
		}
	}
	tmp := path + ".tmp"
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveDefault 落盘到默认路径。
func (s *Store) SaveDefault() error { return s.Save(DefaultPath()) }

// trim 容量上限（防失控增长；越界裁最旧的纠错记录）。
func (s *Store) trim() {
	if len(s.Corrections) > maxCorrections {
		s.Corrections = s.Corrections[len(s.Corrections)-overflowKeeps:]
	}
	if len(s.Companies) > maxCompanies {
		s.Companies = map[string]*CompanyFacts{} // 极端情况清空档案，纠错记忆仍保留
	}
}

// ---- 纠错记忆 ----

// RecordCorrection 记录一次"采纳修改"：同 (field, pattern) 累计次数。
func (s *Store) RecordCorrection(field, pattern, fixed string) {
	if strings.TrimSpace(pattern) == "" || strings.TrimSpace(fixed) == "" ||
		pattern == fixed {
		return
	}
	for i := range s.Corrections {
		c := &s.Corrections[i]
		if c.Field == field && c.Pattern == pattern {
			c.Fixed = fixed
			c.Count++
			c.LastUsed = now()
			return
		}
	}
	s.Corrections = append(s.Corrections, Correction{
		Field: field, Pattern: pattern, Fixed: fixed, Count: 1, LastUsed: now(),
	})
}

// ApplyCorrection 精确匹配查询（P2 再扩展模糊模式匹配）。
func (s *Store) ApplyCorrection(field, value string) (string, bool) {
	for _, c := range s.Corrections {
		if c.Field == field && c.Pattern == value {
			return c.Fixed, true
		}
	}
	return "", false
}

// ---- 企业事实档案 ----

// UpsertCompany 按名称合并企业档案：仅补缺不覆盖（与台账补全同哲学）。
func (s *Store) UpsertCompany(f CompanyFacts) {
	if strings.TrimSpace(f.Name) == "" {
		return
	}
	old, ok := s.Companies[f.Name]
	if !ok {
		f.Updated = now()
		s.Companies[f.Name] = &f
		return
	}
	merge := func(dst *string, src string) {
		if *dst == "" && src != "" {
			*dst = src
		}
	}
	merge(&old.Uscc, f.Uscc)
	merge(&old.RegCapital, f.RegCapital)
	merge(&old.PaidCapital, f.PaidCapital)
	merge(&old.Level, f.Level)
	merge(&old.Relation, f.Relation)
	merge(&old.Category, f.Category)
	merge(&old.OrgForm, f.OrgForm)
	merge(&old.RegPlace, f.RegPlace)
	merge(&old.Industries, f.Industries)
	old.Updated = now()
}

// CompanyByName 查询企业档案。
func (s *Store) CompanyByName(name string) (*CompanyFacts, bool) {
	f, ok := s.Companies[name]
	return f, ok
}

// ---- 组织惯例 ----

// SetConvention 更新惯例（旧值入历史，历史上限 maxHistory）。
func (s *Store) SetConvention(key, value string) {
	if strings.TrimSpace(key) == "" {
		return
	}
	old, ok := s.Conventions[key]
	if !ok {
		s.Conventions[key] = &Convention{Key: key, Value: value, Updated: now()}
		return
	}
	if old.Value != "" && old.Value != value {
		old.History = append(old.History, old.Value)
		if len(old.History) > maxHistory {
			old.History = old.History[len(old.History)-maxHistory:]
		}
	}
	old.Value = value
	old.Updated = now()
}

// Convention 查询惯例值。
func (s *Store) Convention(key string) (string, bool) {
	c, ok := s.Conventions[key]
	if !ok {
		return "", false
	}
	return c.Value, true
}

// ---- 本机统计（反馈中心的数据源；仅本机累积，显式提交才外发）----

// RecordStat 事件计数 +1。
func (s *Store) RecordStat(key string) {
	s.Stats[key]++
}

// Stat 读取事件计数。
func (s *Store) Stat(key string) int64 { return s.Stats[key] }

// ---- 风格样本（单位历史文书片段，LLM 起草的 few-shot 素材）----

const (
	maxStyleSamples   = 20
	maxStyleSampleLen = 2500
	maxFeedbacks      = 50
)

// AddStyleSample 追加风格样本（去重、截断、容量上限）。
func (s *Store) AddStyleSample(text string) {
	t := strings.TrimSpace(text)
	if t == "" {
		return
	}
	r := []rune(t)
	if len(r) > maxStyleSampleLen {
		t = string(r[:maxStyleSampleLen])
	}
	for _, old := range s.StyleSamples {
		if old == t {
			return
		}
	}
	s.StyleSamples = append(s.StyleSamples, t)
	if len(s.StyleSamples) > maxStyleSamples {
		s.StyleSamples = s.StyleSamples[len(s.StyleSamples)-maxStyleSamples:]
	}
}

// ListStyleSamples 返回风格样本副本。
func (s *Store) ListStyleSamples() []string {
	return append([]string(nil), s.StyleSamples...)
}

// ClearStyleSamples 清空风格样本。
func (s *Store) ClearStyleSamples() { s.StyleSamples = []string{} }

// ---- 反馈中心 ----

// AddFeedback 本地留存一条反馈（是否送达由调用方决定）。
func (s *Store) AddFeedback(text string, stats map[string]int64, delivered bool) {
	t := strings.TrimSpace(text)
	if t == "" {
		return
	}
	r := []rune(t)
	if len(r) > 2000 {
		t = string(r[:2000])
	}
	s.Feedbacks = append(s.Feedbacks, Feedback{
		Time: now(), Text: t, Stats: stats, Delivered: delivered,
	})
	if len(s.Feedbacks) > maxFeedbacks {
		s.Feedbacks = s.Feedbacks[len(s.Feedbacks)-maxFeedbacks:]
	}
}
