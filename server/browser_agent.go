package server

import (
	"net/http"
	"os"
	"strings"
)

// #14 浏览器 Agent 驾驶舱。系统内置了一个 Playwright 浏览器 MCP（name=browser），
// 主 Agent 通过它的工具做浏览器自动化（打开页面、点击、取证）。本端点把这个浏览器
// 通道的运行状态读出来：是否启用、发现到的工具、出口捕获代理是否挂载、回连主机，
// 让使用者在一个页面上确认“浏览器这条腿是否就绪”。实际的页面驱动由 Agent 在任务里
// 通过该 MCP 工具完成，这里是只读的状态驾驶舱 + 配置指引。

func (s *Server) browserAgentStatus(w http.ResponseWriter, _ *http.Request) {
	view := map[string]any{
		"available":     false,
		"enabled":       false,
		"transport":     "",
		"tools":         []string{},
		"tool_count":    0,
		"health_error":  "",
		"capture_on":    false,
		"callback_host": strings.TrimSpace(os.Getenv("WSARTEX_CALLBACK_HOST")),
	}
	if s.m != nil {
		view["capture_on"] = s.m.TrafficEnabled()
		if pg := s.m.PG(); pg != nil {
			if servers, err := pg.ListMCP(); err == nil {
				for _, m := range servers {
					if m.Name != browserMCPName {
						continue
					}
					view["available"] = true
					view["enabled"] = m.Enabled
					view["transport"] = m.Transport
					view["tools"] = m.Tools
					view["tool_count"] = len(m.Tools)
					view["health_error"] = m.HealthError
					if m.HealthCheckedAt != nil {
						view["health_checked_at"] = m.HealthCheckedAt.UnixMilli()
					}
				}
			}
		}
	}
	writeJSON(w, 200, view)
}
