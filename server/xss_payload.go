package server

// XSS 自定义 payload 的平台级配置。用户可登记一条自己的存储型 XSS 探针
// (如 <script src=//x.demo.com></script> 或带 OOB 回连域名的 payload)，开启后
// 平台把它注入每个执行 agent 的系统提示，让 agent 在探测存储型 XSS 时优先使用
// 这条 payload —— 命中后可回到用户自己的回连域名确认，而不是用通用探针。
// 与操作约束注入同一套「每轮读」的 resolver 机制：改配置即时对之后启动的运行生效，
// 无需重建 agent。

import "strings"

const (
	settingXssCustomPayload    = "xss_custom_payload"
	settingXssAutoInjectEnable = "xss_auto_inject_enabled"
)

// xssCustomPayload 返回用户登记的自定义 XSS payload(未配置=空串)。
func (s *Server) xssCustomPayload() string {
	v, _, _ := s.m.pg.GetSetting(settingXssCustomPayload)
	return strings.TrimSpace(v)
}

// xssAutoInjectEnabled 报告是否把自定义 XSS payload 注入执行 agent(默认开)。
// 作为 resolver 传给 worker,每轮读 → 改开关即时生效。
func (s *Server) xssAutoInjectEnabled() bool {
	return s.m.pg.GetBool(settingXssAutoInjectEnable, true)
}

// xssPayloadForWorker 是传给 worker 的解析器:仅当「开关开 + 已配置 payload」时返回
// payload,否则返回空串(worker 收到空串即不注入任何提示)。
func (s *Server) xssPayloadForWorker() string {
	if !s.xssAutoInjectEnabled() {
		return ""
	}
	return s.xssCustomPayload()
}
