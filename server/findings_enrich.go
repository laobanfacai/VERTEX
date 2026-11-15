package server

// Finding enrichment (漏洞管理深化): an AI-generated / human-edited structured
// overlay on a raw finding node, keyed by exploration node id. Shared by the
// findings page, the task-detail tab, and the report pipeline. The node payload
// (what agent tools see) is never mutated — enrichment is a management layer.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"wsartex/db"
	"wsartex/report"
)

// enrichmentDTO is the wire shape (report.Enrichment fields + status/source/severity).
type enrichmentDTO struct {
	NodeID       string              `json:"node_id"`
	Name         string              `json:"name"`
	Target       string              `json:"target"`
	Module       string              `json:"module"`
	Severity     string              `json:"severity"`
	Status       string              `json:"status"`
	CVSSScore    float64             `json:"cvss_score"`
	CVSSVector   string              `json:"cvss_vector"`
	CVSSMetrics  map[string]string   `json:"cvss_metrics"`
	Description  []string            `json:"description"`
	TestProcess  []map[string]string `json:"test_process"`
	RiskAnalysis []string            `json:"risk_analysis"`
	Remediation  []string            `json:"remediation"`
	Source       string              `json:"source"`
	UpdatedAt    string              `json:"updated_at,omitempty"`
}

func dtoFromEnrichment(e *db.FindingEnrichment) *enrichmentDTO {
	if e == nil {
		return nil
	}
	d := &enrichmentDTO{
		NodeID: i64s(e.NodeID), Name: e.Name, Target: e.Target, Module: e.Module,
		Severity: e.Severity, Status: e.Status, CVSSScore: e.CVSSScore, CVSSVector: e.CVSSVector,
		Source: e.Source, UpdatedAt: rfc3339(e.UpdatedAt),
	}
	_ = json.Unmarshal(e.CVSSMetrics, &d.CVSSMetrics)
	_ = json.Unmarshal(e.Description, &d.Description)
	_ = json.Unmarshal(e.TestProcess, &d.TestProcess)
	_ = json.Unmarshal(e.RiskAnalysis, &d.RiskAnalysis)
	_ = json.Unmarshal(e.Remediation, &d.Remediation)
	return d
}

// dbEnrichmentFromReport converts a report.Enrichment (AI output) into the DB row.
func dbEnrichmentFromReport(nodeID int64, r report.Enrichment) *db.FindingEnrichment {
	j := func(v any) json.RawMessage {
		b, _ := json.Marshal(v)
		return b
	}
	tp := make([]map[string]string, 0, len(r.TestProcess))
	for _, b := range r.TestProcess {
		tp = append(tp, map[string]string{"type": b.Type, "content": b.Content})
	}
	return &db.FindingEnrichment{
		NodeID: nodeID, Name: r.Title, Target: r.Target, Module: r.Module,
		CVSSScore: r.CVSSScore, CVSSVector: r.CVSSVector, Status: "open", Source: "ai",
		CVSSMetrics:  j(r.CVSSMetrics),
		Description:  j(r.Description),
		TestProcess:  j(tp),
		RiskAnalysis: j(r.RiskAnalysis),
		Remediation:  j(r.Remediation),
	}
}

// reportEnrichmentFromDB reconstructs a report.Enrichment from a stored row by
// composing the JSON the report type expects and unmarshaling it — avoids
// exporting the report package's internal block type.
func reportEnrichmentFromDB(e *db.FindingEnrichment) *report.Enrichment {
	if e == nil {
		return nil
	}
	mj := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	obj := map[string]json.RawMessage{
		"title": mj(e.Name), "target": mj(e.Target), "module": mj(e.Module),
		"cvss_score": mj(e.CVSSScore), "cvss_vector": mj(e.CVSSVector),
		"cvss_metrics":  rawOrRM(e.CVSSMetrics, "{}"),
		"description":   rawOrRM(e.Description, "[]"),
		"test_process":  rawOrRM(e.TestProcess, "[]"),
		"risk_analysis": rawOrRM(e.RiskAnalysis, "[]"),
		"remediation":   rawOrRM(e.Remediation, "[]"),
	}
	b, _ := json.Marshal(obj)
	var enr report.Enrichment
	_ = json.Unmarshal(b, &enr)
	return &enr
}

func rawOrRM(r json.RawMessage, def string) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage(def)
	}
	return r
}

func nodeIDFromPath(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) resolveFindingEnrichment(id int64) (*db.DBFinding, int64, error) {
	f, err := s.m.pg.GetFinding(id)
	if err != nil || f == nil {
		return f, 0, err
	}
	if f.NodeID == nil || *f.NodeID <= 0 {
		return f, 0, nil
	}
	return f, *f.NodeID, nil
}

// GET /api/findings/{id} — finding + enrichment (enrichment null when not analyzed).
func (s *Server) findingDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, 400, "无效的 finding id")
		return
	}
	f, nodeID, err := s.resolveFindingEnrichment(id)
	if err != nil || f == nil {
		writeErr(w, 404, "未找到漏洞")
		return
	}
	if nodeID <= 0 {
		writeErr(w, 409, "该漏洞没有可关联的探索节点")
		return
	}
	var enr *db.FindingEnrichment
	if nodeID > 0 {
		enr, _ = s.m.pg.GetFindingEnrichment(nodeID)
	}
	repro := s.findingReproduction(f)
	writeJSON(w, 200, map[string]any{"finding": findingFromDB(f, s.resolveAssetIDs(f.AssetIDs)), "enrichment": dtoFromEnrichment(enr), "reproduction": repro})
}

// GET /api/findings/{id}/updates — append-only discovery/evidence timeline.
func (s *Server) findingUpdates(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "无效的 finding id")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f == nil {
		writeErr(w, http.StatusNotFound, "未找到漏洞")
		return
	}
	updates, err := s.m.pg.ListFindingUpdates(id, 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": updates})
}

func (s *Server) findingMergeCandidates(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "无效的 finding id")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f == nil {
		writeErr(w, http.StatusNotFound, "未找到漏洞")
		return
	}
	items, err := s.m.pg.ListFindingMergeCandidates(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"finding": findingFromDB(item.Finding, s.resolveAssetIDs(item.Finding.AssetIDs)), "reason": item.Reason})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) mergeFindings(w http.ResponseWriter, r *http.Request) {
	targetID, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "无效的 finding id")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var req struct {
		SourceIDs []string `json:"source_finding_ids"`
		Reason    string   `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "请求正文过大")
		} else {
			writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		}
		return
	}
	if len(req.SourceIDs) == 0 || len(req.SourceIDs) > 20 {
		writeErr(w, http.StatusBadRequest, "请选择 1 至 20 条待合并记录")
		return
	}
	sourceIDs := make([]int64, 0, len(req.SourceIDs))
	for _, raw := range req.SourceIDs {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr != nil || parsed <= 0 {
			writeErr(w, http.StatusBadRequest, "source_finding_ids 包含无效 ID")
			return
		}
		sourceIDs = append(sourceIDs, parsed)
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Reason)) > 4000 {
		writeErr(w, http.StatusBadRequest, "合并说明最多 4000 字")
		return
	}
	target, err := s.m.pg.GetFinding(targetID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, "未找到目标漏洞")
		return
	}
	if target.TaskID == nil || *target.TaskID <= 0 {
		writeErr(w, http.StatusConflict, "没有所属任务的漏洞不能合并")
		return
	}
	merged, err := s.m.pg.MergeFindingsInto(r.Context(), *target.TaskID, targetID, sourceIDs, req.Reason)
	if err != nil {
		if errors.Is(err, db.ErrFindingNotFound) {
			writeErr(w, http.StatusNotFound, "目标漏洞已不存在")
			return
		}
		if errors.Is(err, db.ErrFindingMergeConflict) {
			writeErr(w, http.StatusConflict, err.Error())
		} else {
			writeErr(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, findingFromDB(merged, s.resolveAssetIDs(merged.AssetIDs)))
}

// resolveFindingTraffic resolves a finding's reproduction steps to real recorded
// traffic exchange ids AT RECORD TIME. It is the host-side callback wired into the
// worker's report_finding tool: when an agent records a finding, each step's verbatim
// request is matched against the traffic captured in THIS task's time window (start
// → now), in step order — so every step gets a jump-to-traffic link up front, with
// the full time/order context that view-time guessing lacks. Returns the reproduction
// with steps[].exchange_id filled where matched; unchanged on any failure.
func (s *Server) findingReproduction(f *db.DBFinding) any {
	if f == nil || f.TaskID == nil || f.NodeID == nil {
		return nil
	}
	t, ok := s.m.Task(strconv.FormatInt(*f.TaskID, 10))
	if !ok || t.Store == nil {
		return nil
	}
	node, err := t.Store.GetNode(*f.NodeID)
	if err != nil || node == nil {
		return nil
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(node.Payload, &payload) != nil || len(payload["reproduction"]) == 0 {
		return nil
	}
	var reproduction any
	if json.Unmarshal(payload["reproduction"], &reproduction) != nil {
		return nil
	}
	return reproduction
}

// POST /api/findings/{id}/enrich — run AI enrichment, persist, return it.
// clipUTF8 truncates s to at most n bytes, keeping it valid UTF-8.
func clipUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// findingSetupTraffic pulls the target's REAL account-registration / login / OTP /
// captcha request packets from recorded traffic (bounded), so the reproduction recipe's
// 前置条件 can spell out how to register a test account + log in with VERBATIM packets —
// the platform's edge over AI-reconstructed PoC (which errs). Empty when no traffic.
// enrichJob is the in-memory state of one async 「AI 分析」 run for a finding node.
type enrichJob struct {
	Status    string         `json:"status"` // analyzing | done | failed
	Error     string         `json:"error,omitempty"`
	StartedAt time.Time      `json:"started_at"`
	Result    *enrichmentDTO `json:"enrichment,omitempty"` // set when Status==done
}

// POST /api/findings/{id}/enrich — start (or re-attach to) async AI enrichment.
// Returns immediately with {status:"analyzing"}; the generation runs on s.ctx so a
// page switch / client disconnect can't abort it, and re-clicks dedup to the running
// job. Poll GET /api/findings/{id}/enrich/status for the result.
func (s *Server) findingEnrich(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, 400, "无效的 finding id")
		return
	}
	f, nodeID, err := s.resolveFindingEnrichment(id)
	if err != nil || f == nil {
		writeErr(w, 404, "未找到漏洞")
		return
	}
	if nodeID <= 0 {
		writeErr(w, 409, "该漏洞没有可关联的任务节点，无法生成结构化富化")
		return
	}
	company := strings.TrimSpace(r.URL.Query().Get("company"))
	locale := strings.TrimSpace(r.URL.Query().Get("locale")) // zh-CN (default) | zh-TW | en-US

	s.enrichMu.Lock()
	if j := s.enrichJobs[nodeID]; j != nil && j.Status == "analyzing" {
		snap := *j // already running — re-attach, don't start a second generation
		s.enrichMu.Unlock()
		writeJSON(w, 202, snap)
		return
	}
	job := &enrichJob{Status: "analyzing", StartedAt: time.Now()}
	s.enrichJobs[nodeID] = job
	snap := *job
	s.enrichMu.Unlock()

	go s.runEnrich(nodeID, f, locale, company)
	writeJSON(w, 202, snap)
}

// GET /api/findings/{id}/enrich/status — poll the async enrichment. Reports the
// live job if one exists; otherwise falls back to the persisted enrichment (so a
// return-to-page after completion shows the result even after job state is dropped).
func (s *Server) findingEnrichStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, 400, "无效的 finding id")
		return
	}
	f, nodeID, err := s.resolveFindingEnrichment(id)
	if err != nil || f == nil {
		writeErr(w, 404, "未找到漏洞")
		return
	}
	if nodeID <= 0 {
		writeErr(w, 409, "该漏洞没有可关联的探索节点")
		return
	}
	s.enrichMu.Lock()
	j := s.enrichJobs[nodeID]
	s.enrichMu.Unlock()
	if j != nil {
		writeJSON(w, 200, *j)
		return
	}
	// no live job → report persisted result (done) or idle
	if saved, _ := s.m.pg.GetFindingEnrichment(nodeID); saved != nil {
		writeJSON(w, 200, enrichJob{Status: "done", Result: dtoFromEnrichment(saved)})
		return
	}
	writeJSON(w, 200, enrichJob{Status: "idle"})
}

// runEnrich performs the actual AI enrichment on the server's background ctx and
// records the outcome in the job (and PG). It never touches the request lifecycle.
func (s *Server) runEnrich(id int64, f *db.DBFinding, locale, company string) {
	fail := func(msg string) {
		s.enrichMu.Lock()
		if j := s.enrichJobs[id]; j != nil {
			j.Status, j.Error = "failed", msg
		}
		s.enrichMu.Unlock()
	}
	defer func() {
		if rec := recover(); rec != nil {
			fail(fmt.Sprintf("AI 分析异常：%v", rec))
		}
	}()
	reproduction, _ := json.Marshal(s.findingReproduction(f))
	in := report.FindingInput{VulnClass: f.VulnClass, Severity: f.Severity, Summary: f.Summary, PoC: f.Evidence, CreatedAt: f.CreatedAt, Reproduction: reproduction}
	// Ground the AI PROSE (description/risk/remediation) in the finding's real work
	// transcript (the intent that yielded it), so enrichment reflects what actually
	// happened instead of expanding the one-line summary. Enrichment is prose-only
	// (test_process comes deterministically from the captured 复现过程 or raw PoC), so we
	// no longer pull SetupContext traffic to have the AI rebuild 前置条件.
	// 只喂"请求(全)+响应(截断)+小结"、去掉思考噪音——更小、更省、且带真实响应(更准)。
	in.Transcript = strings.TrimSpace(f.Summary + "\n" + f.Evidence)
	enr := report.EnrichFinding(s.ctx, s.m.pg, s.skillDir, locale, in, company)
	if strings.TrimSpace(enr.Title) == "" && len(enr.Description) == 0 {
		fail("AI 分析失败（未配置 LLM 或模型未返回内容，可能超时）")
		return
	}
	row := dbEnrichmentFromReport(id, enr)
	// keep any prior human status if this finding was already triaged
	if prev, _ := s.m.pg.GetFindingEnrichment(id); prev != nil && prev.Status != "" {
		row.Status = prev.Status
	}
	if err := s.m.pg.UpsertFindingEnrichment(row); err != nil {
		fail("保存失败: " + err.Error())
		return
	}
	saved, _ := s.m.pg.GetFindingEnrichment(id)
	s.enrichMu.Lock()
	if j := s.enrichJobs[id]; j != nil {
		j.Status, j.Result = "done", dtoFromEnrichment(saved)
	}
	s.enrichMu.Unlock()
}

// enrichmentHasProse reports whether an enrichment already carries AI-generated
// narrative (description / risk / remediation). A freshly-triaged row that only
// has name/target/severity/status set has none — that's what triggers 确认即富化.
func enrichmentHasProse(e *db.FindingEnrichment) bool {
	if e == nil {
		return false
	}
	nonEmptyArr := func(raw json.RawMessage) bool {
		s := strings.TrimSpace(string(raw))
		return s != "" && s != "[]" && s != "null"
	}
	return nonEmptyArr(e.Description) || nonEmptyArr(e.RiskAnalysis) || nonEmptyArr(e.Remediation)
}

// PUT /api/findings/{id} — patch human-editable fields (name/target/severity/status).
// 确认即富化（无感）：当状态被置为 confirmed 且该漏洞尚无富化正文时，直接在后台起一次
// AI 富化（复用 runEnrich / enrichJob 机制），前端用现成的 enrich/status 轮询无感衔接。
// 这样"人工确认"这一步就自带了报告所需的结构化正文，报告管理只收录已确认漏洞即全部可交付，
// 导出时不再依赖脆弱的临场大生成。
func (s *Server) findingUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := nodeIDFromPath(r)
	if !ok {
		writeErr(w, 400, "无效的 finding id")
		return
	}
	var body struct {
		Name     string `json:"name"`
		Target   string `json:"target"`
		Severity string `json:"severity"`
		Status   string `json:"status"`
		Locale   string `json:"locale"` // 自动富化用的报告语言（可选，前端传 i18n.language）
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	finding, nodeID, resolveErr := s.resolveFindingEnrichment(id)
	if resolveErr != nil || finding == nil || nodeID <= 0 {
		writeErr(w, 404, "未找到可编辑的漏洞节点")
		return
	}
	if err := s.m.pg.UpdateFindingEnrichmentFields(nodeID, strings.TrimSpace(body.Name),
		strings.TrimSpace(body.Target), strings.TrimSpace(body.Severity), strings.TrimSpace(body.Status)); err != nil {
		writeErr(w, 500, "保存失败: "+err.Error())
		return
	}
	saved, _ := s.m.pg.GetFindingEnrichment(nodeID)

	// 误报学习：操作者判为误报时，记下该类别+名称的签名，供后续同类漏洞复核提示。
	if strings.TrimSpace(body.Status) == db.FindingFalsePositive {
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = finding.Name
		}
		s.recordFalsePositiveLearning(finding.VulnClass, name, "")
	}

	enriching := false
	if strings.TrimSpace(body.Status) == "confirmed" && !enrichmentHasProse(saved) {
		if finding != nil {
			s.enrichMu.Lock()
			if j := s.enrichJobs[nodeID]; j == nil || j.Status != "analyzing" {
				s.enrichJobs[nodeID] = &enrichJob{Status: "analyzing", StartedAt: time.Now()}
				enriching = true
			}
			s.enrichMu.Unlock()
			if enriching {
				go s.runEnrich(nodeID, finding, strings.TrimSpace(body.Locale), "")
			}
		}
	}
	writeJSON(w, 200, map[string]any{"enrichment": dtoFromEnrichment(saved), "enriching": enriching})
}
