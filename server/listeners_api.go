package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"wsartex/listener"
)

func (s *Server) listenerList(w http.ResponseWriter, _ *http.Request) {
	if s.listeners == nil {
		writeJSON(w, http.StatusOK, map[string]any{"listeners": []any{}})
		return
	}
	rows := make([]map[string]any, 0)
	for _, l := range s.listeners.List() {
		rows = append(rows, map[string]any{
			"name": l.Name, "port": l.Port, "started_at": l.StartedAt,
			"listening_on":  fmt.Sprintf("0.0.0.0:%d", l.Port),
			"callback_host": strings.TrimSpace(os.Getenv("WSARTEX_CALLBACK_HOST")),
			"sessions":      l.Snapshot(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"listeners": rows})
}

func (s *Server) listenerStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if s.listeners == nil {
		writeErr(w, http.StatusServiceUnavailable, "listener service unavailable")
		return
	}
	l, err := s.listeners.Start(strings.TrimSpace(req.Name), req.Port)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"name": l.Name, "port": l.Port, "started_at": l.StartedAt,
		"listening_on": fmt.Sprintf("0.0.0.0:%d", l.Port), "callback_host": strings.TrimSpace(os.Getenv("WSARTEX_CALLBACK_HOST")),
		"capture_limit_bytes": listener.MaxCapturePerSession, "interactive": false, "sessions": []listener.Session{},
	})
}

func (s *Server) listenerSessions(w http.ResponseWriter, r *http.Request) {
	if s.listeners == nil {
		writeErr(w, http.StatusServiceUnavailable, "listener service unavailable")
		return
	}
	name := r.PathValue("name")
	sessions, ok := s.listeners.Get(name)
	if !ok {
		writeErr(w, http.StatusNotFound, "listener not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "sessions": sessions})
}

func (s *Server) listenerStop(w http.ResponseWriter, r *http.Request) {
	if s.listeners == nil {
		writeErr(w, http.StatusServiceUnavailable, "listener service unavailable")
		return
	}
	name := r.PathValue("name")
	sessions, err := s.listeners.Stop(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "listener not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped": name, "sessions": sessions})
}
