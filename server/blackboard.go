package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// A2 共享黑板 + 资产认领锁 API（编排多路子任务协同）。
//   GET  /api/tasks/{id}/board              黑板条目 + 当前认领
//   POST /api/tasks/{id}/board              写一条黑板条目 {lane,key,value}
//   POST /api/tasks/{id}/claim              认领资产 {asset_key,by,note} → acquired 真/假
//   POST /api/claims/{cid}/release          释放/完成一个认领 {status}
func (s *Server) taskBoard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if r.Method == http.MethodPost {
		var req struct{ Lane, Key, Value string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "请求格式错误")
			return
		}
		if strings.TrimSpace(req.Key) == "" && strings.TrimSpace(req.Value) == "" {
			writeErr(w, 400, "至少需要 key 或 value")
			return
		}
		if _, err := s.m.pg.AddBoardEntry(&db.BoardEntry{TaskID: id, Lane: req.Lane, Key: req.Key, Value: req.Value}); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	entries, err := s.m.pg.ListBoard(id, atoiDefault(r.URL.Query().Get("limit"), 300))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	claims, err := s.m.pg.ListClaims(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"entries": entries, "claims": claims})
}

func (s *Server) taskClaim(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	var req struct{ AssetKey, By, Note string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if strings.TrimSpace(req.AssetKey) == "" {
		writeErr(w, 400, "缺少 asset_key")
		return
	}
	claim, acquired, err := s.m.pg.ClaimAsset(id, req.AssetKey, req.By, req.Note)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"acquired": acquired, "claim": claim})
}

func (s *Server) claimRelease(w http.ResponseWriter, r *http.Request) {
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	var req struct{ Status string }
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.m.pg.UpdateClaimStatus(cid, req.Status); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
