package server

import "net/http"

func (s *Server) vulnIntelStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.m.VulnIntelStatus())
}

func (s *Server) vulnIntelSync(w http.ResponseWriter, _ *http.Request) {
	if !s.m.SyncVulnIntelNow() {
		writeErr(w, http.StatusConflict, "漏洞情报同步已在运行或服务未初始化")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}
