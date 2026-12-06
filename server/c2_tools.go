package server

// C2 子系统的 agent 工具(三个):列被控端 / 下发指令 / 看指令台账。
//
// 与 session 工具的分工:
//   - session_*  = 同步往返(命令执行完才返回),适合「我现在就要这条命令的结果」。
//   - c2_*       = 异步队列(下发即返回 task_id,被控端下次轮询才取走),适合
//                  「这个通道不稳/被控端可能离线」的场景,以及需要留痕的指挥链。
//
// 工具一律只读/下发,不执行任何东西:执行发生在被控端,平台只负责排队与台账。

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	actool "wsartex/norma/tool"
)

// c2Tools 返回 C2 工具组(c2mgr 为 nil 时不提供)。
func (s *Server) c2Tools() []actool.CoreTool {
	if s.c2mgr == nil {
		return nil
	}
	return []actool.CoreTool{
		s.c2ListClientsTool(),
		s.c2SendTaskTool(),
		s.c2TaskListTool(),
	}
}

// c2ListClientsTool 列出已登记的被控端。
func (s *Server) c2ListClientsTool() actool.CoreTool {
	return actool.Build(actool.Spec{
		Name: "c2_list_clients",
		Description: "【C2 1/3】列出 C2 通道上已登记的被控端:client_id、系统/架构/主机/用户、状态(active/stale/dead)、" +
			"最后心跳、已下发/已完成指令数。状态为 dead 表示长时间没心跳,别往它下发指令。",
		Schema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: sessionPerm,
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			clients := s.c2mgr.Clients()
			return jsonResult(map[string]any{"clients": clients, "count": len(clients)})
		},
	})
}

// c2SendTaskTool 向被控端下发一条指令(入队)。
func (s *Server) c2SendTaskTool() actool.CoreTool {
	return actool.Build(actool.Spec{
		Name: "c2_send_task",
		Description: "【C2 2/3】向指定被控端下发一条指令并【入队】。指令不会立刻执行——被控端下一次轮询时才取走," +
			"执行完再回传结果。所以这个调用返回的是 task_id,不是执行结果;想看结果用 c2_list_tasks 查那条指令的 state/result。" +
			"被控端离线时指令会一直排队(队列上限 32 条,满了报错)。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"client_id":   strParam("目标被控端 id（c2_list_clients 返回）"),
				"command":     strParam("要执行的命令（必填）"),
				"args":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "参数列表（可选）"},
				"timeout_sec": map[string]any{"type": "integer", "description": "被控端执行超时秒数（可选，0=用被控端默认）"},
			},
			"required": []any{"client_id", "command"},
		},
		ReadOnly:    func(json.RawMessage) bool { return false },
		Permissions: sessionPerm,
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var a struct {
				ClientID   string   `json:"client_id"`
				Command    string   `json:"command"`
				Args       []string `json:"args"`
				TimeoutSec int      `json:"timeout_sec"`
			}
			_ = json.Unmarshal(in, &a)
			a.ClientID = strings.TrimSpace(a.ClientID)
			if a.ClientID == "" {
				return actool.Errorf("client_id 为必填参数"), nil
			}
			task, err := s.c2mgr.Enqueue(a.ClientID, a.Command, a.Args, a.TimeoutSec)
			if err != nil {
				return actool.Errorf("下发失败: " + err.Error()), nil
			}
			return jsonResult(map[string]any{
				"task_id":   task.ID,
				"client_id": task.ClientID,
				"state":     task.State,
				"queued_at": task.QueuedAt,
				"note":      "指令已入队;被控端下次轮询时取走,用 c2_list_tasks 查结果",
			})
		},
	})
}

// c2TaskListTool 查指令台账。
func (s *Server) c2TaskListTool() actool.CoreTool {
	return actool.Build(actool.Spec{
		Name: "c2_list_tasks",
		Description: "【C2 3/3】查 C2 指令台账:每条指令的 id、目标被控端、命令、状态(queued/running/succeeded/failed)、" +
			"入队/开始/结束时间、回传结果与退出码。client_id 省略则看全部。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"client_id": strParam("只看某个被控端（可选，省略=全部）"),
			},
		},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: sessionPerm,
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var a struct {
				ClientID string `json:"client_id"`
			}
			_ = json.Unmarshal(in, &a)
			tasks := s.c2mgr.Tasks(strings.TrimSpace(a.ClientID))
			return jsonResult(map[string]any{"tasks": tasks, "count": len(tasks)})
		},
	})
}

// seedC2Tools 把 C2 三个工具 seed 进 tools 表、默认绑定 worker
// (与 sessionTools / tunnelTools 同一套 SeedTool 首插入语义:老库的用户编辑不被覆盖)。
func (s *Server) seedC2Tools() {
	if s.c2mgr == nil {
		return
	}
	workerAgents, _ := json.Marshal([]string{"worker"})
	for _, t := range s.c2Tools() {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.PG().SeedTool(t.Name(), t.Description(), schema, workerAgents); err != nil {
			log.Printf("[tools] seed %s 失败: %v", t.Name(), err)
		}
	}
}
