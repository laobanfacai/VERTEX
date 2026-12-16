package agent

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	actool "wsartex/norma/tool"
)

// authz_matrix drives the C3 越权 (BOLA/BFLA) surface instead of only advising
// it: the read-only server authz-surface endpoint lists candidate object-scoped
// endpoints, and this tool actually *confirms* a cross-identity authorization
// break by replaying one same-origin read under two established identities (and
// optionally anonymous), then comparing responses. It reuses session_login's
// task-scoped named sessions. It never returns response bodies or Cookie values
// — only status, byte size, content-type, and a body-similarity ratio — so a
// confirmed break is reported with report_finding separately.
//
// Methods are restricted to safe, read-only verbs (GET/HEAD/OPTIONS): BOLA/BFLA
// detection is fundamentally about *reading* another principal's object or a
// privileged function, and keeping it side-effect-free makes the paired probe
// safe to run broadly. State-changing authorization (POST/PUT/DELETE) is left to
// the operator via http_request and is intentionally out of scope here.

type authzProbe struct {
	Identity    string `json:"identity"`
	Session     string `json:"session,omitempty"`
	Status      int    `json:"status"`
	Bytes       int    `json:"bytes"`
	ContentType string `json:"content_type,omitempty"`
	Error       string `json:"error,omitempty"`
	body        []byte // internal only; never serialized
	ok          bool
}

func (t *ToolSet) runAuthzProbe(ctx context.Context, endpoint *url.URL, host, method, session, identity string) authzProbe {
	p := authzProbe{Identity: identity, Session: session}
	jar, err := t.cookieJarFor(session, host)
	if err != nil {
		p.Error = err.Error()
		return p
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), nil)
	if err != nil {
		p.Error = err.Error()
		return p
	}
	client, err := t.newHTTPClient(20 * time.Second)
	if err != nil {
		p.Error = err.Error()
		return p
	}
	client.Jar = jar
	resp, err := client.Do(req)
	defer client.CloseIdleConnections()
	if err != nil {
		p.Error = err.Error()
		return p
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAgentHTTPBody+1))
	if err != nil {
		p.Error = err.Error()
		return p
	}
	if len(b) > maxAgentHTTPBody {
		b = b[:maxAgentHTTPBody]
	}
	p.Status = resp.StatusCode
	p.Bytes = len(b)
	p.ContentType = resp.Header.Get("Content-Type")
	p.body = b
	p.ok = true
	return p
}

// bodyShingles returns a bounded set of rolling k-byte shingle hashes, sampled
// with a stride so even a 256 KiB body yields a small, comparable set.
func bodyShingles(b []byte) map[uint64]struct{} {
	const k = 16
	const cap = 2048
	set := make(map[uint64]struct{})
	if len(b) < k {
		h := fnv.New64a()
		h.Write(b)
		set[h.Sum64()] = struct{}{}
		return set
	}
	windows := len(b) - k + 1
	stride := 1
	if windows > cap {
		stride = windows / cap
	}
	for i := 0; i+k <= len(b); i += stride {
		h := fnv.New64a()
		h.Write(b[i : i+k])
		set[h.Sum64()] = struct{}{}
	}
	return set
}

// bodySimilarity is the Jaccard similarity of two bodies' shingle sets (0..1).
func bodySimilarity(a, b []byte) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	sa, sb := bodyShingles(a), bodyShingles(b)
	inter := 0
	for h := range sa {
		if _, ok := sb[h]; ok {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 1
	}
	return float64(inter) / float64(union)
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func httpOK(status int) bool { return status >= 200 && status < 300 }

// classifyAuthz turns a paired baseline/control(/anonymous) probe into a verdict.
// baseline is the object's owner / higher-privilege identity; control is a
// different principal (another user or a lower-privilege account). A high-
// similarity 2xx from control means it is reading the owner's object (BOLA); a
// high-similarity 2xx from anonymous means the endpoint is unauthenticated
// (BFLA / missing authn); a 401/403/404 on control is a passing negative
// control.
func classifyAuthz(baseline, control authzProbe, anon *authzProbe) (verdict, confidence string, simControl, simAnon float64, reasons []string) {
	simControl = bodySimilarity(baseline.body, control.body)
	if anon != nil {
		simAnon = bodySimilarity(baseline.body, anon.body)
	}
	if baseline.Session != "" && control.Session != "" && baseline.Session == control.Session {
		reasons = append(reasons, "baseline_session 与 control_session 相同，无法测试横向越权；请用两个不同身份")
	}
	if !httpOK(baseline.Status) {
		reasons = append(reasons, "属主/基线会话未取得 2xx（status="+itoa(baseline.Status)+"），无法作为对照基线；确认 baseline_session 已登录且该对象属于它")
		return "inconclusive_baseline_not_2xx", "low", simControl, simAnon, reasons
	}
	if anon != nil && anon.ok && httpOK(anon.Status) && simAnon >= 0.85 {
		reasons = append(reasons, "匿名(无 Cookie)请求取得与属主高度相似的响应(相似度≥0.85)，疑似未鉴权暴露/功能级越权(BFLA)")
		return "likely_unauth_access", "high", simControl, simAnon, reasons
	}
	if httpOK(control.Status) {
		switch {
		case simControl >= 0.9:
			reasons = append(reasons, "对照身份取得与属主高度相似的响应(相似度≥0.9)，疑似横向越权 BOLA：他人身份读到属主对象")
			return "likely_bola", "high", simControl, simAnon, reasons
		case simControl >= 0.5:
			reasons = append(reasons, "对照身份同为 2xx 且响应部分相似(0.5–0.9)：可能双方都有权，或返回了对照自身对象，需人工/评测核对内容后再定性")
			return "possible_bola_review", "medium", simControl, simAnon, reasons
		default:
			reasons = append(reasons, "对照身份 2xx 但响应差异大：更可能是其自身资源或通用页面，越权证据弱")
			return "control_sees_distinct", "low", simControl, simAnon, reasons
		}
	}
	switch control.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		reasons = append(reasons, "对照身份被 401/403 拒绝：负向对照通过，该端点对象级鉴权生效")
		return "authz_enforced", "high", simControl, simAnon, reasons
	case http.StatusNotFound:
		reasons = append(reasons, "对照身份 404：常见于对象级隔离(不存在即拒绝)，通常为正确行为")
		return "authz_enforced_404", "medium", simControl, simAnon, reasons
	default:
		reasons = append(reasons, "对照身份返回非 2xx/401/403/404(status="+itoa(control.Status)+")，需结合业务语义判断")
		return "inconclusive_control_status", "low", simControl, simAnon, reasons
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (t *ToolSet) authzMatrix() actool.CoreTool {
	return readTool("authz_matrix", "用两个已建立的身份对同一只读端点做成对对照，驱动 BOLA/BFLA 越权判定（配合 session_login 先建会话）。origin 固定取资产，path 仅同源相对路径，仅 GET/HEAD/OPTIONS（不做状态变更）。baseline_session=属主/高权身份，control_session=他人/低权身份，默认再加一次匿名探测。只返回状态码、字节数、Content-Type 与响应体相似度，不回显响应体或 Cookie。likely_bola/likely_unauth_access 为高置信越权信号，请再用 report_finding 登记并附证据。",
		obj(map[string]any{
			"asset_id":          idp("本任务范围内、具有 URL 的 service 资产 ID"),
			"path":              str("同源相对路径，例如 /api/orders/1024；不能包含 scheme、host 或反斜杠"),
			"method":            map[string]any{"type": "string", "enum": []string{"GET", "HEAD", "OPTIONS"}, "description": "只读方法，默认 GET"},
			"baseline_session":  str("属主/高权身份的任务内会话名（先用 session_login 建立）"),
			"control_session":   str("对照身份（他人账号或低权账号）的任务内会话名"),
			"include_anonymous": map[string]any{"type": "boolean", "description": "是否追加匿名(无 Cookie)探测，默认 true"},
		}, "asset_id", "path", "baseline_session", "control_session"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("authz_matrix 仅在具备任务与资产范围上下文时可用"), nil
			}
			var a struct {
				AssetID          int64  `json:"asset_id"`
				Path             string `json:"path"`
				Method           string `json:"method"`
				BaselineSession  string `json:"baseline_session"`
				ControlSession   string `json:"control_session"`
				IncludeAnonymous *bool  `json:"include_anonymous"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			a.BaselineSession = strings.TrimSpace(a.BaselineSession)
			a.ControlSession = strings.TrimSpace(a.ControlSession)
			if a.BaselineSession == "" || a.ControlSession == "" {
				return actool.Errorf("baseline_session 与 control_session 均必填"), nil
			}
			assets, err := t.as.GetByIDsInScope(t.taskID, []int64{a.AssetID})
			if err != nil {
				return actool.Errorf("资产范围校验失败: " + err.Error()), nil
			}
			if len(assets) != 1 || assets[0].URL == "" {
				return actool.Errorf("asset_id 必须是本任务范围内且具有 URL 的 service 资产"), nil
			}
			base, err := url.Parse(assets[0].URL)
			if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
				return actool.Errorf("资产 URL 无效"), nil
			}
			rel, err := parseSameOriginPath(a.Path)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			base.Path, base.RawPath, base.RawQuery, base.Fragment, base.User = "", "", "", "", nil
			endpoint := base.ResolveReference(rel)
			method := strings.ToUpper(strings.TrimSpace(a.Method))
			if method == "" {
				method = http.MethodGet
			}
			if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
				return actool.Errorf("authz_matrix 仅允许只读方法 GET/HEAD/OPTIONS"), nil
			}
			host := base.Hostname()

			baseline := t.runAuthzProbe(ctx, endpoint, host, method, a.BaselineSession, "baseline")
			control := t.runAuthzProbe(ctx, endpoint, host, method, a.ControlSession, "control")
			var anon *authzProbe
			includeAnon := a.IncludeAnonymous == nil || *a.IncludeAnonymous
			if includeAnon {
				p := t.runAuthzProbe(ctx, endpoint, host, method, "", "anonymous")
				anon = &p
			}

			if baseline.Error != "" || control.Error != "" {
				return jsonResult(map[string]any{
					"asset_id": a.AssetID, "method": method, "path": rel.String(),
					"baseline": baseline, "control": control, "anonymous": anon,
					"verdict": "probe_error", "confidence": "low",
					"note": "成对探测中有请求失败，无法判定；请检查会话是否已建立、路径是否同源可达。",
				})
			}

			verdict, confidence, simControl, simAnon, reasons := classifyAuthz(baseline, control, anon)
			out := map[string]any{
				"asset_id":           a.AssetID,
				"method":             method,
				"path":               rel.String(),
				"baseline":           baseline,
				"control":            control,
				"similarity_control": round3(simControl),
				"verdict":            verdict,
				"confidence":         confidence,
				"reasons":            reasons,
				"note":               "基于成对身份对照的启发式判定；仅返回状态码/字节数/相似度，不回显响应体或 Cookie。likely_bola / likely_unauth_access 请再以 report_finding 登记并附证据。",
			}
			if anon != nil {
				out["anonymous"] = anon
				out["similarity_anonymous"] = round3(simAnon)
			}
			return jsonResult(out)
		})
}
