package server

import (
	"crypto/subtle"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"wsartex/db"
)

// Per-finding share — a read-only, revocable public URL that renders ONE
// finding's full detail (summary, evidence, detailed report, and every captured
// request/response in full) as a self-contained HTML page. The link carries a
// random bearer token in the query so it bypasses the operator JWT; it exposes a
// single finding, is read-only, and can be revoked at any time.
//
// Routes:
//
//	POST   /api/findings/{id}/share   → mint (or rotate) the token, returns the URL
//	GET    /api/findings/{id}/share   → current share state (token/url or none)
//	DELETE /api/findings/{id}/share   → revoke
//	GET    /api/public/finding/{id}   → the HTML page (token required), under the
//	                                    /api/public/ auth-exempt prefix.
//
// The token is stored in the settings KV under findingshare:<id>. One per finding.

const findingShareKeyPrefix = "findingshare:"

func findingShareKey(id string) string { return findingShareKeyPrefix + id }

// perSideBodyCap limits how much of each request/response body is inlined into the
// public page, so a multi-MB capture can't produce an unusable page. The raw
// evidence remains available to operators via the authed download endpoints.
const perSideBodyCap = 1 << 20 // 1 MiB per side

func (s *Server) findingShareCreate(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	fid := int64(atoiDefault(id, 0))
	if fid <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	f, err := s.m.pg.GetFinding(fid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if f == nil {
		writeErr(w, 404, "finding not found")
		return
	}
	tok, err := newShareToken()
	if err != nil {
		writeErr(w, 500, "token 生成失败")
		return
	}
	if err := s.m.PG().SetSetting(findingShareKey(id), tok); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, findingShareDTO(id, tok, r))
}

func (s *Server) findingShareGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if int64(atoiDefault(id, 0)) <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	tok, found, err := s.m.PG().GetSetting(findingShareKey(id))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !found || tok == "" {
		writeJSON(w, 200, map[string]any{"shared": false})
		return
	}
	writeJSON(w, 200, findingShareDTO(id, tok, r))
}

func (s *Server) findingShareRevoke(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.m.PG().DeleteSetting(findingShareKey(id)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"shared": false})
}

func findingShareDTO(id, tok string, r *http.Request) map[string]any {
	rel := "/api/public/finding/" + id + "?token=" + tok
	return map[string]any{
		"shared": true,
		"token":  tok,
		"path":   rel,
		"url":    absoluteURL(r, rel),
		"hint":   "把此链接发给他人即可只读查看该漏洞的完整细节（含请求/响应原文）。链接只读、仅此一条漏洞，可随时撤销。",
	}
}

// findingShareView renders the public, token-gated HTML page for one finding. It
// is mounted under /api/public/ (auth-exempt) and does its own constant-time
// token check.
func (s *Server) findingShareView(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	fid := int64(atoiDefault(id, 0))
	if fid <= 0 {
		http.Error(w, "finding not found", 404)
		return
	}
	want, found, err := s.m.PG().GetSetting(findingShareKey(id))
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	got := r.URL.Query().Get("token")
	if !found || want == "" || got == "" ||
		subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		http.Error(w, "链接无效或已撤销", 403)
		return
	}
	f, err := s.m.pg.GetFinding(fid)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if f == nil {
		http.Error(w, "finding not found", 404)
		return
	}
	if tr, err := s.m.PG().GetFindingTraffic(r.Context(), fid); err == nil && tr != nil {
		f.TrafficBindings = tr.Bindings
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = io.WriteString(w, s.renderFindingShareHTML(f))
}

func findingShareTitle(f *db.DBFinding) string {
	if t := strings.TrimSpace(f.Name); t != "" {
		return t
	}
	if t := strings.TrimSpace(f.VulnClass); t != "" {
		return t
	}
	return fmt.Sprintf("Finding #%d", f.ID)
}

var severityZH = map[string]string{
	"critical": "严重", "high": "高危", "medium": "中危", "low": "低危", "info": "信息",
}

func (s *Server) renderFindingShareHTML(f *db.DBFinding) string {
	esc := html.EscapeString
	sev := strings.ToLower(strings.TrimSpace(f.Severity))
	if sev == "" {
		sev = "info"
	}
	sevZH := severityZH[sev]
	if sevZH == "" {
		sevZH = sev
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(`<meta name="robots" content="noindex, nofollow">`)
	fmt.Fprintf(&b, `<title>%s · 漏洞详情</title>`, esc(findingShareTitle(f)))
	b.WriteString(`<style>` + findingShareCSS + `</style></head><body><main>`)

	// Header
	fmt.Fprintf(&b, `<div class="sev sev-%s">%s</div>`, esc(sev), esc(sevZH))
	fmt.Fprintf(&b, `<h1>%s</h1>`, esc(findingShareTitle(f)))
	b.WriteString(`<dl class="meta">`)
	if v := strings.TrimSpace(f.VulnClass); v != "" {
		fmt.Fprintf(&b, `<dt>类别</dt><dd>%s</dd>`, esc(v))
	}
	fmt.Fprintf(&b, `<dt>严重等级</dt><dd>%s</dd>`, esc(sevZH))
	if v := strings.TrimSpace(f.Status); v != "" {
		fmt.Fprintf(&b, `<dt>状态</dt><dd>%s</dd>`, esc(v))
	}
	if v := strings.TrimSpace(f.TaskDescription); v != "" {
		fmt.Fprintf(&b, `<dt>所属任务</dt><dd>%s</dd>`, esc(v))
	}
	fmt.Fprintf(&b, `<dt>发现时间</dt><dd>%s</dd>`, esc(f.CreatedAt.Format("2006-01-02 15:04:05")))
	fmt.Fprintf(&b, `<dt>ID</dt><dd>#%d</dd>`, f.ID)
	b.WriteString(`</dl>`)

	// Agent 分析提示词：可一键复制、带展开/收起动效的文本框。复制后可直接丢给
	// 任意 agent/LLM，让它继续读取并分析此漏洞。
	b.WriteString(`<section class="agent" id="agentbox"><div class="agent-head">`)
	b.WriteString(`<div><div class="agent-title">Agent 分析提示词</div><div class="agent-sub">一键复制后丢给任意 agent / LLM，让它继续读取并深入分析此漏洞</div></div>`)
	b.WriteString(`<div class="agent-actions"><button type="button" class="btn" onclick="copyPrompt(this)">复制</button>`)
	b.WriteString(`<button type="button" class="btn ghost" onclick="togglePrompt(this)" aria-expanded="false">展开</button></div></div>`)
	b.WriteString(`<div class="agent-body"><div class="agent-inner"><pre id="agent-prompt" class="block">`)
	b.WriteString(esc(buildFindingAgentPrompt(f, true)))
	b.WriteString(`</pre></div></div></section>`)

	if v := strings.TrimSpace(f.Summary); v != "" {
		b.WriteString(`<h2>概述</h2><p class="prose">` + esc(v) + `</p>`)
	}
	if v := strings.TrimSpace(f.Evidence); v != "" {
		b.WriteString(`<h2>证据</h2><pre class="block">` + esc(v) + `</pre>`)
	}
	if v := strings.TrimSpace(f.Report); v != "" {
		b.WriteString(`<h2>详细报告</h2><pre class="block prose-pre">` + esc(v) + `</pre>`)
	}

	// Traffic — full request/response, inline.
	if len(f.TrafficBindings) > 0 {
		fmt.Fprintf(&b, `<h2>关联流量证据 <span class="count">%d</span></h2>`, len(f.TrafficBindings))
		for i, bind := range f.TrafficBindings {
			fmt.Fprintf(&b, `<section class="ev"><div class="ev-head"><span class="ev-n">#%d</span> `, i+1)
			fmt.Fprintf(&b, `<span class="ev-role">%s</span> <code>%s %s</code> <span class="ev-status">%d</span></div>`,
				esc(bind.Role), esc(bind.Snapshot.Method), esc(bind.Snapshot.URL), bind.Snapshot.Status)
			if n := strings.TrimSpace(bind.Note); n != "" {
				b.WriteString(`<p class="ev-note">` + esc(n) + `</p>`)
			}
			b.WriteString(`<div class="io">`)
			b.WriteString(`<div class="io-col"><div class="io-label">请求</div><pre class="block">`)
			b.WriteString(esc(s.findingShareWire(bind, "request")))
			b.WriteString(`</pre></div>`)
			b.WriteString(`<div class="io-col"><div class="io-label">响应</div><pre class="block">`)
			b.WriteString(esc(s.findingShareWire(bind, "response")))
			b.WriteString(`</pre></div>`)
			b.WriteString(`</div></section>`)
		}
	}

	fmt.Fprintf(&b, `<footer>只读分享 · 生成于 %s · VERTEX</footer>`, esc(time.Now().Format("2006-01-02 15:04:05")))
	b.WriteString(`</main><script>` + findingShareJS + `</script></body></html>`)
	return b.String()
}

// buildFindingAgentPrompt 生成一段可直接投喂给 agent / LLM 的中文提示词，让其接手
// 继续读取并分析该漏洞。onSharenPage=true 时（公开只读页）会提示完整请求/响应原文就在
// 本页，可直接抓取本页 HTML。各长字段做上限截断，避免提示词过长不可用。
func buildFindingAgentPrompt(f *db.DBFinding, onSharePage bool) string {
	capRunes := func(s string, n int) string {
		s = strings.TrimSpace(s)
		r := []rune(s)
		if len(r) > n {
			return string(r[:n]) + "\n…（内容较长，此处已截断，请以完整细节为准）"
		}
		return s
	}
	sev := strings.ToLower(strings.TrimSpace(f.Severity))
	sevZH := severityZH[sev]
	if sevZH == "" {
		sevZH = f.Severity
	}

	var b strings.Builder
	b.WriteString("你是一名资深渗透测试与漏洞分析助手。请接手下面这条漏洞，继续读取并深入分析它：核实真实可利用性，产出可直接执行的利用链 / PoC，并给出修复建议。\n")
	b.WriteString("更重要的是：不要止步于单点漏洞——请根据每一步的实际结果，持续组合、串联多个漏洞形成完整攻击链，不断推进。最终目标（按优先级）是拿下目标系统的 Shell / 远程命令执行（最重要），其次是获取数据库访问权限或管理员 / 最高权限。每一步都要围绕这个最终目标选择下一步动作。\n\n")
	b.WriteString("== 漏洞 ==\n")
	fmt.Fprintf(&b, "标题：%s\n", findingShareTitle(f))
	fmt.Fprintf(&b, "严重等级：%s\n", strings.TrimSpace(sevZH))
	if v := strings.TrimSpace(f.VulnClass); v != "" {
		fmt.Fprintf(&b, "类别：%s\n", v)
	}
	if v := strings.TrimSpace(f.Status); v != "" {
		fmt.Fprintf(&b, "状态：%s\n", v)
	}
	if v := strings.TrimSpace(f.TaskDescription); v != "" {
		fmt.Fprintf(&b, "所属任务：%s\n", v)
	}
	fmt.Fprintf(&b, "漏洞 ID：#%d\n", f.ID)

	if v := capRunes(f.Summary, 2000); v != "" {
		b.WriteString("\n== 概述 ==\n" + v + "\n")
	}
	if v := capRunes(f.Evidence, 4000); v != "" {
		b.WriteString("\n== 证据 / PoC ==\n" + v + "\n")
	}
	if v := capRunes(f.Report, 8000); v != "" {
		b.WriteString("\n== 详细报告 ==\n" + v + "\n")
	}
	if len(f.TrafficBindings) > 0 {
		if onSharePage {
			fmt.Fprintf(&b, "\n== 关联流量 ==\n本漏洞关联 %d 条流量证据，完整的请求与响应原文就在本只读页面上方，可直接抓取本页 HTML 获取全部原文。\n", len(f.TrafficBindings))
		} else {
			fmt.Fprintf(&b, "\n== 关联流量 ==\n本漏洞关联 %d 条流量证据（请求 / 响应原文），请结合这些原文一并分析。\n", len(f.TrafficBindings))
		}
	}

	b.WriteString("\n== 你的任务 ==\n")
	b.WriteString("1. 复核该漏洞是否真实可利用，指出触发前置条件、受影响范围与业务影响。\n")
	b.WriteString("2. 给出可直接执行的利用步骤 / PoC（含具体请求、参数与预期响应）。\n")
	b.WriteString("3. 以此为起点，根据实际利用结果持续组合、串联其它漏洞，构建通向最终目标的完整攻击链；每拿到一个新结果（凭据、路径、接口、权限）都要判断它能否推进链条，并立刻据此展开下一步。\n")
	b.WriteString("4. 最终目标（按优先级）：① 拿下 Shell / 远程命令执行（最重要）；② 获取数据库访问权限；③ 取得管理员 / 最高权限。明确说明当前已推进到链条的哪一环、距离最终目标还差哪些步骤。\n")
	b.WriteString("5. 给出修复建议与复测验证方法。\n")
	b.WriteString("请用中文输出，结论先行，再给依据与步骤。\n")
	return b.String()
}

// findingShareWire returns the head block followed by the (capped) body for one
// side of a binding, ready to inline into the page.
func (s *Server) findingShareWire(bind db.FindingTrafficBinding, side string) string {
	head := bind.Snapshot.ReqHead
	if side == "response" {
		head = bind.Snapshot.RespHead
	}
	var out strings.Builder
	out.WriteString(strings.TrimRight(head, "\r\n"))
	body, _, err := s.evidenceStore().OpenBody(bind.Snapshot, side)
	if err != nil {
		if out.Len() == 0 {
			return "（无数据）"
		}
		return out.String()
	}
	defer body.Close()
	buf := make([]byte, perSideBodyCap)
	n, _ := io.ReadFull(body, buf)
	if n > 0 {
		out.WriteString("\n\n")
		out.Write(buf[:n])
		// Detect whether there was more than the cap.
		extra := make([]byte, 1)
		if m, _ := body.Read(extra); m > 0 {
			out.WriteString("\n\n…（正文超过 1 MiB，已截断。完整原文可在后台下载）")
		}
	}
	if out.Len() == 0 {
		return "（无数据）"
	}
	return out.String()
}

const findingShareCSS = `
:root{color-scheme:dark}
*{box-sizing:border-box}
body{margin:0;background:#050506;color:#e7e7ea;font:15px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"PingFang SC","Microsoft YaHei",sans-serif}
main{max-width:920px;margin:0 auto;padding:40px 24px 72px}
h1{font-size:26px;line-height:1.25;margin:10px 0 18px;font-weight:650}
h2{font-size:15px;letter-spacing:.04em;text-transform:uppercase;color:#9a9aa2;margin:34px 0 12px;font-weight:600}
.sev{display:inline-block;padding:3px 12px;border-radius:999px;font-size:13px;font-weight:600}
.sev-critical{background:rgba(244,63,94,.15);color:#fb7185;border:1px solid rgba(244,63,94,.35)}
.sev-high{background:rgba(249,115,22,.14);color:#fdba74;border:1px solid rgba(249,115,22,.32)}
.sev-medium{background:rgba(234,179,8,.14);color:#fde047;border:1px solid rgba(234,179,8,.30)}
.sev-low{background:rgba(59,130,246,.14);color:#93c5fd;border:1px solid rgba(59,130,246,.30)}
.sev-info{background:rgba(148,163,184,.14);color:#cbd5e1;border:1px solid rgba(148,163,184,.30)}
dl.meta{display:grid;grid-template-columns:auto 1fr;gap:6px 18px;margin:0 0 8px;padding:16px 20px;background:#0c0c0e;border:1px solid #1b1b1f;border-radius:16px}
dl.meta dt{color:#8a8a92;font-size:13px}
dl.meta dd{margin:0;color:#e7e7ea}
p.prose{color:#d6d6db}
pre.block{background:#0c0c0e;border:1px solid #1b1b1f;border-radius:14px;padding:16px;overflow:auto;white-space:pre-wrap;word-break:break-word;font:13px/1.55 "JetBrains Mono",ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;color:#cdd1cf;margin:0}
pre.prose-pre{white-space:pre-wrap;font-family:inherit;font-size:14px;color:#d6d6db}
.count{color:#8a8a92;font-weight:500}
section.ev{margin:14px 0;padding:16px 18px;background:#0a0a0c;border:1px solid #1b1b1f;border-radius:16px}
.ev-head{display:flex;flex-wrap:wrap;align-items:center;gap:10px;margin-bottom:8px}
.ev-n{color:#8a8a92;font-weight:600}
.ev-role{font-size:12px;padding:1px 8px;border-radius:999px;background:#17171b;color:#b9b9c0}
.ev-head code{font:12px/1.4 ui-monospace,monospace;color:#a7f3d0;word-break:break-all}
.ev-status{color:#8a8a92;font-size:12px}
.ev-note{color:#b9b9c0;font-size:13px;margin:6px 0}
.io{display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:10px}
.io-label{font-size:12px;color:#8a8a92;margin-bottom:6px}
footer{margin-top:48px;padding-top:18px;border-top:1px solid #1b1b1f;color:#6b6b73;font-size:12px}
@media(max-width:720px){.io{grid-template-columns:1fr}}
section.agent{margin:18px 0 6px;padding:16px 18px;background:#0a0f0c;border:1px solid #1d261f;border-radius:16px}
.agent-head{display:flex;align-items:flex-start;justify-content:space-between;gap:12px}
.agent-title{font-weight:600}
.agent-sub{color:#8a8a92;font-size:12px;margin-top:3px;max-width:52ch}
.agent-actions{display:flex;gap:8px;flex-shrink:0}
.btn{appearance:none;cursor:pointer;font:inherit;font-size:13px;padding:6px 15px;border-radius:10px;border:1px solid #2a3a30;background:#14211a;color:#c6f6d5;transition:background .15s,border-color .15s,transform .1s}
.btn:hover{background:#19291f;border-color:#356049}
.btn:active{transform:translateY(1px)}
.btn.ghost{background:transparent;border-color:#2a2a30;color:#c9c9d0}
.btn.ghost:hover{background:#17171b;border-color:#3a3a42}
.agent-body{display:grid;grid-template-rows:0fr;transition:grid-template-rows .32s cubic-bezier(.4,0,.2,1)}
.agent-inner{overflow:hidden;min-height:0}
.agent.open .agent-body{grid-template-rows:1fr}
.agent.open .agent-inner{margin-top:12px}
.agent-inner pre{max-height:440px;overflow:auto;margin:0}
@media(prefers-reduced-motion:reduce){.agent-body{transition:none}}
`

const findingShareJS = `
function togglePrompt(btn){var s=document.getElementById('agentbox');var open=s.classList.toggle('open');btn.textContent=open?'收起':'展开';btn.setAttribute('aria-expanded',open?'true':'false');}
function copyPrompt(btn){var el=document.getElementById('agent-prompt');var t=el.textContent;function done(){var o=btn.textContent;btn.textContent='已复制 ✓';setTimeout(function(){btn.textContent=o;},1500);}
if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(t).then(done).catch(fallback);}else{fallback();}
function fallback(){var r=document.createRange();r.selectNodeContents(el);var sel=window.getSelection();sel.removeAllRanges();sel.addRange(r);try{document.execCommand('copy');done();}catch(e){}}}
`
