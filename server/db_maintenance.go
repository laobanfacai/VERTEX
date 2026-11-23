package server

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// dbCompactMu serializes VACUUM FULL passes so two operators cannot launch
// overlapping table rewrites, which would contend on the same exclusive locks.
var dbCompactMu sync.Mutex

// dbStats returns the current database storage snapshot for the maintenance card.
func (s *Server) dbStats(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	stats, err := pg.MaintenanceStats(ctx, 12)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, stats)
}

// dbCompact runs VACUUM FULL on the large tables, returning disk space to the
// operating system. It holds an ACCESS EXCLUSIVE lock on each table while it
// rewrites it, so the running engine's writes stall for the duration; this is an
// explicit operator action, never automatic.
func (s *Server) dbCompact(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := decode(r, &req); err != nil || !req.Confirm {
		writeErr(w, http.StatusBadRequest, "请确认压缩数据库")
		return
	}
	if !dbCompactMu.TryLock() {
		writeErr(w, http.StatusConflict, "数据库压缩正在进行，请勿重复操作")
		return
	}
	defer dbCompactMu.Unlock()
	// Detach from the request context: a VACUUM FULL must not be aborted midway by
	// a client disconnect or browser timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	result, err := pg.VacuumFull(ctx)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, result)
}
