package server

// PoC / 复现脚本生成器。
//
// 拿一条 finding 的抓包证据（优先 role=request 的快照，其 ReqHead 是原始 HTTP
// 请求头 + 可选 body），确定性地渲染成可运行的复现脚本：curl / python-requests /
// 原始 HTTP 报文。没有抓包时退化为从 Evidence/Summary 里正则抽取 URL，生成一个
// 最小 GET 骨架并标注需人工补全。
//
// 两种模式只改顶部横幅与安全注释，不改请求本身：
//   verify     — 按抓包原样复现，仅确认漏洞是否存在（默认）
//   destructive— 可能对目标造成实际更改，仅授权范围内运行
//
// 纯离线字符串处理，不发起任何网络请求。

import (
	"bufio"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"wsartex/db"
)

var pocURLPattern = regexp.MustCompile(`(?i)https?://[^\s"'<>）)，,]+`)

type pocRequest struct {
	Method  string
	URL     string
	Headers [][2]string
	Body    string
	Derived bool // true = 从文本推断而非抓包
}

// GET /api/exploration/findings/{id}/poc?format=curl|python|http&mode=verify|destructive
func (s *Server) findingPoC(w http.ResponseWriter, r *http.Request) {
	id := int64(atoiDefault(r.PathValue("id"), 0))
	if id <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if f == nil {
		writeErr(w, 404, "finding not found")
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	switch format {
	case "python", "http":
	default:
		format = "curl"
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode != "destructive" {
		mode = "verify"
	}

	// 收集一个代表性请求：优先 role=request 且有 ReqHead 的快照。
	var req *pocRequest
	if traffic, terr := s.m.pg.GetFindingTraffic(s.ctx, id); terr == nil && traffic != nil {
		req = pickPoCRequest(traffic.Bindings)
	}
	if req == nil {
		req = derivePoCRequest(f.Evidence, f.Summary)
	}

	label := strings.TrimSpace(f.Name)
	if label == "" {
		label = strings.TrimSpace(f.VulnClass)
	}

	script := renderPoC(format, mode, label, f.VulnClass, f.Severity, req)
	lang := map[string]string{"curl": "bash", "python": "python", "http": "http"}[format]
	writeJSON(w, 200, map[string]any{
		"format":   format,
		"mode":     mode,
		"language": lang,
		"derived":  req.Derived,
		"source":   script,
	})
}

// pickPoCRequest 从绑定里选出最适合复现的请求快照并解析成 pocRequest。
func pickPoCRequest(bindings []db.FindingTrafficBinding) *pocRequest {
	var chosen *db.FindingTrafficBinding
	for i := range bindings {
		b := &bindings[i]
		if strings.TrimSpace(b.Snapshot.ReqHead) == "" {
			continue
		}
		if strings.EqualFold(b.Role, "request") {
			chosen = b
			break
		}
		if chosen == nil {
			chosen = b
		}
	}
	if chosen == nil {
		return nil
	}
	return parseReqHead(chosen.Snapshot.ReqHead, chosen.Snapshot.URL, chosen.Snapshot.Method)
}

// parseReqHead 解析原始请求头（请求行 + header 行 + 空行 + 可选 body），
// 结合快照 URL 补全 scheme/host。
func parseReqHead(reqHead, snapURL, snapMethod string) *pocRequest {
	out := &pocRequest{Method: strings.ToUpper(strings.TrimSpace(snapMethod))}
	sc := bufio.NewScanner(strings.NewReader(reqHead))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)

	var path string
	first := true
	inBody := false
	var body strings.Builder
	for sc.Scan() {
		line := sc.Text()
		if inBody {
			body.WriteString(line)
			body.WriteString("\n")
			continue
		}
		if first {
			first = false
			// METHOD PATH HTTP/1.1
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if out.Method == "" {
					out.Method = strings.ToUpper(fields[0])
				}
				path = fields[1]
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			inBody = true
			continue
		}
		if i := strings.Index(line, ":"); i > 0 {
			k := strings.TrimSpace(line[:i])
			v := strings.TrimSpace(line[i+1:])
			out.Headers = append(out.Headers, [2]string{k, v})
		}
	}
	out.Body = strings.TrimRight(body.String(), "\n")
	if out.Method == "" {
		out.Method = "GET"
	}
	out.URL = composeURL(snapURL, path, out.Headers)
	return out
}

// composeURL 拼出绝对 URL：优先用快照 URL；若快照只有 host 而请求行带绝对 path，
// 则用 scheme+host+path。
func composeURL(snapURL, path string, headers [][2]string) string {
	snapURL = strings.TrimSpace(snapURL)
	path = strings.TrimSpace(path)
	if path == "" || strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		if path != "" {
			return path
		}
		return snapURL
	}
	if snapURL == "" {
		return path
	}
	u, err := url.Parse(snapURL)
	if err != nil || u.Host == "" {
		return snapURL
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	host := u.Host
	// 请求行 path 优先于快照 path（快照 URL 可能已带 query，用请求行更贴近原始）。
	if strings.HasPrefix(path, "/") {
		return scheme + "://" + host + path
	}
	return snapURL
}

// derivePoCRequest 没有抓包时从文本抽取 URL，生成最小 GET 骨架。
func derivePoCRequest(evidence, summary string) *pocRequest {
	text := evidence + "\n" + summary
	u := pocURLPattern.FindString(text)
	u = strings.TrimRight(u, ".,;:)]}'\"")
	if u == "" {
		u = "https://TARGET/PATH"
	}
	return &pocRequest{Method: "GET", URL: u, Derived: true}
}

func renderPoC(format, mode, label, vulnClass, severity string, req *pocRequest) string {
	var b strings.Builder
	banner := pocBanner(mode)
	comment := "#"
	title := fmt.Sprintf("%s PoC — %s", strings.ToUpper(ifEmpty(vulnClass, "FINDING")), ifEmpty(label, "(未命名)"))

	writeHeader := func(prefix string) {
		fmt.Fprintf(&b, "%s %s\n", prefix, title)
		if severity != "" {
			fmt.Fprintf(&b, "%s 严重度: %s\n", prefix, severity)
		}
		fmt.Fprintf(&b, "%s %s\n", prefix, banner)
		if req.Derived {
			fmt.Fprintf(&b, "%s 注意: 本漏洞无抓包证据, 下方请求为从描述推断的骨架, 需人工补全参数/payload.\n", prefix)
		}
		b.WriteString(prefix + "\n")
	}

	switch format {
	case "python":
		writeHeader(comment)
		b.WriteString("import requests\n\n")
		fmt.Fprintf(&b, "url = %s\n", pyStr(req.URL))
		if len(req.Headers) > 0 {
			b.WriteString("headers = {\n")
			for _, h := range req.Headers {
				fmt.Fprintf(&b, "    %s: %s,\n", pyStr(h[0]), pyStr(h[1]))
			}
			b.WriteString("}\n")
		} else {
			b.WriteString("headers = {}\n")
		}
		if req.Body != "" {
			fmt.Fprintf(&b, "data = %s\n", pyStr(req.Body))
			fmt.Fprintf(&b, "\nr = requests.request(%s, url, headers=headers, data=data, timeout=15, verify=False)\n", pyStr(req.Method))
		} else {
			fmt.Fprintf(&b, "\nr = requests.request(%s, url, headers=headers, timeout=15, verify=False)\n", pyStr(req.Method))
		}
		b.WriteString("print(r.status_code)\nprint(r.text[:2000])\n")

	case "http":
		writeHeader(comment)
		u, _ := url.Parse(req.URL)
		pathq := "/"
		host := ""
		if u != nil {
			host = u.Host
			pathq = u.RequestURI()
			if pathq == "" {
				pathq = "/"
			}
		}
		fmt.Fprintf(&b, "%s %s HTTP/1.1\n", req.Method, pathq)
		hasHost := false
		for _, h := range req.Headers {
			if strings.EqualFold(h[0], "host") {
				hasHost = true
			}
		}
		if !hasHost && host != "" {
			fmt.Fprintf(&b, "Host: %s\n", host)
		}
		for _, h := range req.Headers {
			fmt.Fprintf(&b, "%s: %s\n", h[0], h[1])
		}
		b.WriteString("\n")
		if req.Body != "" {
			b.WriteString(req.Body)
			b.WriteString("\n")
		}

	default: // curl
		writeHeader(comment)
		b.WriteString("curl -i -sk \\\n")
		fmt.Fprintf(&b, "  -X %s %s", shQuote(req.Method), shQuote(req.URL))
		for _, h := range req.Headers {
			// 跳过会让 curl 自动处理或冲突的头。
			if strings.EqualFold(h[0], "content-length") {
				continue
			}
			fmt.Fprintf(&b, " \\\n  -H %s", shQuote(h[0]+": "+h[1]))
		}
		if req.Body != "" {
			fmt.Fprintf(&b, " \\\n  --data-raw %s", shQuote(req.Body))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func pocBanner(mode string) string {
	if mode == "destructive" {
		return "⚠ 破坏性模式: 此脚本可能对目标造成实际更改, 仅在明确授权范围内运行."
	}
	return "验证模式: 按抓包原样复现, 仅用于确认漏洞是否存在."
}

func ifEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// shQuote 把字符串安全包进单引号的 shell 字面量。
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// pyStr 渲染一个 Python 字符串字面量。
func pyStr(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return "\"" + r.Replace(s) + "\""
}

// ── B1 PoC 自动验证（离线一致性/就绪度核验）────────────────────────────────
//
// PoC 生成即核验：不发请求，而是对生成用的请求做确定性的「就绪度」检查——是否基于真实抓包、
// 方法/URL/载荷是否齐备、是否包含可复现的注入特征。给出一个可/不可自动复现的判定与缺口清单，
// 把「生成即跑一遍确认」的闭环中可离线完成的部分前移（真实发包仍由引擎在授权范围内驱动）。
//
// GET /api/exploration/findings/{id}/poc-verify
func (s *Server) findingPoCVerify(w http.ResponseWriter, r *http.Request) {
	id := int64(atoiDefault(r.PathValue("id"), 0))
	if id <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if f == nil {
		writeErr(w, 404, "finding not found")
		return
	}
	var req *pocRequest
	if traffic, terr := s.m.pg.GetFindingTraffic(s.ctx, id); terr == nil && traffic != nil {
		req = pickPoCRequest(traffic.Bindings)
	}
	fromCapture := req != nil
	if req == nil {
		req = derivePoCRequest(f.Evidence, f.Summary)
	}

	type check struct {
		Name string `json:"name"`
		Pass bool   `json:"pass"`
		Hint string `json:"hint"`
	}
	checks := []check{}
	add := func(n string, pass bool, hint string) { checks = append(checks, check{n, pass, hint}) }

	add("基于真实抓包", fromCapture, "无抓包时 PoC 从文本推断，复现可信度低，建议重扫以捕获请求")
	add("请求方法完整", strings.TrimSpace(req.Method) != "", "缺少 HTTP 方法")
	hasURL := strings.TrimSpace(req.URL) != ""
	add("目标 URL 完整", hasURL, "缺少完整 URL（scheme/host/path）")
	hasInjMark := false
	blob := strings.ToLower(req.URL + " " + req.Body)
	for _, m := range []string{"'", "\"", "../", "<script", "${", "union", "sleep(", "| ", ";", "or 1=1", "jndi:"} {
		if strings.Contains(blob, strings.ToLower(m)) {
			hasInjMark = true
			break
		}
	}
	add("含可复现的注入特征", hasInjMark, "请求中未见明显 payload 特征，可能需手工补全触发点")

	pass := 0
	for _, c := range checks {
		if c.Pass {
			pass++
		}
	}
	verdict := "ready"      // 可自动复现
	switch {
	case !fromCapture || !hasURL:
		verdict = "manual"  // 需人工补全后才能复现
	case pass < len(checks):
		verdict = "partial" // 可尝试，但有缺口
	}
	writeJSON(w, 200, map[string]any{
		"finding_id":   id,
		"verdict":      verdict,
		"from_capture": fromCapture,
		"checks":       checks,
		"passed":       pass,
		"total":        len(checks),
		"note":         "离线就绪度核验；真实发包验证由引擎在授权范围内驱动，修复后可据此一键复测。",
	})
}
