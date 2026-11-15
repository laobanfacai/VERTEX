package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// E2 范围硬防护 + D4 持久化/清理追踪 API。

// GET/POST /api/tasks/{id}/scope ; DELETE /api/scope/{sid}
func (s *Server) taskTargetScope(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if r.Method == http.MethodPost {
		var req struct{ Kind, Pattern, Note string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "请求格式错误")
			return
		}
		if strings.TrimSpace(req.Pattern) == "" {
			writeErr(w, 400, "缺少 pattern")
			return
		}
		nid, err := s.m.pg.AddScopeRule(&db.TargetScopeRule{TaskID: id, Kind: req.Kind, Pattern: req.Pattern, Note: req.Note})
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": nid})
		return
	}
	rules, err := s.m.pg.ListScopeRules(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"rules": rules})
}

func (s *Server) targetScopeDelete(w http.ResponseWriter, r *http.Request) {
	sid, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	if err := s.m.pg.DeleteScopeRule(sid); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// GET /api/tasks/{id}/scope/check?target=host
func (s *Server) taskTargetScopeCheck(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		writeErr(w, 400, "缺少 target")
		return
	}
	in, reason, err := s.m.pg.CheckScope(id, target)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"target": target, "in_scope": in, "reason": reason})
}

// GET/POST /api/tasks/{id}/persistence ; PATCH /api/persistence/{pid}
func (s *Server) taskPersistence(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if r.Method == http.MethodPost {
		var req struct{ Host, Kind, Location, Cleanup string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "请求格式错误")
			return
		}
		if strings.TrimSpace(req.Location) == "" && strings.TrimSpace(req.Host) == "" {
			writeErr(w, 400, "至少需要 host 或 location")
			return
		}
		nid, err := s.m.pg.AddPersistenceMark(&db.PersistenceMark{
			TaskID: id, Host: req.Host, Kind: req.Kind, Location: req.Location, Cleanup: req.Cleanup,
		})
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": nid})
		return
	}
	marks, err := s.m.pg.ListPersistenceMarks(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	active := 0
	for _, m := range marks {
		if m.Status == "active" {
			active++
		}
	}
	writeJSON(w, 200, map[string]any{"marks": marks, "active": active})
}

func (s *Server) persistenceMut(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	var req struct{ Status string }
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.m.pg.SetPersistenceStatus(pid, req.Status); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
