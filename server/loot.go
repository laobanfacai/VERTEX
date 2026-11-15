package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// D1 凭证与战利品库 API（按任务共享，供横向移动/提权复用）。
//   GET    /api/tasks/{id}/loot            列出该任务的战利品
//   POST   /api/tasks/{id}/loot            新增一条（value 仅存脱敏预览）
//   DELETE /api/loot/{lid}                 删除一条
func (s *Server) taskLoot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			Kind, Label, Value, ScopeAsset, SourceFinding, Note string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "请求格式错误")
			return
		}
		if strings.TrimSpace(req.Label) == "" && strings.TrimSpace(req.Value) == "" {
			writeErr(w, 400, "至少需要 label 或 value")
			return
		}
		nid, err := s.m.pg.AddLoot(&db.LootItem{
			TaskID: id, Kind: req.Kind, Label: req.Label, ValuePreview: req.Value,
			ScopeAsset: req.ScopeAsset, SourceFinding: req.SourceFinding, Note: req.Note,
		})
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": nid})
		return
	}
	items, err := s.m.pg.ListLoot(id, atoiDefault(r.URL.Query().Get("limit"), 200))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) lootDelete(w http.ResponseWriter, r *http.Request) {
	lid, err := strconv.ParseInt(r.PathValue("lid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	if err := s.m.pg.DeleteLoot(lid); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
