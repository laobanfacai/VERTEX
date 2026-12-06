package server

// C2 子系统的 HTTP 接口:被控端回连面(注册/取指令/回传结果)+ 平台侧管理面。
//
// 两组路径,权限模型不同:
//   - /c2/*  被控端面。无需 JWT(被控端不是平台用户),靠 client_id + key 校验。
//     注册端点只回 key 一次,之后每次请求都要带 key。
//   - /api/c2/*  平台管理面。需要 JWT + admin(与其它 /api/* 一致)。
//
// 被控端协议(极简,便于自己写 implant):
//   POST /c2/register          {os,arch,host,user}         → {client_id, key, poll_seconds}
//   POST /c2/poll              {client_id, key}              → {tasks:[{id,command,args,timeout_sec}]}
//   POST /c2/result            {client_id, key, task_id, result, exit_code, error}
//   POST /c2/heartbeat         {client_id, key}
//
// 诚实语义:poll 返回空数组就是「没有指令」,平台不会伪造任务;result 回传后
// 任务状态变 succeeded/failed,重复回传幂等。

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"wsartex/c2"
)

// c2StaleAfter 是多久没心跳算 stale。
const c2StaleAfter = 2 * time.Minute

// c2DeadAfter 是多久没心跳算 dead(不再投递指令)。
const c2DeadAfter = 10 * time.Minute

// c2Register 是被控端注册端点。
func (s *Server) c2Register(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	var req struct {
		OS   string `json:"os"`
		Arch string `json:"arch"`
		Host string `json:"host"`
		User string `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	c, key, err := s.c2mgr.Register(c2.Options{OS: req.OS, Arch: req.Arch, Host: req.Host, User: req.User})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":    c.ID,
		"key":          key,
		"poll_seconds": c2.DefaultPollSeconds,
	})
}

// c2Auth 校验被控端身份。失败一律 401,不区分「不存在」与「key 错」。
func (s *Server) c2Auth(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req struct {
		ClientID string `json:"client_id"`
		Key      string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return "", false
	}
	if req.ClientID == "" || req.Key == "" {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	if !s.c2mgr.Authenticate(req.ClientID, req.Key) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	return req.ClientID, true
}

// c2Poll 是被控端取指令端点。
func (s *Server) c2Poll(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	body, err := readAll(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
		Key      string `json:"key"`
		Max      int    `json:"max"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if req.ClientID == "" || req.Key == "" || !s.c2mgr.Authenticate(req.ClientID, req.Key) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	tasks := s.c2mgr.Poll(req.ClientID, req.Max)
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

// c2Result 是被控端回传执行结果的端点。
func (s *Server) c2Result(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	body, err := readAll(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
		Key      string `json:"key"`
		TaskID   string `json:"task_id"`
		Result   string `json:"result"`
		ExitCode int    `json:"exit_code"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if req.ClientID == "" || req.Key == "" || !s.c2mgr.Authenticate(req.ClientID, req.Key) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	task, err := s.c2mgr.Complete(req.TaskID, req.Result, req.ExitCode, req.Error)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": task.ID, "state": task.State})
}

// c2Heartbeat 是被控端心跳端点(只更新 last_seen)。
func (s *Server) c2Heartbeat(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
		Key      string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if req.ClientID == "" || req.Key == "" || !s.c2mgr.Authenticate(req.ClientID, req.Key) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- 平台管理面 ----

// c2Clients 列出全部被控端。
func (s *Server) c2Clients(w http.ResponseWriter, _ *http.Request) {
	if s.c2mgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"clients": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": s.c2mgr.Clients()})
}

// c2Tasks 列出指令台账(client_id 可选)。
func (s *Server) c2Tasks(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{"tasks": []any{}})
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	writeJSON(w, http.StatusOK, map[string]any{"tasks": s.c2mgr.Tasks(clientID)})
}

// c2Enqueue 是平台侧下发指令。
func (s *Server) c2Enqueue(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	var req struct {
		ClientID   string   `json:"client_id"`
		Command    string   `json:"command"`
		Args       []string `json:"args"`
		TimeoutSec int      `json:"timeout_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	task, err := s.c2mgr.Enqueue(strings.TrimSpace(req.ClientID), req.Command, req.Args, req.TimeoutSec)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

// c2RemoveClient 移除一个被控端(连同其队列与台账)。
func (s *Server) c2RemoveClient(w http.ResponseWriter, r *http.Request) {
	if s.c2mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "c2 service unavailable")
		return
	}
	id := r.PathValue("id")
	if !s.c2mgr.Remove(id) {
		writeErr(w, http.StatusNotFound, "client 不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": id})
}

// c2HeartbeatSweeper 周期把长时间没心跳的被控端标 stale / dead。
// stale 仍可投递指令(被控端可能只是网络抖动);dead 不再投递——往一个已下线的
// 被控端排队指令只会让队列假满。
func (s *Server) c2HeartbeatSweeper(ctx context.Context) {
	if s.c2mgr == nil {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.c2mgr.MarkStale(c2StaleAfter, c2DeadAfter)
		}
	}
}

// readAll 读 body(上限 1MB,防止被控端回传超大结果打爆内存)。
func readAll(r *http.Request) ([]byte, error) {
	const maxBody = 1 << 20
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := r.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if len(buf) > maxBody {
				return nil, errTooLarge
			}
		}
		if err != nil {
			break
		}
	}
	return buf, nil
}

// errTooLarge 是 body 超限的哨兵错误。
var errTooLarge = &c2TooLargeError{}

// c2TooLargeError 是 body 超限错误类型。
type c2TooLargeError struct{}

func (e *c2TooLargeError) Error() string { return "body too large" }
