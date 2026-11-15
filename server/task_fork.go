package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// #10 回放分叉。从一个已有任务（可选地从某个探索节点处）分叉出一个新任务：新任务以
// 原任务为来源（继承其资产/发现上下文），并用一段“从此处换一条路重打”的目标种子启动。
// 适合在某条探索路径走不通或想验证另一种利用思路时，不污染原任务地另起一支。

func (s *Server) taskFork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	parent, ok := s.m.Task(id)
	if !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	var req struct {
		NodeID string `json:"node_id"` // optional exploration node to fork from
		Note   string `json:"note"`    // optional human steer for the new branch
		Name   string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	pid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		writeErr(w, 400, "任务 id 无效")
		return
	}

	life := parent.lifecycleSnapshot()
	parentName := strings.TrimSpace(life.Name)
	if parentName == "" {
		parentName = "#" + id
	}
	desc := parent.Description
	goal := parent.Goal

	var seed strings.Builder
	fmt.Fprintf(&seed, "本任务由任务「%s」(#%s) 分叉而来。", parentName, id)
	if strings.TrimSpace(req.NodeID) != "" {
		fmt.Fprintf(&seed, "分叉点：探索节点 %s。", req.NodeID)
	}
	if strings.TrimSpace(req.Note) != "" {
		fmt.Fprintf(&seed, "分叉意图：%s。", strings.TrimSpace(req.Note))
	}
	seed.WriteString("请在继承的上下文基础上，换一条攻击路径/利用思路重新推进，避免重复已失败的尝试。")

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "分叉 · " + parentName
	}

	t, err := s.m.CreateTaskWithOptions(desc, goal, db.TaskCreateOptions{
		Name:          name,
		SourceTaskIDs: []int64{pid},
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.launchTask(t, desc+" "+goal+" "+seed.String(), true)
	writeJSON(w, 201, map[string]any{
		"id":        t.ID,
		"name":      name,
		"parent_id": id,
		"seed":      seed.String(),
	})
}
