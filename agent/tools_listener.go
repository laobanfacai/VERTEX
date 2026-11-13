package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	actool "wsartex/norma/tool"
)

func (t *ToolSet) listenerStart() actool.CoreTool {
	return writeTool("listener_start", "启动一个有界 TCP 回连接收器。每个连接最多保留 64 KiB 的内存预览，不执行命令、不提供交互 Shell，停止或进程退出后记录即清除。端口开放前需人工审批。",
		obj(map[string]any{"name": str("监听器名，只允许字母数字和 -_."), "port": intp("TCP 端口，范围 1024-65535")}, "name", "port"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.listenerManager == nil {
				return actool.Errorf("回连接收器不可用"), nil
			}
			var args struct {
				Name string `json:"name"`
				Port int    `json:"port"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("参数无效: " + err.Error()), nil
			}
			l, err := t.listenerManager.Start(strings.TrimSpace(args.Name), args.Port)
			if err != nil {
				return actool.Errorf("启动失败: " + err.Error()), nil
			}
			return jsonResult(map[string]any{
				"name": l.Name, "port": l.Port, "started_at": l.StartedAt,
				"listening_on":  fmt.Sprintf("0.0.0.0:%d", l.Port),
				"callback_host": strings.TrimSpace(os.Getenv("WSARTEX_CALLBACK_HOST")),
				"note":          "监听器只记录连接和有限预览，不执行命令或提供会话控制。将 0.0.0.0 绑定端口对外可达需另行配置防火墙；callback_host 为空时由操作员提供目标可达的主机地址。",
			})
		})
}

func (t *ToolSet) listenerStop() actool.CoreTool {
	return writeTool("listener_stop", "停止一个 TCP 回连接收器并返回最后的会话摘要；预览仍只在当前进程内存中保留。操作需人工审批。",
		obj(map[string]any{"name": str("要停止的监听器名")}, "name"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.listenerManager == nil {
				return actool.Errorf("回连接收器不可用"), nil
			}
			var args struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("参数无效: " + err.Error()), nil
			}
			sessions, err := t.listenerManager.Stop(strings.TrimSpace(args.Name))
			if err != nil {
				return actool.Errorf("停止失败: " + err.Error()), nil
			}
			return jsonResult(map[string]any{"stopped": args.Name, "sessions": sessions})
		})
}

func (t *ToolSet) listenerSessions() actool.CoreTool {
	return readTool("listener_sessions", "查看 TCP 回连接收器会话摘要：来源、时间、接收字节数与最多 64 KiB 的内存预览。不会打开交互 Shell。",
		obj(map[string]any{"name": str("监听器名")}, "name"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.listenerManager == nil {
				return actool.Errorf("回连接收器不可用"), nil
			}
			var args struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("参数无效: " + err.Error()), nil
			}
			sessions, ok := t.listenerManager.Get(strings.TrimSpace(args.Name))
			if !ok {
				return actool.Errorf("监听器不存在"), nil
			}
			return jsonResult(map[string]any{"name": args.Name, "sessions": sessions})
		})
}
