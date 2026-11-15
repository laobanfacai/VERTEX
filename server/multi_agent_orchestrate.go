package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"wsartex/db"
)

// #11 真正的多 Agent 编排（控制面）。
//
// taskOrchestration（multi_agent.go）只读地展示「谁在打、分了几路」。这里补上控制面：
// 操作者把一个任务拆成几路，给每一路指派角色（agent 花名册里的角色）与主攻方向，一次
// 调用就把它们作为父任务的子任务协同派生出去。每一路以父任务为 source（继承资产/发现
// 上下文），种子里带上协同策略与分工边界，让各路避免重复、按既定策略推进。
//
// 它复用经过验证的派生路径（CreateTaskWithOptions + launchTask，与 #10 回放分叉同源），
// 因此这是真正的「编排即派生」，而非只读视图。实际的多路并行推进由引擎在 VPS 上驱动。

type orchestrateAssignment struct {
	RoleKey string `json:"role_key"` // agent 花名册 key；可空
	Role    string `json:"role"`     // 角色显示名（冗余，便于种子可读）
	Angle   string `json:"angle"`    // 这一路的主攻方向/职责
	Name    string `json:"name"`     // 子任务名；可空
}

var orchestrationStrategyLabel = map[string]string{
	"parallel":        "并行多路（各路独立同时推进，最后汇总）",
	"sequential":      "串行递进（后一路在前一路结论上继续深入）",
	"leader_follower": "主从协同（主路统筹方向，从路执行分支验证）",
}

func (s *Server) taskOrchestrate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	parent, ok := s.m.Task(id)
	if !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	pid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		writeErr(w, 400, "任务 id 无效")
		return
	}

	var req struct {
		Strategy    string                  `json:"strategy"`
		Note        string                  `json:"note"`
		Assignments []orchestrateAssignment `json:"assignments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	// 清洗分工：丢掉完全空白的条目。
	clean := make([]orchestrateAssignment, 0, len(req.Assignments))
	for _, a := range req.Assignments {
		if strings.TrimSpace(a.Angle) == "" && strings.TrimSpace(a.Role) == "" && strings.TrimSpace(a.RoleKey) == "" {
			continue
		}
		clean = append(clean, a)
	}
	if len(clean) == 0 {
		writeErr(w, 400, "至少需要一路分工")
		return
	}
	if len(clean) > 8 {
		writeErr(w, 400, "单次编排最多 8 路")
		return
	}

	strategy := strings.TrimSpace(req.Strategy)
	if _, ok := orchestrationStrategyLabel[strategy]; !ok {
		strategy = "parallel"
	}
	strategyText := orchestrationStrategyLabel[strategy]

	life := parent.lifecycleSnapshot()
	parentName := strings.TrimSpace(life.Name)
	if parentName == "" {
		parentName = "#" + id
	}

	// 角色花名册（key → 显示名/职责），用于补全种子里的角色描述。
	roleByKey := map[string]*db.Agent{}
	if pg := s.m.PG(); pg != nil {
		if ags, err := pg.ListAgents(); err == nil {
			for _, a := range ags {
				roleByKey[a.Key] = a
			}
		}
	}

	lanes := make([]string, 0, len(clean))
	for i, a := range clean {
		role := strings.TrimSpace(a.Role)
		if role == "" && a.RoleKey != "" {
			if ag := roleByKey[strings.TrimSpace(a.RoleKey)]; ag != nil {
				role = ag.Name
			}
		}
		if role == "" {
			role = fmt.Sprintf("第 %d 路", i+1)
		}
		angle := strings.TrimSpace(a.Angle)
		if angle == "" {
			angle = "按角色职责自主推进"
		}
		lanes = append(lanes, fmt.Sprintf("%d) %s：%s", i+1, role, angle))
	}
	rosterText := strings.Join(lanes, "\n")

	spawned := make([]map[string]any, 0, len(clean))
	for i, a := range clean {
		role := strings.TrimSpace(a.Role)
		if role == "" && a.RoleKey != "" {
			if ag := roleByKey[strings.TrimSpace(a.RoleKey)]; ag != nil {
				role = ag.Name
			}
		}
		if role == "" {
			role = fmt.Sprintf("第 %d 路", i+1)
		}
		angle := strings.TrimSpace(a.Angle)
		if angle == "" {
			angle = "按角色职责自主推进"
		}

		var seed strings.Builder
		fmt.Fprintf(&seed, "本任务是对任务「%s」(#%s) 的多 Agent 编排中的一路。", parentName, id)
		fmt.Fprintf(&seed, "协同策略：%s。", strategyText)
		fmt.Fprintf(&seed, "全队分工：\n%s\n", rosterText)
		fmt.Fprintf(&seed, "你负责的这一路：%s —— %s。", role, angle)
		if desc := roleDescription(roleByKey, a.RoleKey); desc != "" {
			fmt.Fprintf(&seed, "角色职责参考：%s。", desc)
		}
		if strings.TrimSpace(req.Note) != "" {
			fmt.Fprintf(&seed, "统一要求：%s。", strings.TrimSpace(req.Note))
		}
		seed.WriteString("请聚焦自己这一路、避免与其他路重复工作，在继承的资产与发现上下文上推进，并把结论沉淀为可汇总的事实/发现。")

		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = fmt.Sprintf("编排·%s · %s", role, parentName)
		}

		opts := db.TaskCreateOptions{Name: name, SourceTaskIDs: []int64{pid}}
		if ag := roleByKey[strings.TrimSpace(a.RoleKey)]; ag != nil && ag.LLMProfileID != nil {
			opts.LLMProfileIDs = []int64{*ag.LLMProfileID}
		}
		t, err := s.m.CreateTaskWithOptions(parent.Description, parent.Goal, opts)
		if err != nil {
			writeErr(w, 500, "创建第 "+strconv.Itoa(i+1)+" 路失败: "+err.Error())
			return
		}
		s.launchTask(t, parent.Description+" "+parent.Goal+" "+seed.String(), true)
		spawned = append(spawned, map[string]any{
			"id":       t.ID,
			"name":     name,
			"role":     role,
			"role_key": strings.TrimSpace(a.RoleKey),
			"angle":    angle,
		})
	}

	writeJSON(w, 201, map[string]any{
		"parent_id": id,
		"strategy":  strategy,
		"spawned":   spawned,
		"count":     len(spawned),
	})
}

func roleDescription(roster map[string]*db.Agent, key string) string {
	if ag := roster[strings.TrimSpace(key)]; ag != nil {
		if d := strings.TrimSpace(ag.Description); d != "" {
			return d
		}
		return strings.TrimSpace(ag.Role)
	}
	return ""
}
