package server

import (
	"archive/zip"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"wsartex/db"
)

// Task share feed — a per-task, read-only, revocable URL that an EXTERNAL agent can
// poll to replay every step of a task's execution and keep going deeper. The link
// carries a random bearer token in the path so it bypasses the operator JWT, but it
// exposes one task only, is read-only, and can be revoked at any time.
//
// Routes:
//
//	POST   /api/tasks/{id}/share        → mint (or rotate) the token, returns the URL
//	GET    /api/tasks/{id}/share        → current share state (token/url or none)
//	DELETE /api/tasks/{id}/share        → revoke
//	GET    /api/public/task-feed/{id}   → the feed itself (token required), under the
//	                                      /api/public/ auth-exempt prefix.
//
// The token is stored in the settings KV under taskfeed:<taskID>. One token per task.

const taskFeedKeyPrefix = "taskfeed:"

func taskFeedKey(taskID string) string { return taskFeedKeyPrefix + taskID }

// newShareToken returns a URL-safe 32-hex-char (128-bit) random token.
func newShareToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// shareCreate mints a fresh token for the task (rotating any existing one).
func (s *Server) shareCreate(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	tok, err := newShareToken()
	if err != nil {
		writeErr(w, 500, "token 生成失败")
		return
	}
	if err := s.m.PG().SetSetting(taskFeedKey(t.ID), tok); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, taskShareDTO(t.ID, tok, r))
}

// shareGet returns the current share state without minting a token.
func (s *Server) shareGet(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	tok, found, err := s.m.PG().GetSetting(taskFeedKey(t.ID))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !found || tok == "" {
		writeJSON(w, 200, map[string]any{"shared": false})
		return
	}
	writeJSON(w, 200, taskShareDTO(t.ID, tok, r))
}

// shareRevoke deletes the task's token; the feed URL stops working immediately.
func (s *Server) shareRevoke(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	if err := s.m.PG().DeleteSetting(taskFeedKey(t.ID)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"shared": false})
}

func taskShareDTO(taskID, tok string, r *http.Request) map[string]any {
	rel := "/api/public/task-feed/" + taskID + "?token=" + tok
	return map[string]any{
		"shared":      true,
		"token":       tok,
		"path":        rel,
		"url":         absoluteURL(r, rel),
		"feed_md":     absoluteURL(r, rel+"&format=md"),
		"export":      absoluteURL(r, "/api/public/task-feed/"+taskID+"/export?token="+tok),
		"export_json": absoluteURL(r, "/api/public/task-feed/"+taskID+"/export?token="+tok+"&format=json"),
		"hint":        "把此链接交给外部 Agent：GET 该 URL 得到任务每一步的执行记录（format=md 为 Markdown，默认 json）。用 after=<last_seq> 游标增量拉取后续步骤。要一次性拿全量，GET export（返回 zip，含 feed.md；加 format=json 得完整未截断 detail）。链接只读、仅限本任务，可随时在任务页撤销。",
	}
}

// absoluteURL builds a same-origin absolute URL from a root-relative path, honoring
// the reverse proxy's forwarded scheme/host when present.
func absoluteURL(r *http.Request, rel string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if f := r.Header.Get("X-Forwarded-Proto"); f != "" {
		scheme = f
	}
	host := r.Host
	if f := r.Header.Get("X-Forwarded-Host"); f != "" {
		host = f
	}
	if host == "" {
		return rel
	}
	return scheme + "://" + host + rel
}

// taskFeed is the public, token-gated feed an external agent polls. It is mounted
// under /api/public/ (auth-exempt) and does its own constant-time token check.
func (s *Server) taskFeed(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	t, ok := s.m.Task(taskID)
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	want, found, err := s.m.PG().GetSetting(taskFeedKey(taskID))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	got := r.URL.Query().Get("token")
	if !found || want == "" || got == "" ||
		subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		writeErr(w, 403, "链接无效或已撤销")
		return
	}
	if t.Store == nil {
		writeErr(w, 503, "task store 未就绪")
		return
	}

	after := int64(atoiDefault(r.URL.Query().Get("after"), 0))
	limit := min(atoiDefault(r.URL.Query().Get("limit"), 300), 500)
	items, hasMore, err := t.Store.ActivityFeedPage(after, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	next := after
	if len(items) > 0 {
		next = items[len(items)-1].ID
	}

	// Findings and header are attached only on the first page (after=0), so an
	// incremental poll stays a cheap activity tail.
	var findings []*db.DBFinding
	if after == 0 {
		findings, _, _ = s.m.PG().ListFindingsPage(db.FindingFilter{TaskID: t.ID, Sort: "severity"}, 1, 200)
	}

	if r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(renderFeedMarkdown(t, s.resolvedTaskStatus(t), findings, items, next, hasMore)))
		return
	}

	steps := make([]map[string]any, 0, len(items))
	for _, a := range items {
		steps = append(steps, feedStepJSON(a))
	}
	resp := map[string]any{
		"task": map[string]any{
			"id":          t.ID,
			"name":        t.Name,
			"description": t.Description,
			"goal":        t.Goal,
			"status":      s.resolvedTaskStatus(t),
		},
		"steps":        steps,
		"next_after":   next,
		"has_more":     hasMore,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
	}
	if after == 0 {
		resp["findings"] = feedFindingsJSON(findings)
	}
	writeJSON(w, 200, resp)
}

// taskFeedExport streams the ENTIRE task feed as a single zip download, with no
// 500-row page cap, so an external agent can grab one archive instead of walking
// the ?after= cursor. Same token gate as taskFeed. ?format=md (default) puts a
// feed.md inside; ?format=json puts a feed.json with full, untruncated detail.
func (s *Server) taskFeedExport(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	t, ok := s.m.Task(taskID)
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	want, found, err := s.m.PG().GetSetting(taskFeedKey(taskID))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	got := r.URL.Query().Get("token")
	if !found || want == "" || got == "" ||
		subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		writeErr(w, 403, "链接无效或已撤销")
		return
	}
	if t.Store == nil {
		writeErr(w, 503, "task store 未就绪")
		return
	}

	findings, _, _ := s.m.PG().ListFindingsPage(db.FindingFilter{TaskID: t.ID, Sort: "severity"}, 1, 2000)
	status := s.resolvedTaskStatus(t)
	asJSON := r.URL.Query().Get("format") == "json"

	// Stream the zip straight to the response, paging the activity feed one chunk at a
	// time. A long-running task can accumulate hundreds of thousands of activities
	// (hundreds of MB of detail); buffering the whole feed into one slice + one rendered
	// blob OOM-killed the process on the small VPS, which surfaced as a 502 through
	// Cloudflare. Streaming keeps peak memory at ~one page and starts sending bytes
	// immediately so the proxy sees a live response.
	const pageSize = 500
	const stepCeiling = 5_000_000

	fname := "feed.md"
	if asJSON {
		fname = "feed.json"
	}
	zipName := "task-" + taskID + "-feed.zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+zipName+`"`)
	flusher, _ := w.(http.Flusher)
	zw := zip.NewWriter(w)
	fw, err := zw.Create(fname)
	if err != nil {
		zw.Close()
		return
	}

	var after, lastID int64
	var count int

	if asJSON {
		io.WriteString(fw, "{\n  \"task\": ")
		taskObj, _ := json.Marshal(map[string]any{
			"id":          t.ID,
			"name":        t.Name,
			"description": t.Description,
			"goal":        t.Goal,
			"status":      status,
		})
		fw.Write(taskObj)
		io.WriteString(fw, ",\n  \"steps\": [")
		first := true
		for {
			items, hasMore, err := t.Store.ActivityFeedPage(after, pageSize)
			if err != nil {
				break // headers/body already streaming; stop rather than corrupt status
			}
			for _, a := range items {
				b, _ := json.Marshal(feedStepJSON(a))
				if !first {
					io.WriteString(fw, ",")
				}
				first = false
				io.WriteString(fw, "\n    ")
				fw.Write(b)
				lastID = a.ID
				count++
			}
			if len(items) == 0 || !hasMore {
				break
			}
			after = items[len(items)-1].ID
			if flusher != nil {
				flusher.Flush()
			}
			if count >= stepCeiling {
				break
			}
		}
		io.WriteString(fw, "\n  ],\n  \"findings\": ")
		fb, _ := json.Marshal(feedFindingsJSON(findings))
		fw.Write(fb)
		fmt.Fprintf(fw, ",\n  \"next_after\": %d,\n  \"has_more\": false,\n  \"step_count\": %d,\n  \"generated_at\": %q\n}\n",
			lastID, count, time.Now().UTC().Format(time.RFC3339))
	} else {
		name := t.Name
		if name == "" {
			name = t.ID
		}
		fmt.Fprintf(fw, "# 任务执行记录 · %s\n\n", name)
		fmt.Fprintf(fw, "- 任务 ID：`%s`\n- 状态：%s\n", t.ID, status)
		if t.Goal != "" {
			fmt.Fprintf(fw, "- 目标：%s\n", t.Goal)
		}
		if t.Description != "" {
			fmt.Fprintf(fw, "- 描述：%s\n", t.Description)
		}
		io.WriteString(fw, "\n")
		if len(findings) > 0 {
			fmt.Fprintf(fw, "## 已确认 / 候选漏洞（%d）\n\n", len(findings))
			io.WriteString(fw, "| 严重度 | 名称 | 类型 | 状态 |\n|---|---|---|---|\n")
			for _, f := range findings {
				nm := f.Name
				if nm == "" {
					nm = f.VulnClass
				}
				fmt.Fprintf(fw, "| %s | %s | %s | %s |\n",
					mdCell(f.Severity), mdCell(nm), mdCell(f.VulnClass), mdCell(f.Status))
			}
			io.WriteString(fw, "\n")
		}
		io.WriteString(fw, "## 执行步骤\n\n")
		for {
			items, hasMore, err := t.Store.ActivityFeedPage(after, pageSize)
			if err != nil {
				break
			}
			for _, a := range items {
				head := "step"
				if a.Kind != "" {
					head = a.Kind
				}
				if a.Tool != "" {
					head += " · " + a.Tool
				}
				worker := a.Worker
				if worker == "" {
					worker = "-"
				}
				flag := ""
				if a.IsError {
					flag = " ⚠️ 错误"
				}
				fmt.Fprintf(fw, "### [%d] %s（%s）%s\n\n", a.ID, head, worker, flag)
				if a.Summary != "" {
					fmt.Fprintf(fw, "%s\n\n", a.Summary)
				}
				if a.Detail != "" {
					d := a.Detail
					if len(d) > 8000 {
						d = d[:8000] + "\n…（截断，完整内容见 JSON 格式）"
					}
					fmt.Fprintf(fw, "```\n%s\n```\n\n", d)
				}
				lastID = a.ID
				count++
			}
			if len(items) == 0 || !hasMore {
				break
			}
			after = items[len(items)-1].ID
			if flusher != nil {
				flusher.Flush()
			}
			if count >= stepCeiling {
				break
			}
		}
		io.WriteString(fw, "---\n\n")
		fmt.Fprintf(fw, "共 %d 条步骤。已到当前最新一步（游标 `after=%d`）。任务继续运行后，用该游标增量拉取新步骤。\n", count, lastID)
	}

	_ = zw.Close()
	if flusher != nil {
		flusher.Flush()
	}
}

func feedStepJSON(a db.Activity) map[string]any {
	m := map[string]any{
		"seq": a.ID,
		"ts":  rfc3339(a.CreatedAt),
	}
	if a.Worker != "" {
		m["worker"] = a.Worker
	}
	if a.Kind != "" {
		m["kind"] = a.Kind
	}
	if a.Tool != "" {
		m["tool"] = a.Tool
	}
	if a.IsError {
		m["is_error"] = true
	}
	if a.Summary != "" {
		m["summary"] = a.Summary
	}
	if a.Detail != "" {
		m["detail"] = a.Detail
	}
	if len(a.Metadata) > 0 {
		m["metadata"] = json.RawMessage(a.Metadata)
	}
	return m
}

func feedFindingsJSON(fs []*db.DBFinding) []map[string]any {
	out := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		out = append(out, map[string]any{
			"id":        f.ID,
			"name":      f.Name,
			"vulnclass": f.VulnClass,
			"severity":  f.Severity,
			"status":    f.Status,
			"summary":   f.Summary,
		})
	}
	return out
}

// renderFeedMarkdown lays the feed out as a single Markdown document an LLM agent can
// read top-to-bottom: task header, findings table, then each step in order.
func renderFeedMarkdown(t *Task, status string, fs []*db.DBFinding, items []db.Activity, next int64, hasMore bool) string {
	var b strings.Builder
	name := t.Name
	if name == "" {
		name = t.ID
	}
	fmt.Fprintf(&b, "# 任务执行记录 · %s\n\n", name)
	fmt.Fprintf(&b, "- 任务 ID：`%s`\n- 状态：%s\n", t.ID, status)
	if t.Goal != "" {
		fmt.Fprintf(&b, "- 目标：%s\n", t.Goal)
	}
	if t.Description != "" {
		fmt.Fprintf(&b, "- 描述：%s\n", t.Description)
	}
	b.WriteString("\n")

	if len(fs) > 0 {
		fmt.Fprintf(&b, "## 已确认 / 候选漏洞（%d）\n\n", len(fs))
		b.WriteString("| 严重度 | 名称 | 类型 | 状态 |\n|---|---|---|---|\n")
		for _, f := range fs {
			nm := f.Name
			if nm == "" {
				nm = f.VulnClass
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				mdCell(f.Severity), mdCell(nm), mdCell(f.VulnClass), mdCell(f.Status))
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## 执行步骤（%d 条）\n\n", len(items))
	for _, a := range items {
		head := "step"
		if a.Kind != "" {
			head = a.Kind
		}
		if a.Tool != "" {
			head += " · " + a.Tool
		}
		worker := a.Worker
		if worker == "" {
			worker = "-"
		}
		flag := ""
		if a.IsError {
			flag = " ⚠️ 错误"
		}
		fmt.Fprintf(&b, "### [%d] %s（%s）%s\n\n", a.ID, head, worker, flag)
		if a.Summary != "" {
			fmt.Fprintf(&b, "%s\n\n", a.Summary)
		}
		if a.Detail != "" {
			d := a.Detail
			if len(d) > 8000 {
				d = d[:8000] + "\n…（截断，完整内容见 JSON 格式）"
			}
			fmt.Fprintf(&b, "```\n%s\n```\n\n", d)
		}
	}

	b.WriteString("---\n\n")
	if hasMore {
		fmt.Fprintf(&b, "还有更多步骤。用 `?after=%d` 继续拉取下一页。\n", next)
	} else {
		fmt.Fprintf(&b, "已到当前最新一步（游标 `after=%d`）。任务继续运行后，用该游标增量拉取新步骤。\n", next)
	}
	return b.String()
}

// mdCell escapes pipes/newlines so a cell can't break the Markdown table.
func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return strings.TrimSpace(s)
}
