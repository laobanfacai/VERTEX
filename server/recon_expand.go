package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// C1 资产测绘增强（离线侦察规划器）。
//
// 给定一个根域/目标，产出一份确定性的被动+主动侦察计划：子域枚举、证书透明、JS 端点抽取、
// 参数发现、历史 URL。每步给出目的、推荐手法与知识库关键词。不发请求，由引擎执行。

type reconStep struct {
	Phase     string   `json:"phase"`     // passive | active
	Name      string   `json:"name"`
	Goal      string   `json:"goal"`
	Technique string   `json:"technique"`
	KBQuery   string   `json:"kb_query"`
}

func (s *Server) reconPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	d := strings.TrimSpace(req.Domain)
	if d == "" {
		writeErr(w, 400, "缺少 domain")
		return
	}
	steps := []reconStep{
		{"passive", "证书透明枚举", "从 CT 日志收集 *." + d + " 子域，零接触扩面", "crt.sh / censys / certspotter 查 " + d, "子域枚举"},
		{"passive", "历史 URL 归集", "从 wayback/commoncrawl 收集历史端点与参数", "gau / waybackurls " + d, "参数发现"},
		{"passive", "被动指纹", "从公开数据识别技术栈，避免主动触发", "shodan / fofa host:" + d, "技术指纹"},
		{"active", "子域主动枚举", "字典+置换枚举未公开子域", "puredns / shuffledns + 置换 " + d, "子域枚举"},
		{"active", "存活与端口", "探测存活子域与开放服务", "httpx + naabu 对枚举结果", "资产测绘"},
		{"active", "爬取与 JS 端点抽取", "深爬并从 JS 中抽取隐藏 API 端点", "katana / linkfinder 抓 " + d, "端点发现"},
		{"active", "参数发现", "对发现的端点挖隐藏参数", "arjun / ParamSpider", "参数发现"},
	}
	writeJSON(w, 200, map[string]any{
		"domain": d,
		"steps":  steps,
		"note":   "先被动后主动，被动阶段零接触；主动阶段注意速率与授权范围。",
	})
}
