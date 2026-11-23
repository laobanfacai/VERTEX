package server

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	pgdb "wsartex/db"
)

// dbCompactMu serializes VACUUM FULL passes so two operators cannot launch
// overlapping table rewrites, which would contend on the same exclusive locks.
var dbCompactMu sync.Mutex

// compactBlocker is a task whose engine would write to the tables VACUUM FULL
// locks, so compaction is refused while it is live.
type compactBlocker struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// dbStatsResponse is the maintenance snapshot plus the tasks currently blocking
// compaction, so the card can disable its button before the operator tries.
type dbStatsResponse struct {
	pgdb.MaintenanceStats
	CompactBlockers []compactBlocker `json:"compact_blockers"`
	VacuumRunning   bool             `json:"vacuum_running"`
}

// compactBlockers lists the tasks whose engine is live (running) or about to
// start (queued). A paused, created or terminal task writes nothing, so it does
// not block. Holding ACCESS EXCLUSIVE on activity while a planner/worker writes
// there would stall the engine for the whole rewrite.
func (s *Server) compactBlockers() []compactBlocker {
	var out []compactBlocker
	for _, t := range s.m.List() {
		status := s.resolvedTaskStatus(t)
		if status != "running" && status != "queued" {
			continue
		}
		name := strings.TrimSpace(t.lifecycleSnapshot().Name)
		if name == "" {
			name = "任务 #" + t.ID
		}
		out = append(out, compactBlocker{ID: t.ID, Name: name, Status: status})
	}
	return out
}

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
	blockers := s.compactBlockers()
	if blockers == nil {
		blockers = []compactBlocker{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, dbStatsResponse{
		MaintenanceStats: stats,
		CompactBlockers:  blockers,
		VacuumRunning:    s.m.vacuumRunning.Load(),
	})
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
	// Server-side guard: refuse while any task engine is live. The UI also
	// disables the button, but this is the authority — a stale page, a second
	// tab or a direct API call must not be able to lock activity under a writer.
	if blockers := s.compactBlockers(); len(blockers) > 0 {
		names := make([]string, 0, len(blockers))
		for i, b := range blockers {
			if i == 5 {
				names = append(names, fmt.Sprintf("等 %d 个", len(blockers)))
				break
			}
			label := "运行中"
			if b.Status == "queued" {
				label = "排队中"
			}
			names = append(names, fmt.Sprintf("%s（%s）", b.Name, label))
		}
		writeErr(w, http.StatusConflict, "有任务正在运行，压缩会阻塞引擎写入。请先暂停这些任务："+strings.Join(names, "、"))
		return
	}
	// The post-delete plain VACUUM contends for the same tables; wait for it to
	// finish instead of queueing behind its lock.
	if s.m.vacuumRunning.Load() {
		writeErr(w, http.StatusConflict, "删除任务后的后台清理正在进行，请稍后再压缩")
		return
	}
	s.m.compacting.Store(true)
	defer s.m.compacting.Store(false)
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

// taskDeleteEstimateResponse combines the on-disk file footprint with the
// estimated database footprint a deletion would reclaim.
type taskDeleteEstimateResponse struct {
	FileBytes    int64 `json:"file_bytes"`
	DBBytes      int64 `json:"db_bytes"`
	TotalBytes   int64 `json:"total_bytes"`
	ActivityRows int64 `json:"activity_rows"`
	NodeRows     int64 `json:"node_rows"`
	EdgeRows     int64 `json:"edge_rows"`
}

// dirBytes sums the size of every regular file under root. A missing directory
// contributes zero (the task may own files in only some of the roots).
func dirBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, e := d.Info(); e == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// taskFileBytes totals the task's workspace, its stored artifacts, and the
// transcripts owned by its exploration — the same files a delete-with-files
// removes.
func (s *Server) taskFileBytes(taskID string, explorationID int64) int64 {
	dir := s.dataDir
	total := dirBytes(filepath.Join(dir, "tasks", taskID))
	total += dirBytes(filepath.Join(dir, "evidence", "task-artifacts", taskID))
	prefix := fmt.Sprintf("exp%d-", explorationID)
	if entries, err := os.ReadDir(filepath.Join(dir, "transcripts")); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) {
				total += dirBytes(filepath.Join(dir, "transcripts", e.Name()))
			}
		}
	}
	return total
}

// taskDeleteEstimate reports how much storage deleting a task would reclaim, so
// the delete dialog can show it before the operator confirms.
func (s *Server) taskDeleteEstimate(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := canonicalTaskID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "任务 id 无效")
		return
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	task, err := pg.GetTask(n)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if task == nil {
		writeErr(w, 404, "任务不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	est, err := pg.TaskDeleteEstimate(ctx, task.ExplorationID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	fileBytes := s.taskFileBytes(id, task.ExplorationID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, taskDeleteEstimateResponse{
		FileBytes:    fileBytes,
		DBBytes:      est.DBBytes,
		TotalBytes:   fileBytes + est.DBBytes,
		ActivityRows: est.ActivityRows,
		NodeRows:     est.NodeRows,
		EdgeRows:     est.EdgeRows,
	})
}
