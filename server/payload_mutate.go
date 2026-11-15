package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Payload Lab (#12 payload 变异). Deterministic, offline payload transforms that
// help a tester produce WAF/filter-bypass variants of a single payload. No AI, no
// network: every variant is a pure string transform of the input, grouped by the
// evasion idea behind it, so the same input always yields the same set.

type payloadMutateReq struct {
	Payload string `json:"payload"`
	Context string `json:"context"` // optional hint: url | html | sql | shell | json (affects which groups are emphasized, not correctness)
}

type payloadVariant struct {
	Technique string `json:"technique"`
	Group     string `json:"group"`
	Payload   string `json:"payload"`
	Note      string `json:"note,omitempty"`
}

func (s *Server) payloadMutate(w http.ResponseWriter, r *http.Request) {
	var req payloadMutateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "无效的请求体")
		return
	}
	p := req.Payload
	if strings.TrimSpace(p) == "" {
		writeJSON(w, 200, map[string]any{"variants": []payloadVariant{}})
		return
	}
	if len(p) > 4096 {
		p = p[:4096]
	}
	writeJSON(w, 200, map[string]any{"variants": mutatePayload(p)})
}

func mutatePayload(p string) []payloadVariant {
	out := []payloadVariant{}
	add := func(group, tech, val, note string) {
		if val == "" || val == p {
			return
		}
		out = append(out, payloadVariant{Technique: tech, Group: group, Payload: val, Note: note})
	}

	// ---- Encoding ----
	add("编码", "URL 编码", url.QueryEscape(p), "每个特殊字符 %XX")
	add("编码", "URL 双重编码", url.QueryEscape(url.QueryEscape(p)), "绕过只解码一次的过滤")
	add("编码", "全量百分号编码", percentEncodeAll(p), "连字母也编码，绕过关键字匹配")
	add("编码", "HTML 实体（十进制）", htmlEntities(p, false), "适用于 HTML 上下文")
	add("编码", "HTML 实体（十六进制）", htmlEntities(p, true), "适用于 HTML 上下文")
	add("编码", "Unicode \\u 转义", unicodeEscape(p), "适用于 JSON / JS 字符串")
	add("编码", "Base64", base64.StdEncoding.EncodeToString([]byte(p)), "配合 atob() / base64 解码点使用")

	// ---- Case ----
	add("大小写", "全大写", strings.ToUpper(p), "绕过大小写敏感的黑名单")
	add("大小写", "全小写", strings.ToLower(p), "")
	add("大小写", "交替大小写", alternatingCase(p), "绕过简单关键字正则")

	// ---- Whitespace ----
	add("空白", "空格→Tab", strings.ReplaceAll(p, " ", "\t"), "")
	add("空白", "空格→换行", strings.ReplaceAll(p, " ", "\n"), "")
	add("空白", "空格→注释 /**/", strings.ReplaceAll(p, " ", "/**/"), "SQL 中以内联注释代替空格")
	add("空白", "空格→+", strings.ReplaceAll(p, " ", "+"), "URL 查询串中 + 表示空格")

	// ---- SQL ----
	if looksSQL(p) {
		add("SQL", "内联注释打断关键字", sqlCommentBreak(p), "如 SEL/**/ECT，绕过关键字黑名单")
		add("SQL", "尾部注释", p+"-- -", "闭合后续语句")
		add("SQL", "版本内联注释", "/*!"+p+"*/", "MySQL 可执行内联注释")
	}

	// ---- XSS / HTML ----
	if looksHTML(p) {
		add("XSS", "标签内大小写混淆", caseTags(p), "如 <ScRiPt>")
		add("XSS", "事件属性空白变形", strings.ReplaceAll(p, "=", "\t=\t"), "属性等号两侧插空白")
	}

	// ---- Shell ----
	if looksShell(p) {
		add("命令注入", "变量拼接", shellConcat(p), "如 c''at，绕过命令名匹配")
		add("命令注入", "IFS 替代空格", strings.ReplaceAll(p, " ", "${IFS}"), "绕过空格过滤")
	}

	return out
}

func percentEncodeAll(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func htmlEntities(s string, hex bool) string {
	var b strings.Builder
	for _, r := range s {
		if hex {
			fmt.Fprintf(&b, "&#x%x;", r)
		} else {
			fmt.Fprintf(&b, "&#%d;", r)
		}
	}
	return b.String()
}

func unicodeEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		fmt.Fprintf(&b, "\\u%04x", r)
	}
	return b.String()
}

func alternatingCase(s string) string {
	var b strings.Builder
	upper := true
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			if upper {
				b.WriteString(strings.ToUpper(string(r)))
			} else {
				b.WriteString(strings.ToLower(string(r)))
			}
			upper = !upper
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sqlCommentBreak(s string) string {
	// Insert /**/ after the first 3 letters of each run of letters >=4 long.
	var b strings.Builder
	run := 0
	for i, r := range s {
		isAlpha := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if isAlpha {
			run++
			b.WriteRune(r)
			if run == 3 {
				// peek: only break if the word continues
				if i+1 < len(s) {
					next := rune(s[i+1])
					if next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' {
						b.WriteString("/**/")
					}
				}
			}
		} else {
			run = 0
			b.WriteRune(r)
		}
	}
	return b.String()
}

func caseTags(s string) string {
	// Alternate case only inside <...>.
	var b strings.Builder
	inTag := false
	upper := true
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
			b.WriteRune(r)
		case '>':
			inTag = false
			b.WriteRune(r)
		default:
			if inTag && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
				if upper {
					b.WriteString(strings.ToUpper(string(r)))
				} else {
					b.WriteString(strings.ToLower(string(r)))
				}
				upper = !upper
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func shellConcat(s string) string {
	// Insert '' after the first character of the first word.
	for i, r := range s {
		if r == ' ' {
			break
		}
		if i == 0 {
			continue
		}
		return s[:i] + "''" + s[i:]
	}
	return s
}

func looksSQL(s string) bool {
	u := strings.ToUpper(s)
	for _, kw := range []string{"SELECT", "UNION", "OR ", "AND ", "' ", "--", "/*", "INSERT", "FROM", "WHERE", "SLEEP(", "1=1"} {
		if strings.Contains(u, kw) {
			return true
		}
	}
	return false
}

func looksHTML(s string) bool {
	return strings.Contains(s, "<") && strings.Contains(s, ">")
}

func looksShell(s string) bool {
	for _, c := range []string{";", "|", "&&", "`", "$(", "cat ", "whoami", "id;", "/bin/", "wget ", "curl "} {
		if strings.Contains(s, c) {
			return true
		}
	}
	return false
}
