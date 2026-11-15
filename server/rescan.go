package server

import (
	"encoding/json"
	"net/http"
	"time"
)

// #7 持续重扫。为单个任务配置周期性重扫：到点且任务处于空闲（非运行/非排队/非暂停）时，
// 自动以 resume 模式重新入队，让 Agent 对目标再跑一轮，发现新变化。默认关闭，完全
// opt-in；调度器每分钟巡检一次，绝不打断正在运行的任务。

type rescanConfig struct {
	Enabled     bool  `json:"enabled"`
	IntervalMin int   `json:"interval_min"` // 重扫间隔（分钟），最小 10
	LastRunMS   int64 `json:"last_run_ms"`
}

func rescanKey(taskID string) string { return "rescan.task." + taskID }

func (s *Server) loadRescan(taskID string) rescanConfig {
	cfg := rescanConfig{Enabled: false, IntervalMin: 60}
	if s.m == nil || s.m.PG() == nil {
		return cfg
	}
	if v, ok, _ := s.m.PG().GetSetting(rescanKey(taskID)); ok && v != "" {
		_ = json.Unmarshal([]byte(v), &cfg)
	}
	if cfg.IntervalMin < 10 {
		cfg.IntervalMin = 10
	}
	return cfg
}

func (s *Server) saveRescan(taskID string, cfg rescanConfig) error {
	b, _ := json.Marshal(cfg)
	return s.m.PG().SetSetting(rescanKey(taskID), string(b))
}

func (s *Server) rescanGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cfg := s.loadRescan(id)
	writeJSON(w, 200, s.rescanView(cfg))
}

func (s *Server) rescanPut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	var req struct {
		Enabled     bool `json:"enabled"`
		IntervalMin int  `json:"interval_min"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "无效的请求体")
		return
	}
	cur := s.loadRescan(id)
	cur.Enabled = req.Enabled
	if req.IntervalMin > 0 {
		cur.IntervalMin = req.IntervalMin
	}
	if cur.IntervalMin < 10 {
		cur.IntervalMin = 10
	}
	if err := s.saveRescan(id, cur); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, s.rescanView(cur))
}

func (s *Server) rescanView(cfg rescanConfig) map[string]any {
	var nextMS int64
	if cfg.Enabled {
		base := cfg.LastRunMS
		if base == 0 {
			base = time.Now().UnixMilli()
		}
		nextMS = base + int64(cfg.IntervalMin)*60_000
	}
	return map[string]any{
		"enabled":      cfg.Enabled,
		"interval_min": cfg.IntervalMin,
		"last_run_ms":  cfg.LastRunMS,
		"next_run_ms":  nextMS,
	}
}

// startRescanScheduler runs a minute ticker that re-enqueues due, idle tasks.
func (s *Server) startRescanScheduler() {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.rescanTick()
			}
		}
	}()
}

func (s *Server) rescanTick() {
	if s.m == nil {
		return
	}
	now := time.Now().UnixMilli()
	for _, task := range s.m.List() {
		cfg := s.loadRescan(task.ID)
		if !cfg.Enabled {
			continue
		}
		if cfg.LastRunMS != 0 && now-cfg.LastRunMS < int64(cfg.IntervalMin)*60_000 {
			continue
		}
		life := task.lifecycleSnapshot()
		// 仅在空闲时触发：不打断运行中/排队中/暂停中的任务。
		if life.Queued || life.Paused || !isTerminalStatus(life.Status) {
			continue
		}
		if s.engine != nil && s.engine.IsDeleting(task.ID) {
			continue
		}
		if err := s.m.EnqueueTask(task.ID, "resume"); err != nil {
			continue
		}
		go s.reconcileConcurrency()
		cfg.LastRunMS = now
		_ = s.saveRescan(task.ID, cfg)
	}
}
