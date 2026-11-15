package server

import (
	"net/http"
	"strings"
)

// 误报学习 API。
//   GET  /api/exploration/findings/{id}/fp-suggestion — 该漏洞是否命中历史误报签名
//   GET  /api/findings/fp-signatures                  — 已学习的误报签名列表
//   DELETE /api/findings/fp-signatures?signature=...   — 删除一条学习到的签名
//
// 学习写入发生在 findingUpdate 把状态置为 false_positive 时（见 findings_enrich.go
// 调用 recordFalsePositiveLearning）。此处只读/只删，永不自动改漏洞状态。

// findingFPSuggestion returns whether this live finding looks like a repeat of a
// previously dismissed false positive.
func (s *Server) findingFPSuggestion(w http.ResponseWriter, r *http.Request) {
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
	sugg, err := s.m.pg.SuggestFalsePositive(f.VulnClass, f.Name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sugg)
}

// findingFPSignatures lists the learned patterns for the knowledge/triage UI.
func (s *Server) findingFPSignatures(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		sig := strings.TrimSpace(r.URL.Query().Get("signature"))
		if sig == "" {
			writeErr(w, http.StatusBadRequest, "缺少 signature")
			return
		}
		if err := s.m.pg.ForgetFPSignature(sig); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	items, err := s.m.pg.ListFPSignatures(atoiDefault(r.URL.Query().Get("limit"), 200))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// recordFalsePositiveLearning is called from findingUpdate when an operator marks a
// finding false_positive, so the signature is learned for future triage. Best-effort:
// a learning failure never blocks the status change.
func (s *Server) recordFalsePositiveLearning(vulnclass, name, reason string) {
	if strings.TrimSpace(vulnclass) == "" && strings.TrimSpace(name) == "" {
		return
	}
	if err := s.m.pg.RecordFalsePositive(vulnclass, name, reason); err != nil {
		// non-fatal; keep triage flowing
		return
	}
}
