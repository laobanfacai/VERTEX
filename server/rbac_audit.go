package server

import (
	"net/http"
	"strconv"
)

func (s *Server) rbacAudit(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, total, err := pg.ListAuditLogs(r.URL.Query().Get("category"), r.URL.Query().Get("actor"), r.URL.Query().Get("action"), r.URL.Query().Get("result"), limit, offset)
	if err != nil {
		writeErr(w, 500, "审计记录读取失败")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}
