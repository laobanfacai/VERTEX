package server

import (
	"net/http"
	"strconv"
	"strings"
)

// #11 多 Agent 协作。系统已有 orchestration 的 spawn_task：主 Agent 会把子目标派生成
// 子任务（以父任务为 source）。本端点把这张协作图读出来给前端：父任务 + 它派生出的子
// 任务（按 source 关系判定），各自的状态与目标，外加系统里配置的 Agent 角色花名册，
// 让使用者一眼看清“谁在打、分了几路、每路到哪了”。

func (s *Server) taskOrchestration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	parent, ok := s.m.Task(id)
	if !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	pLife := parent.lifecycleSnapshot()
	pidNum, _ := strconv.ParseInt(id, 10, 64)

	children := make([]map[string]any, 0)
	for _, t := range s.m.List() {
		life := t.lifecycleSnapshot()
		isChild := false
		for _, src := range life.SourceTaskIDs {
			if src == pidNum {
				isChild = true
				break
			}
		}
		if !isChild {
			continue
		}
		children = append(children, map[string]any{
			"id":     t.ID,
			"name":   strings.TrimSpace(life.Name),
			"status": s.resolvedTaskStatus(t),
			"goal":   t.Goal,
			"queued": life.Queued,
			"paused": life.Paused,
		})
	}

	roles := make([]map[string]any, 0)
	if pg := s.m.PG(); pg != nil {
		if ags, err := pg.ListAgents(); err == nil {
			for _, a := range ags {
				if !a.Enabled {
					continue
				}
				roles = append(roles, map[string]any{
					"key":         a.Key,
					"name":        a.Name,
					"role":        a.Role,
					"description": a.Description,
					"builtin":     a.Builtin,
				})
			}
		}
	}

	writeJSON(w, 200, map[string]any{
		"parent": map[string]any{
			"id":     parent.ID,
			"name":   strings.TrimSpace(pLife.Name),
			"status": s.resolvedTaskStatus(parent),
			"goal":   parent.Goal,
		},
		"children": children,
		"roles":    roles,
	})
}
