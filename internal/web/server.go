// Package web 是 P2 傻瓜式界面的本地 Web 服务：单二进制内嵌页面，
// 只监听 127.0.0.1，不引入任何外部依赖。
//
// 流程（转换模式）：上传下级来文 → 解析＋校验（问题卡片一键采纳）→
// 核对表单（可编辑，修正自动写入记忆）→ 生成 docx 下载。
// 起草模式（表单→Request→渲染）为下一步。
//
// 隐私红线：会话数据只存内存与系统临时目录，页面为通用模板，
// 不含任何真实企业数据。
package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ta0L1n9X1a0/chanquan-go/internal/autofill"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/checkup"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/config"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/extract"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/ledger"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/llm"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/mailer"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/memory"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/parse"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/pipeline"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/render"
	"github.com/Ta0L1n9X1a0/chanquan-go/internal/validate"
)

// Server 是本地界面服务。
type Server struct {
	cfg         *pipeline.EngineCfg
	settings    config.Settings
	mem         *memory.Store
	ledger      *ledger.Index
	profilePath string // 组织配置包落盘路径

	mu         sync.Mutex
	sessions   map[string]*session
	checkupRep string // 最近一次体检报告落盘路径

	genMu      sync.Mutex
	genHistory []GenRecord // 最近生成记录（本机内存，重启即清）
}

// GenRecord 一条生成记录（含产物路径，供重新下载）。
type GenRecord struct {
	Time  string   `json:"time"`
	Hop   string   `json:"hop"`
	Files []string `json:"files"`
	Dir   string   `json:"-"`
}

type session struct {
	id      string
	dir     string
	source  string
	ex      *extract.Extracted
	reqs    []*parse.Request
	issues  [][]validate.Issue
	outputs []string
	batch   []BatchItem
}

// BatchItem 是批量模式里一份来文的处理结果。
type BatchItem struct {
	Source   string   `json:"source"`
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Count    int      `json:"count,omitempty"`
	Outputs  []string `json:"outputs,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// NewServer 构建服务（cfg/settings 由调用方加载并应用覆盖；
// profilePath 为组织配置包落盘路径，向导保存时写入并热生效）。
func NewServer(cfg *pipeline.EngineCfg, settings config.Settings, mem *memory.Store,
	profilePath string) *Server {
	return &Server{
		cfg:         cfg,
		settings:    settings,
		mem:         mem,
		ledger:      pipeline.ResolveLedger(settings, ""),
		profilePath: profilePath,
		sessions:    map[string]*session{},
	}
}

// Handler 返回路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /api/upload", s.handleUpload)
	mux.HandleFunc("POST /api/apply-fix", s.handleApplyFix)
	mux.HandleFunc("POST /api/update-field", s.handleUpdateField)
	mux.HandleFunc("POST /api/generate", s.handleGenerate)
	mux.HandleFunc("GET /api/draft/autofill", s.handleDraftAutofill)
	mux.HandleFunc("POST /api/draft/generate", s.handleDraftGenerate)
	mux.HandleFunc("GET /download", s.handleDownload)
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/llm/config", s.handleLLMConfig)
	mux.HandleFunc("POST /api/llm/config", s.handleLLMConfig)
	mux.HandleFunc("POST /api/llm/review", s.handleLLMReview)
	mux.HandleFunc("POST /api/llm/draft-assist", s.handleLLMDraftAssist)
	mux.HandleFunc("GET /api/style", s.handleStyle)
	mux.HandleFunc("POST /api/style", s.handleStyle)
	mux.HandleFunc("DELETE /api/style", s.handleStyle)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("POST /api/feedback", s.handleFeedback)
	mux.HandleFunc("POST /api/config/save", s.handleConfigSave)
	mux.HandleFunc("GET /api/feedback-config", s.handleFeedbackConfig)
	mux.HandleFunc("POST /api/feedback-config", s.handleFeedbackConfig)
	mux.HandleFunc("GET /api/feedback-history", s.handleFeedbackHistory)
	mux.HandleFunc("POST /api/batch", s.handleBatch)
	mux.HandleFunc("GET /api/batch/zip", s.handleBatchZip)
	mux.HandleFunc("POST /api/ledger/import", s.handleLedgerImport)
	mux.HandleFunc("GET /api/ledger/imports", s.handleLedgerImports)
	mux.HandleFunc("POST /api/ledger/import/delete", s.handleLedgerImportDelete)
	mux.HandleFunc("GET /api/ledger/template", s.handleLedgerTemplate)
	mux.HandleFunc("GET /api/draft/names", s.handleDraftNames)
	mux.HandleFunc("GET /api/gen/history", s.handleGenHistory)
	mux.HandleFunc("GET /api/gen/download", s.handleGenDownload)
	mux.HandleFunc("GET /api/checkup/status", s.handleCheckupStatus)
	mux.HandleFunc("GET /api/conventions", s.handleConventions)
	mux.HandleFunc("POST /api/conventions", s.handleConventions)
	mux.HandleFunc("DELETE /api/conventions", s.handleConventions)
	mux.HandleFunc("POST /api/checkup/run", s.handleCheckupRun)
	mux.HandleFunc("GET /api/checkup/report", s.handleCheckupReport)
	return mux
}

// ---- 台账体检（产品二）----

// handleCheckupStatus 可体检的台账清单（合并索引 + 各份导入）。
func (s *Server) handleCheckupStatus(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		File      string `json:"file"`
		Original  string `json:"original"`
		Companies int    `json:"companies"`
	}
	var imports []item
	for _, p := range ledger.ImportedFiles(config.Dir()) {
		base := filepath.Base(p)
		it := item{File: base}
		if rest, ok := strings.CutPrefix(base, "导入-"); ok {
			if _, after, found := strings.Cut(rest, "-"); found {
				if _, after2, found2 := strings.Cut(after, "-"); found2 {
					it.Original = after2
				}
			}
		}
		if li, err := ledger.LoadIndexFlexible(p); err == nil {
			it.Companies = li.Count
		}
		imports = append(imports, it)
	}
	if imports == nil {
		imports = []item{}
	}
	total := 0
	if s.ledger != nil {
		total = s.ledger.Count
	}
	writeJSON(w, map[string]any{
		"imports": imports,
		"total":   total,
		"group":   s.cfg.GroupName,
		"year":    time.Now().Year(),
	})
}

// handleCheckupRun 执行体检：清洗→质检→统计→报告落盘。
func (s *Server) handleCheckupRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"` // 空=合并索引；否则指定导入文件
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	idx := s.ledger
	if body.File != "" {
		p := filepath.Join(ledger.ImportsDir(config.Dir()), filepath.Base(body.File))
		li, err := ledger.LoadIndexFlexible(p)
		if err != nil {
			writeErr(w, 400, "读取台账失败："+err.Error())
			return
		}
		idx = li
	}
	if idx == nil || idx.Count == 0 {
		writeErr(w, 400, "尚无可用台账：请先在「配置」页导入台账")
		return
	}
	cs := checkup.Clean(idx)
	issues, missing := checkup.Quality(cs, idx, s.cfg.GroupName)
	year := time.Now().Year()
	st := checkup.Compute(cs, s.cfg.GroupName, year)
	rep, err := checkup.BuildReport(cs, issues, missing, st, s.cfg.GroupName)
	if err != nil {
		writeErr(w, 500, "生成报告失败："+err.Error())
		return
	}
	dir, err := os.MkdirTemp("", "checkup-")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("台账体检报告-%s.xlsx", time.Now().Format("20060102")))
	if err := rep.SaveAs(path); err != nil {
		writeErr(w, 500, "保存报告失败："+err.Error())
		return
	}
	rep.Close()
	s.mu.Lock()
	s.checkupRep = path
	s.mu.Unlock()
	nErr, nWarn, nNote := 0, 0, 0
	for _, q := range issues {
		switch q.Level {
		case "错误":
			nErr++
		case "警告":
			nWarn++
		case "关注":
			nNote++
		}
	}
	writeJSON(w, map[string]any{
		"ok": true, "total": st.Total, "totalWithGroup": st.TotalWithGroup,
		"errors": nErr, "warnings": nWarn, "notes": nNote,
		"summary": st.Summary, "relation": st.Relation,
		"level": st.Level, "industries": st.Industries,
		"newEst": len(st.NewEst), "canceled": len(st.Canceled),
		"issues": issues,
	})
}

// handleCheckupReport 下载最近一次体检报告。
func (s *Server) handleCheckupReport(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	path := s.checkupRep
	s.mu.Unlock()
	if path == "" || !fileExists(path) {
		writeErr(w, 404, "尚无体检报告：请先执行体检")
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition",
		"attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(path)))
	_, _ = w.Write(data)
}

// batchOutputs 汇总批量结果里成功项的产物文件名。
func batchOutputs(results []BatchItem) []string {
	var out []string
	for _, it := range results {
		if it.OK {
			out = append(out, it.Outputs...)
		}
	}
	return out
}

// recordGen 追加一条生成记录（保留最近 50 条，仅本机内存，重启即清）。
func (s *Server) recordGen(hop, dir string, files []string) {
	if len(files) == 0 {
		return
	}
	s.genMu.Lock()
	defer s.genMu.Unlock()
	s.genHistory = append(s.genHistory, GenRecord{
		Time:  time.Now().Format("2006-01-02 15:04"),
		Hop:   hop,
		Files: files,
		Dir:   dir,
	})
	if len(s.genHistory) > 50 {
		s.genHistory = s.genHistory[len(s.genHistory)-50:]
	}
}

// handleGenHistory 最近生成记录（新→旧）。
func (s *Server) handleGenHistory(w http.ResponseWriter, _ *http.Request) {
	s.genMu.Lock()
	recs := append([]GenRecord(nil), s.genHistory...)
	s.genMu.Unlock()
	for i, j := 0, len(recs)-1; i < j; i, j = i+1, j-1 {
		recs[i], recs[j] = recs[j], recs[i]
	}
	if recs == nil {
		recs = []GenRecord{}
	}
	writeJSON(w, map[string]any{"history": recs})
}

// handleGenDownload 按记录索引重下载产物。
func (s *Server) handleGenDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	idx, err := strconv.Atoi(q.Get("i"))
	if err != nil || idx < 0 {
		writeErr(w, 400, "参数错误")
		return
	}
	file := q.Get("file")
	if file == "" || strings.Contains(file, "..") || strings.Contains(file, "/") {
		writeErr(w, 400, "文件名无效")
		return
	}
	s.genMu.Lock()
	recs := append([]GenRecord(nil), s.genHistory...)
	s.genMu.Unlock()
	if idx >= len(recs) {
		writeErr(w, 404, "记录已失效（服务重启后清空）")
		return
	}
	rec := recs[idx]
	found := false
	for _, f := range rec.Files {
		if f == file {
			found = true
		}
	}
	if !found {
		writeErr(w, 404, "该记录不含此文件")
		return
	}
	data, err := os.ReadFile(filepath.Join(rec.Dir, "out", file))
	if err != nil {
		writeErr(w, 404, "产物文件已不存在（临时目录已清理）")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition",
		"attachment; filename*=UTF-8''"+url.PathEscape(file))
	_, _ = w.Write(data)
}

// handleMeta 页面初始化需要的组织信息（无敏感数据：Token 只回有无）。
func (s *Server) handleMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"group":           s.cfg.GroupName,
		"submitTo":        s.cfg.SubmitTo,
		"role":            s.cfg.Role,
		"subOrg":          s.cfg.SubOrgName,
		"subContactName":  s.cfg.SubContactName,
		"subContactPhone": s.cfg.SubContactPhone,
		"contactName":     s.cfg.ContactName,
		"contactPhone":    s.cfg.ContactPhone,
		"split":           s.cfg.ShouldSplit(),
		"hasProfile":      s.profilePath != "" && fileExists(s.profilePath),
		"hasOcrToken":     s.settings.PaddleOCRToken != "",
	})
}

// reloadLedger 重建台账索引：官方路径 + 全部导入台账（后导入覆盖先导入）。
func (s *Server) reloadLedger() {
	s.ledger = pipeline.ResolveLedger(s.settings, "")
}

// handleLedgerImport 接收用户上传的自有台账 xlsx：落盘到导入目录并重建索引。
func (s *Server) handleLedgerImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "请以文件表单上传")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "缺少文件")
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(hdr.Filename), ".xlsx") {
		writeErr(w, 400, "请上传 .xlsx 文件（如为 .xls 请先用 Excel/WPS 另存为 .xlsx）")
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, 500, "读取文件失败："+err.Error())
		return
	}
	// 先试解析再落盘：格式不对立即反馈，不收垃圾
	probe, err := os.CreateTemp("", "ledger-probe-*.xlsx")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer os.Remove(probe.Name())
	if _, err := probe.Write(data); err != nil {
		probe.Close()
		writeErr(w, 500, err.Error())
		return
	}
	probe.Close()
	li, err := ledger.LoadIndexFlexible(probe.Name())
	if err != nil {
		writeErr(w, 400, "无法识别台账："+err.Error()+
			"（可先下载标准模板对照填写）")
		return
	}
	path, err := ledger.SaveImported(config.Dir(), hdr.Filename, data)
	if err != nil {
		writeErr(w, 500, "保存失败："+err.Error())
		return
	}
	s.reloadLedger()
	writeJSON(w, map[string]any{
		"ok":           true,
		"file":         filepath.Base(path),
		"companies":    li.Count,
		"shareholders": len(li.Shareholders),
	})
}

// handleLedgerImports 列出已导入台账及各自企业/出资人数量。
func (s *Server) handleLedgerImports(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		File         string `json:"file"`
		Original     string `json:"original"`
		Companies    int    `json:"companies"`
		Shareholders int    `json:"shareholders"`
	}
	var out []item
	for _, p := range ledger.ImportedFiles(config.Dir()) {
		base := filepath.Base(p)
		it := item{File: base}
		// 原文件名 = 去掉 导入-20261222-091754- 前缀
		if rest, ok := strings.CutPrefix(base, "导入-"); ok {
			if _, after, found := strings.Cut(rest, "-"); found {
				if _, after2, found2 := strings.Cut(after, "-"); found2 {
					it.Original = after2
				}
			}
		}
		if li, err := ledger.LoadIndexFlexible(p); err == nil {
			it.Companies = li.Count
			it.Shareholders = len(li.Shareholders)
		}
		out = append(out, it)
	}
	if out == nil {
		out = []item{}
	}
	writeJSON(w, map[string]any{"imports": out})
}

// handleLedgerImportDelete 删除一份导入台账并重建索引。
func (s *Server) handleLedgerImportDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.File == "" {
		writeErr(w, 400, "缺少 file")
		return
	}
	if err := ledger.DeleteImported(config.Dir(), filepath.Join(ledger.ImportsDir(config.Dir()), filepath.Base(body.File))); err != nil {
		writeErr(w, 500, "删除失败："+err.Error())
		return
	}
	s.reloadLedger()
	writeJSON(w, map[string]any{"ok": true})
}

// handleLedgerTemplate 生成并下载标准导入模板（示例数据为虚构企业）。
func (s *Server) handleLedgerTemplate(w http.ResponseWriter, _ *http.Request) {
	f, err := ledger.WriteTemplate()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition",
		"attachment; filename*=UTF-8''"+url.PathEscape("台账导入模板.xlsx"))
	if err := f.Write(w); err != nil {
		writeErr(w, 500, "生成模板失败："+err.Error())
	}
}

// handleConfigSave 组织配置向导保存：写 profile.json 并热生效；
// OCR Token 写入用户设置（0600，绝不回显）。
func (s *Server) handleConfigSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role            string `json:"role"`
		Group           string `json:"group"`
		SubmitTo        string `json:"submitTo"`
		ContactName     string `json:"contactName"`
		ContactPhone    string `json:"contactPhone"`
		SubOrg          string `json:"subOrg"`
		SubContactName  string `json:"subContactName"`
		SubContactPhone string `json:"subContactPhone"`
		Split           *bool  `json:"split"`
		OCRToken        string `json:"ocrToken"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if body.Role != "group" && body.Role != "sub" {
		body.Role = "group"
	}
	if strings.TrimSpace(body.Group) == "" {
		writeErr(w, 400, "集团名称必填")
		return
	}
	cfg := &pipeline.EngineCfg{
		Role:            body.Role,
		GroupName:       strings.TrimSpace(body.Group),
		SubmitTo:        strings.TrimSpace(body.SubmitTo),
		ContactName:     strings.TrimSpace(body.ContactName),
		ContactPhone:    strings.TrimSpace(body.ContactPhone),
		SubOrgName:      strings.TrimSpace(body.SubOrg),
		SubContactName:  strings.TrimSpace(body.SubContactName),
		SubContactPhone: strings.TrimSpace(body.SubContactPhone),
		SplitPerCompany: body.Split,
	}
	if s.profilePath == "" {
		writeErr(w, 500, "未配置 profile 路径")
		return
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.profilePath), 0o700); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := os.WriteFile(s.profilePath, data, 0o600); err != nil {
		writeErr(w, 500, "保存组织配置失败："+err.Error())
		return
	}
	if body.OCRToken != "" {
		s.settings.PaddleOCRToken = strings.TrimSpace(body.OCRToken)
		if err := config.SaveSettings(s.settings); err != nil {
			writeErr(w, 500, "保存 OCR 设置失败："+err.Error())
			return
		}
	}
	// 热生效（本地单用户工具，指针替换）
	s.cfg = cfg
	s.ledger = pipeline.ResolveLedger(s.settings, "")
	writeJSON(w, map[string]any{"ok": true, "hasProfile": true,
		"hasOcrToken": s.settings.PaddleOCRToken != ""})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}

func (s *Server) sessionByID(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

// ---- 上传与解析 ----

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeErr(w, 400, "上传解析失败："+err.Error())
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "缺少上传文件")
		return
	}
	defer file.Close()
	ocr := r.FormValue("ocr") == "true"
	forceKind := r.FormValue("kind")

	dir, err := os.MkdirTemp("", "cq_session_")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	src := filepath.Join(dir, filepath.Base(hdr.Filename))
	if err := saveUpload(file, src); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var ex *extract.Extracted
	if ocr {
		s.mem.RecordStat("ocr_calls")
		ex, err = pipeline.SmartExtract(src, s.settings)
	} else {
		ex, err = extract.Extract(src)
	}
	if err != nil {
		s.mem.RecordStat("convert_fail")
		writeErr(w, 422, err.Error())
		return
	}
	reqs, err := pipeline.PrepareRequests(ex, s.cfg, s.settings, forceKind, "")
	if err != nil {
		s.mem.RecordStat("convert_fail")
		_ = s.mem.SaveDefault()
		writeErr(w, 422, err.Error())
		return
	}
	s.mem.RecordStat("convert_ok")
	_ = s.mem.SaveDefault()
	issues := make([][]validate.Issue, len(reqs))
	for i, req := range reqs {
		issues[i] = validate.InspectRequest(req, s.ledger)
	}
	id := fmt.Sprintf("s%d", time.Now().UnixNano())
	sess := &session{id: id, dir: dir, source: src, ex: ex, reqs: reqs, issues: issues}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	s.recordGen("转换", sess.dir, sess.outputs)

	sourcePreview := strings.Join(ex.Paragraphs, "\n")
	if len(sourcePreview) > 20000 {
		sourcePreview = string([]rune(sourcePreview)[:20000]) + "……（已截断）"
	}
	writeJSON(w, map[string]any{
		"id":       id,
		"source":   sourcePreview,
		"requests": reqs,
		"issues":   issues,
	})
}

func saveUpload(src io.Reader, dst string) error {
	data, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}

// ---- 一键采纳 ----

func (s *Server) handleApplyFix(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string `json:"session"`
		Req     int    `json:"req"`
		Issue   int    `json:"issue"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	sess := s.sessionByID(body.Session)
	if sess == nil || body.Req < 0 || body.Req >= len(sess.reqs) ||
		body.Issue < 0 || body.Issue >= len(sess.issues[body.Req]) {
		writeErr(w, 404, "会话或问题不存在")
		return
	}
	iss := sess.issues[body.Req][body.Issue]
	s.mem.RecordStat("fix_applied")
	_ = s.mem.SaveDefault()
	if err := pipeline.ApplyIssue(sess.reqs[body.Req], iss, s.mem); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.mem.SaveDefault(); err != nil {
		writeErr(w, 500, "记忆保存失败："+err.Error())
		return
	}
	sess.issues[body.Req] = validate.InspectRequest(sess.reqs[body.Req], s.ledger)
	writeJSON(w, map[string]any{
		"request": sess.reqs[body.Req],
		"issues":  sess.issues[body.Req],
	})
}

// ---- 核对表单字段编辑（修正自动写入记忆）----

var editableFields = map[string]string{
	"name": "名称", "est": "成立日期", "reg_place": "注册地", "level": "级次",
	"relation": "关系", "reg_capital": "注册资本", "paid_capital": "实收资本",
	"uscc": "统一社会信用代码", "org_form": "组织形式", "category": "企业类别",
	"industries": "主要行业", "narration": "经济行为说明",
}

func (s *Server) handleUpdateField(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string `json:"session"`
		Req     int    `json:"req"`
		CI      int    `json:"ci"`
		Field   string `json:"field"`
		Value   string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if _, ok := editableFields[body.Field]; !ok {
		writeErr(w, 400, "字段不可编辑: "+body.Field)
		return
	}
	sess := s.sessionByID(body.Session)
	if sess == nil || body.Req < 0 || body.Req >= len(sess.reqs) ||
		body.CI < 0 || body.CI >= len(sess.reqs[body.Req].Companies) {
		writeErr(w, 404, "会话或企业不存在")
		return
	}
	company := &sess.reqs[body.Req].Companies[body.CI]
	old := getCompanyField(company, body.Field)
	if old == body.Value {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	setCompanyField(company, body.Field, body.Value)
	s.mem.RecordStat("field_edited")
	if s.mem != nil {
		s.mem.RecordCorrection(body.Field, old, body.Value)
		if err := s.mem.SaveDefault(); err != nil {
			writeErr(w, 500, "记忆保存失败："+err.Error())
			return
		}
	}
	sess.issues[body.Req] = validate.InspectRequest(sess.reqs[body.Req], s.ledger)
	writeJSON(w, map[string]any{
		"ok":      true,
		"request": sess.reqs[body.Req],
		"issues":  sess.issues[body.Req],
	})
}

func getCompanyField(c *parse.Company, field string) string {
	switch field {
	case "name":
		return c.Name
	case "est":
		return c.Est
	case "reg_place":
		return c.RegPlace
	case "level":
		return c.Level
	case "relation":
		return c.Relation
	case "reg_capital":
		return c.RegCapital
	case "paid_capital":
		return c.PaidCapital
	case "uscc":
		return c.Uscc
	case "org_form":
		return c.OrgForm
	case "category":
		return c.Category
	case "industries":
		return c.Industries
	case "narration":
		return c.Narration
	}
	return ""
}

func setCompanyField(c *parse.Company, field, value string) {
	switch field {
	case "name":
		c.Name = value
	case "est":
		c.Est = value
	case "reg_place":
		c.RegPlace = value
	case "level":
		c.Level = value
	case "relation":
		c.Relation = value
	case "reg_capital":
		c.RegCapital = value
	case "paid_capital":
		c.PaidCapital = value
	case "uscc":
		c.Uscc = value
	case "org_form":
		c.OrgForm = value
	case "category":
		c.Category = value
	case "industries":
		c.Industries = value
	case "narration":
		c.Narration = value
	}
}

// ---- 生成与下载 ----

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string `json:"session"`
		Date    string `json:"date"` // ISO：2026-12-21（可空=今天）
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	sess := s.sessionByID(body.Session)
	if sess == nil {
		writeErr(w, 404, "会话不存在")
		return
	}
	dateCN := isoToDateCN(body.Date)
	contact := s.cfg.GroupContact()
	outDir := filepath.Join(sess.dir, "out")
	var files []string
	for _, req := range sess.reqs {
		outPath, err := render.Generate(req, outDir, s.cfg.GroupName,
			s.cfg.SubmitTo, contact, dateCN)
		if err != nil {
			s.mem.RecordStat("docx_fail")
			writeErr(w, 500, "生成失败："+err.Error())
			return
		}
		files = append(files, filepath.Base(outPath))
	}
	s.mem.RecordStat("docx_generated")
	_ = s.mem.SaveDefault()
	// 成功生成即沉淀企业档案（记忆系统②）
	if s.mem != nil {
		for _, req := range sess.reqs {
			for i := range req.Companies {
				c := &req.Companies[i]
				s.mem.UpsertCompany(memory.CompanyFacts{
					Name: c.Name, Uscc: c.Uscc, RegCapital: c.RegCapital,
					PaidCapital: c.PaidCapital, Level: c.Level, Relation: c.Relation,
					Category: c.Category, OrgForm: c.OrgForm, RegPlace: c.RegPlace,
					Industries: c.Industries,
				})
			}
		}
		_ = s.mem.SaveDefault()
	}
	sess.outputs = files
	writeJSON(w, map[string]any{"session": body.Session, "files": files})
}

func isoToDateCN(iso string) string {
	if iso == "" {
		y, m, d := time.Now().Date()
		return fmt.Sprintf("%d年%d月%d日", y, int(m), d)
	}
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(iso)); err == nil {
		return fmt.Sprintf("%d年%d月%d日", t.Year(), int(t.Month()), t.Day())
	}
	return strings.TrimSpace(iso) // 已是中文格式
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionByID(r.URL.Query().Get("session"))
	name := filepath.Base(r.URL.Query().Get("file")) // 防目录穿越
	if sess == nil || name == "" || name == "." {
		writeErr(w, 404, "会话或文件不存在")
		return
	}
	found := false
	for _, f := range sess.outputs {
		if f == name {
			found = true
			break
		}
	}
	if !found {
		writeErr(w, 404, "文件未生成")
		return
	}
	data, err := os.ReadFile(filepath.Join(sess.dir, "out", name))
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	w.Header().Set("Content-Type",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", contentDisposition(name))
	_, _ = w.Write(data)
}

// contentDisposition 构造附件下载头：中文文件名按 RFC 5987 编码为
// filename*=UTF-8”…（下载对话框据此显示真实文件名，不再叫 download.docx）。
func contentDisposition(name string) string {
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}

// ---- 起草模式：表单 → Request → 任一跳渲染 ----

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// handleDraftNames 起草页企业名称联想预加载：台账＋记忆全部企业名（排序去重）。
func (s *Server) handleDraftNames(w http.ResponseWriter, _ *http.Request) {
	set := map[string]bool{}
	if s.ledger != nil {
		for name := range s.ledger.RowsByName {
			set[name] = true
		}
	}
	if s.mem != nil {
		for name := range s.mem.Companies {
			set[name] = true
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	writeJSON(w, map[string]any{"names": names})
}

// handleDraftAutofill 按名称从记忆/台账带出企业要素（起草表单的"一键带出"）。
func (s *Server) handleDraftAutofill(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeErr(w, 400, "缺少 name")
		return
	}
	resp := map[string]any{"found": false, "source": "", "suggestions": []string{}}
	// 记忆优先、台账补缺：两层合并，越用越准
	facts := map[string]string{}
	source := ""
	if s.mem != nil {
		if f, ok := s.mem.CompanyByName(name); ok {
			data, _ := json.Marshal(f)
			_ = json.Unmarshal(data, &facts)
			source = "记忆档案"
		}
	}
	if s.ledger != nil {
		if row, ok := s.ledger.RowsByName[name]; ok {
			lf := autofill.FactsFromLedgerRow(row)
			for k, v := range lf {
				if facts[k] == "" {
					facts[k] = v
					if source == "" {
						source = "台账"
					} else {
						source = "记忆＋台账"
					}
				}
			}
		}
	}
	if len(facts) > 0 {
		resp["found"] = true
		resp["source"] = source
		facts["name"] = name
		resp["facts"] = facts
	}
	var suggest []string
	if s.ledger != nil {
		for n := range s.ledger.RowsByName {
			if strings.HasPrefix(n, name) {
				suggest = append(suggest, n)
			}
		}
	}
	if s.mem != nil {
		for n := range s.mem.Companies {
			if strings.HasPrefix(n, name) && !containsStr(suggest, n) {
				suggest = append(suggest, n)
			}
		}
	}
	sort.Strings(suggest)
	if len(suggest) > 8 {
		suggest = suggest[:8]
	}
	// 出资人表候选（来自导入台账的股东明细）：cells 与界面出资人行一一对应
	//（序号/名称/信用代码/类别/实缴/认缴/比例），出资金额口径为认缴，实缴留空
	if s.ledger != nil {
		var investors [][]string
		for _, sh := range s.ledger.ShareholdersFor(name) {
			investors = append(investors, []string{"", sh.Name, sh.Code, sh.Kind, "", sh.Paid, sh.Ratio})
		}
		if len(investors) > 0 {
			resp["investors"] = investors
		}
	}
	resp["suggestions"] = suggest
	writeJSON(w, resp)
}

type draftRow struct {
	Cells []string `json:"cells"`
}

type draftBody struct {
	Hop     string `json:"hop"`    // "sub" | "group"
	Kind    string `json:"kind"`   // 占有|变动|注销
	Date    string `json:"date"`   // ISO
	Sender  string `json:"sender"` // 发文单位名称（sub 跳由用户填写）
	Basis   string `json:"basis"`  // 依据句（不含末尾逗号）
	Contact struct {
		Name  string `json:"name"`
		Phone string `json:"phone"`
	} `json:"contact"`
	Company   map[string]string `json:"company"`
	Investors []draftRow        `json:"investors"`
}

// handleDraftGenerate 表单 → Request → 渲染落盘（起草模式主流程）。
func (s *Server) handleDraftGenerate(w http.ResponseWriter, r *http.Request) {
	var body draftBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if _, ok := parse.TypePhrase[body.Kind]; !ok {
		writeErr(w, 400, "登记类型无效："+body.Kind)
		return
	}
	name := strings.TrimSpace(body.Company["name"])
	if name == "" {
		writeErr(w, 400, "企业名称必填")
		return
	}
	basis := strings.TrimSpace(body.Basis)
	if basis != "" && !strings.HasSuffix(basis, "，") && !strings.HasSuffix(basis, ",") {
		basis += "，"
	}
	company := parse.Company{
		Name: name, Basis: basis,
		Est: body.Company["est"], RegPlace: body.Company["reg_place"],
		Level: body.Company["level"], Relation: body.Company["relation"],
		RegCapital: body.Company["reg_capital"], PaidCapital: body.Company["paid_capital"],
		Uscc: body.Company["uscc"], OrgForm: body.Company["org_form"],
		Category: body.Company["category"], Industries: body.Company["industries"],
		Narration: body.Company["narration"],
	}
	var investors [][]string
	for _, row := range body.Investors {
		cells := make([]string, 7)
		copy(cells, row.Cells)
		investors = append(investors, cells)
	}
	req := &parse.Request{
		Kind:      body.Kind,
		Companies: []parse.Company{company},
	}
	req.Companies[0].Investors = investors
	if s.mem != nil {
		s.mem.UpsertCompany(memory.CompanyFacts{
			Name: company.Name, Uscc: company.Uscc, RegCapital: company.RegCapital,
			PaidCapital: company.PaidCapital, Level: company.Level,
			Relation: company.Relation, Category: company.Category,
			OrgForm: company.OrgForm, RegPlace: company.RegPlace,
			Industries: company.Industries,
		})
		_ = s.mem.SaveDefault()
	}
	contact := ""
	if body.Contact.Name != "" {
		contact = "（联系人：" + body.Contact.Name + "；联系电话：" + body.Contact.Phone + "）"
	}
	dateCN := isoToDateCN(body.Date)
	dir, err := os.MkdirTemp("", "cq_draft_")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	outDir := filepath.Join(dir, "out") // 与下载处理器约定一致
	var files []string
	switch body.Hop {
	case "group":
		out, err := render.Generate(req, outDir, s.cfg.GroupName, s.cfg.SubmitTo, contact, dateCN)
		if err != nil {
			writeErr(w, 500, "生成失败："+err.Error())
			return
		}
		files = append(files, filepath.Base(out))
	case "sub":
		sender := strings.TrimSpace(body.Sender)
		if sender == "" {
			writeErr(w, 400, "二级版需填写发文单位名称")
			return
		}
		out, err := render.GenerateSub(req, outDir, sender, s.cfg.GroupName, contact, dateCN)
		if err != nil {
			writeErr(w, 500, "生成失败："+err.Error())
			return
		}
		files = append(files, filepath.Base(out))
	default:
		writeErr(w, 400, "链条跳无效："+body.Hop)
		return
	}
	id := fmt.Sprintf("d%d", time.Now().UnixNano())
	sess := &session{id: id, dir: dir, reqs: []*parse.Request{req}, outputs: files}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	s.recordGen("起草", sess.dir, sess.outputs)
	writeJSON(w, map[string]any{"session": id, "files": files, "warnings": req.Warnings})
}

func hostOr(v, def string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ---- 批量模式 ----

// handleBatch 多文件一次提交：逐份 解析→核对数据→生成（单份失败不影响其余）。
func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, 400, "上传解析失败："+err.Error())
		return
	}
	form := r.MultipartForm
	files := form.File["files"]
	if len(files) == 0 {
		writeErr(w, 400, "未选择文件")
		return
	}
	ocr := r.FormValue("ocr") == "true"
	forceKind := r.FormValue("kind")
	dateCN := isoToDateCN(r.FormValue("date"))
	contact := s.cfg.GroupContact()

	dir, err := os.MkdirTemp("", "cq_batch_")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	id := fmt.Sprintf("b%d", time.Now().UnixNano())
	sess := &session{id: id, dir: dir}
	var results []BatchItem
	for _, hdr := range files {
		item := BatchItem{Source: filepath.Base(hdr.Filename)}
		src := filepath.Join(dir, item.Source)
		fh, err := hdr.Open()
		if err == nil {
			err = saveUpload(fh, src)
			fh.Close()
		}
		if err == nil {
			var ex *extract.Extracted
			if ocr {
				ex, err = pipeline.SmartExtract(src, s.settings)
			} else {
				ex, err = extract.Extract(src)
			}
			if err == nil {
				var reqs []*parse.Request
				reqs, err = pipeline.PrepareRequests(ex, s.cfg, s.settings, forceKind, "")
				if err == nil {
					for _, req := range reqs {
						outPath, gerr := render.Generate(req, filepath.Join(dir, "out"),
							s.cfg.GroupName, s.cfg.SubmitTo, contact, dateCN)
						if gerr != nil {
							if item.Error == "" {
								item.Error = gerr.Error()
							}
							continue
						}
						item.Outputs = append(item.Outputs, filepath.Base(outPath))
						if item.Kind == "" {
							item.Kind = req.Kind
							item.Count = len(req.Companies)
						}
						if s.mem != nil {
							for i := range req.Companies {
								c := &req.Companies[i]
								s.mem.UpsertCompany(memory.CompanyFacts{
									Name: c.Name, Uscc: c.Uscc, RegCapital: c.RegCapital,
									PaidCapital: c.PaidCapital, Level: c.Level,
									Relation: c.Relation, Category: c.Category,
									OrgForm: c.OrgForm, RegPlace: c.RegPlace,
									Industries: c.Industries,
								})
							}
						}
					}
					item.OK = item.Error == "" && len(item.Outputs) > 0
					item.Warnings = reqs[0].Warnings
				}
			}
		}
		if err != nil && item.Error == "" {
			item.Error = err.Error()
		}
		results = append(results, item)
		sess.outputs = append(sess.outputs, item.Outputs...)
	}
	if s.mem != nil {
		_ = s.mem.SaveDefault()
	}
	sess.batch = results
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	okCount := 0
	for _, it := range results {
		if it.OK {
			okCount++
		}
	}
	writeJSON(w, map[string]any{
		"id": id, "results": results, "total": len(results), "ok": okCount,
	})
}

// handleBatchZip 把批量会话的全部产物打包为 zip 下载。
func (s *Server) handleBatchZip(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionByID(r.URL.Query().Get("session"))
	if sess == nil || len(sess.outputs) == 0 {
		writeErr(w, 404, "会话不存在或无产物")
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range sess.outputs {
		data, err := os.ReadFile(filepath.Join(sess.dir, "out", name))
		if err != nil {
			continue
		}
		f, err := zw.Create(name)
		if err != nil {
			continue
		}
		_, _ = f.Write(data)
	}
	_ = zw.Close()
	w.Header().Set("Content-Type", "application/zip")
	stamp := time.Now().Format("20060102-150405")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"batch-%s.zip\"", stamp))
	_, _ = w.Write(buf.Bytes())
}

// ---- LLM（DeepSeek/OpenAI 兼容）----

func (s *Server) llmClient() (*llm.Client, error) {
	return llm.NewClient(llm.Config{
		BaseURL: s.settings.LLMBaseURL,
		Key:     s.settings.LLMKey,
		Model:   s.settings.LLMModel,
	})
}

// handleLLMConfig 查看/保存大模型设置（Key 只写不读）。
func (s *Server) handleLLMConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{
			"baseURL":     s.settings.LLMBaseURL,
			"model":       s.settings.LLMModel,
			"hasKey":      s.settings.LLMKey != "",
			"feedbackURL": s.settings.FeedbackURL,
		})
		return
	}
	var body struct {
		BaseURL string `json:"baseURL"`
		Key     string `json:"key"`
		Model   string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(body.BaseURL) != "" {
		s.settings.LLMBaseURL = strings.TrimSpace(body.BaseURL)
	}
	if strings.TrimSpace(body.Model) != "" {
		s.settings.LLMModel = strings.TrimSpace(body.Model)
	}
	if strings.TrimSpace(body.Key) != "" {
		s.settings.LLMKey = strings.TrimSpace(body.Key)
	}
	if err := config.SaveSettings(s.settings); err != nil {
		writeErr(w, 500, "保存失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "hasKey": s.settings.LLMKey != ""})
}

// handleFeedbackConfig 查看/保存反馈收取配置（地址＋格式＋SMTP 发件信息）。
func (s *Server) handleFeedbackConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{
			"url":      s.settings.FeedbackURL,
			"format":   s.settings.FeedbackFormat,
			"smtpHost": s.settings.SMTPHost,
			"smtpUser": s.settings.SMTPUser,
			"hasPass":  s.settings.SMTPPass != "",
		})
		return
	}
	var body struct {
		URL      string `json:"url"`
		Format   string `json:"format"`
		SMTPHost string `json:"smtpHost"`
		SMTPUser string `json:"smtpUser"`
		SMTPPass string `json:"smtpPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.settings.FeedbackURL = strings.TrimSpace(body.URL)
	s.settings.FeedbackFormat = body.Format
	if strings.TrimSpace(body.SMTPHost) != "" {
		s.settings.SMTPHost = strings.TrimSpace(body.SMTPHost)
	}
	if strings.TrimSpace(body.SMTPUser) != "" {
		s.settings.SMTPUser = strings.TrimSpace(body.SMTPUser)
	}
	if strings.TrimSpace(body.SMTPPass) != "" {
		s.settings.SMTPPass = strings.TrimSpace(body.SMTPPass)
	}
	if err := config.SaveSettings(s.settings); err != nil {
		writeErr(w, 500, "保存失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// feedbackPayload 按格式包装反馈（json=自建接口；feishu/wecom=群机器人文本）。
func feedbackPayload(format, text string, stats map[string]int64) []byte {
	var lines []string
	lines = append(lines, "【产权请示工具反馈】")
	lines = append(lines, "时间："+time.Now().Format("2006-01-02 15:04:05"))
	lines = append(lines, "内容："+text)
	if len(stats) > 0 {
		var keys []string
		for k := range stats {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var pairs []string
		for _, k := range keys {
			pairs = append(pairs, k+"="+fmt.Sprint(stats[k]))
		}
		lines = append(lines, "统计："+strings.Join(pairs, "，"))
	}
	text2 := strings.Join(lines, "\n")
	switch format {
	case "feishu":
		b, _ := json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": text2},
		})
		return b
	case "wecom":
		b, _ := json.Marshal(map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": text2},
		})
		return b
	default:
		b, _ := json.Marshal(map[string]any{
			"time":  time.Now().Format(time.RFC3339),
			"text":  text,
			"stats": stats,
		})
		return b
	}
}

// handleFeedbackHistory 本机留存的历史反馈（供反馈中心展示）。
func (s *Server) handleFeedbackHistory(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"history": s.mem.Feedbacks})
}

// handleLLMReview 全文校对：L1 脱敏（默认）/L2 全文；返回建议卡片。
func (s *Server) handleLLMReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text     string   `json:"text"`
		Mode     string   `json:"mode"` // "L1"(默认) | "L2"
		OrgNames []string `json:"orgNames"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.mem.RecordStat("llm_calls")
	client, err := s.llmClient()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	mode := body.Mode
	if mode != "L2" {
		mode = "L1"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()
	issues, err := llm.Review(ctx, client, body.Text, body.OrgNames, mode, s.mem.ListStyleSamples())
	if err != nil {
		writeErr(w, 502, "校对失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"issues": issues, "mode": mode})
}

// handleLLMDraftAssist 起草助手：批文/决议原文 → 说明段草稿（显式全文送审）。
func (s *Server) handleLLMDraftAssist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source  string            `json:"source"`
		Kind    string            `json:"kind"`
		Company map[string]string `json:"company"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.mem.RecordStat("llm_calls")
	client, err := s.llmClient()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()
	draft, err := llm.DraftNarration(ctx, client, body.Source, body.Kind,
		body.Company["name"], body.Company, s.mem.ListStyleSamples(), s.orgContextLines())
	if err != nil {
		writeErr(w, 502, "起草失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"draft": draft})
}

// orgContextLines 组织口径与惯例注入（润色层：确定性信息优先，AI 只措辞）。
func (s *Server) orgContextLines() []string {
	var lines []string
	if s.cfg.Role == "sub" {
		lines = append(lines, "发文口径：以本公司（二级单位）名义行文，主送集团")
	} else {
		lines = append(lines, "发文口径：以本集团名义行文")
	}
	if s.cfg.GroupName != "" {
		lines = append(lines, "集团名称（抬头与称谓用全称）："+s.cfg.GroupName)
	}
	if s.cfg.SubmitTo != "" {
		lines = append(lines, "主送机关："+s.cfg.SubmitTo)
	}
	if s.mem != nil {
		var keys []string
		for k := range s.mem.Conventions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if v := s.mem.Conventions[k]; v != nil && v.Value != "" {
				lines = append(lines, "惯例「"+k+"」："+v.Value)
			}
		}
	}
	return lines
}

// handleConventions 组织惯例维护（供 AI 措辞参考）。
func (s *Server) handleConventions(w http.ResponseWriter, r *http.Request) {
	if s.mem == nil {
		writeErr(w, 500, "记忆系统未启用")
		return
	}
	switch r.Method {
	case http.MethodGet:
		out := []map[string]string{}
		var keys []string
		for k := range s.mem.Conventions {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if v := s.mem.Conventions[k]; v != nil && v.Value != "" {
				out = append(out, map[string]string{"key": k, "value": v.Value})
			}
		}
		writeJSON(w, map[string]any{"conventions": out})
	case http.MethodPost:
		var body struct{ Key, Value string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
			strings.TrimSpace(body.Key) == "" {
			writeErr(w, 400, "缺少惯例名称")
			return
		}
		s.mem.SetConvention(strings.TrimSpace(body.Key), strings.TrimSpace(body.Value))
		_ = s.mem.SaveDefault()
		writeJSON(w, map[string]any{"ok": true})
	case http.MethodDelete:
		var body struct{ Key string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
			writeErr(w, 400, "缺少惯例名称")
			return
		}
		s.mem.SetConvention(body.Key, "")
		_ = s.mem.SaveDefault()
		writeJSON(w, map[string]any{"ok": true})
	}
}

// ---- 风格样本 ----

func (s *Server) handleStyle(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"samples": s.mem.ListStyleSamples()})
	case http.MethodPost:
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		s.mem.AddStyleSample(body.Text)
		if err := s.mem.SaveDefault(); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "samples": s.mem.ListStyleSamples()})
	case http.MethodDelete:
		s.mem.ClearStyleSamples()
		_ = s.mem.SaveDefault()
		writeJSON(w, map[string]any{"ok": true})
	default:
		writeErr(w, 405, "方法不支持")
	}
}

// ---- 统计与反馈中心 ----

func (s *Server) handleStats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"stats": s.mem.Stats})
}

// handleFeedback 反馈中心：显式提交（非遥测）。配置了接收地址则尝试上传，
// 无论是否送达都本机留存；未配置时提示复制到剪贴板。
func (s *Server) handleFeedback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text         string `json:"text"`
		IncludeStats bool   `json:"includeStats"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	stats := map[string]int64{}
	if body.IncludeStats {
		for k, v := range s.mem.Stats {
			stats[k] = v
		}
	}
	if s.settings.FeedbackFormat == "email" ||
		(s.settings.FeedbackFormat != "email" && strings.TrimSpace(s.settings.FeedbackURL) == "") {
		// 邮件路径：零配置——发件/收件均为构建期注入的作者邮箱
		//（scripts/build_windows.sh 从 gitignored 的 build_credentials.env 注入）。
		// 非邮件格式但未填 Webhook 地址时也回退到邮件，避免反馈静默丢失。
		from, pass, to := mailer.BuildCreds()
		if from == "" || pass == "" || to == "" {
			writeJSON(w, map[string]any{
				"delivered": false,
				"hint":      "开发者未启用邮件反馈，反馈已复制到剪贴板",
			})
			s.mem.AddFeedback(body.Text, stats, false)
			_ = s.mem.SaveDefault()
			return
		}
		subject := "【产权请示工具反馈】"
		bodyText := body.Text
		if len(stats) > 0 {
			var pairs []string
			for k, v := range stats {
				pairs = append(pairs, k+"="+fmt.Sprint(v))
			}
			sort.Strings(pairs)
			bodyText += "\n\n统计：" + strings.Join(pairs, "，")
		}
		err := mailer.Send(mailer.Config{
			Host: hostOr(s.settings.SMTPHost, "smtp.qq.com:465"),
			User: from,
			Pass: pass,
			To:   to,
		}, subject, bodyText)
		if err != nil {
			writeErr(w, 502, "邮件发送失败："+err.Error())
			return
		}
		s.mem.AddFeedback(body.Text, stats, true)
		_ = s.mem.SaveDefault()
		writeJSON(w, map[string]any{"delivered": true})
		return
	}
	payload := feedbackPayload(s.settings.FeedbackFormat, body.Text, stats)
	delivered := false
	if url := strings.TrimSpace(s.settings.FeedbackURL); url != "" {
		client := &http.Client{Timeout: 30 * time.Second}
		if resp, err := client.Post(url, "application/json",
			bytes.NewReader(payload)); err == nil {
			_ = resp.Body.Close()
			delivered = resp.StatusCode >= 200 && resp.StatusCode < 300
		}
	}
	s.mem.AddFeedback(body.Text, stats, delivered)
	_ = s.mem.SaveDefault()
	writeJSON(w, map[string]any{"delivered": delivered})
}
