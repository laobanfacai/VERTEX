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
	b.WriteString(`</main></body></html>`)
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
`
