package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"wsartex/db"
	actool "wsartex/norma/tool"
)

const maxAgentHTTPBody = 256 * 1024

func (t *ToolSet) newHTTPClient(timeout time.Duration) (*http.Client, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("默认 HTTP transport 类型不受支持")
	}
	transport := base.Clone()
	if t.httpProxyAddr != "" {
		proxyURL, err := url.Parse(t.httpProxyAddr)
		if err != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
			return nil, fmt.Errorf("HTTP 出口代理地址无效")
		}
		switch strings.ToLower(proxyURL.Scheme) {
		case "http", "https", "socks5":
		default:
			return nil, fmt.Errorf("HTTP 出口代理仅支持 http/https/socks5")
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	if t.httpProxyCACert != "" {
		pem, err := os.ReadFile(t.httpProxyCACert)
		if err != nil {
			return nil, fmt.Errorf("读取流量代理 CA 失败: %w", err)
		}
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("流量代理 CA 文件无有效证书")
		}
		tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
		if transport.TLSClientConfig != nil {
			tlsConfig = transport.TLSClientConfig.Clone()
			tlsConfig.RootCAs = roots
		}
		transport.TLSClientConfig = tlsConfig
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func parseSameOriginPath(raw string) (*url.URL, error) {
	path := strings.TrimSpace(raw)
	if path == "" || !strings.HasPrefix(path, "/") || strings.Contains(path, "\\") {
		return nil, fmt.Errorf("path 必须是以 / 开头的同源路径")
	}
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" {
		return nil, fmt.Errorf("path 不能指定其他 origin")
	}
	return u, nil
}

func (t *ToolSet) httpRequest() actool.CoreTool {
	return writeTool("http_request", "对本任务范围内的 HTTP 服务发起原生请求。必须提供 task-scope 内的 service asset_id；URL origin 固定取资产记录，path 只能是相对路径。支持 GET/HEAD/OPTIONS/POST；不跟随重定向，不关闭 TLS 校验，响应最多读取 256 KiB。可选 session 使用任务隔离的持久 Cookie；不提供时请求无 Cookie 会话。Cookie 内容不会返回给模型或写入响应。POST 会触发写操作审查。",
		obj(map[string]any{
			"asset_id":     idp("本任务范围内、具有 URL 的 service 资产 ID"),
			"path":         str("同源相对路径，例如 /login；不能包含 scheme、host 或反斜杠"),
			"method":       map[string]any{"type": "string", "enum": []string{"GET", "HEAD", "OPTIONS", "POST"}, "description": "请求方法，默认 GET"},
			"body":         str("可选请求正文；仅 POST 使用，最大 32 KiB"),
			"content_type": str("POST 正文类型"),
			"session":      str("可选的任务内 Cookie 会话名；仅允许字母、数字、-、_，同名会话跨 Agent 运行复用"),
		}, "asset_id", "path"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("http_request 仅在具备任务与资产范围上下文时可用"), nil
			}
			var a struct {
				AssetID     int64  `json:"asset_id"`
				Path        string `json:"path"`
				Method      string `json:"method"`
				Body        string `json:"body"`
				ContentType string `json:"content_type"`
				Session     string `json:"session"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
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
			u, err := parseSameOriginPath(a.Path)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			base.Path = ""
			base.RawPath = ""
			base.RawQuery = ""
			base.Fragment = ""
			base.User = nil
			u = base.ResolveReference(u)
			method := strings.ToUpper(strings.TrimSpace(a.Method))
			if method == "" {
				method = http.MethodGet
			}
			if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions && method != http.MethodPost {
				return actool.Errorf("仅允许 GET/HEAD/OPTIONS/POST"), nil
			}
			if method != http.MethodPost && a.Body != "" {
				return actool.Errorf("只有 POST 可带正文"), nil
			}
			if len(a.Body) > 32*1024 {
				return actool.Errorf("正文超过 32 KiB 限制"), nil
			}
			req, err := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(a.Body))
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if method == http.MethodPost && a.ContentType != "" {
				req.Header.Set("Content-Type", a.ContentType)
			}
			jar, err := t.cookieJarFor(a.Session, base.Hostname())
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			client, err := t.newHTTPClient(20 * time.Second)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			client.Jar = jar
			resp, err := client.Do(req)
			defer client.CloseIdleConnections()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(io.LimitReader(resp.Body, maxAgentHTTPBody+1))
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			truncated := len(b) > maxAgentHTTPBody
			if truncated {
				b = b[:maxAgentHTTPBody]
			}
			headers := map[string]string{}
			for _, k := range []string{"Content-Type", "Location", "Server"} {
				if v := resp.Header.Values(k); len(v) > 0 {
					headers[k] = strings.Join(v, "; ")
				}
			}
			result := map[string]any{"asset_id": a.AssetID, "method": method, "url": u.String(), "status": resp.StatusCode, "headers": headers, "body": string(b), "truncated": truncated, "note": "此请求未自动绑定 traffic evidence；如需作为漏洞证据，请通过流量捕获/traffic 工具核验并登记。"}
			if strings.TrimSpace(a.Session) != "" {
				result["session"] = strings.TrimSpace(a.Session)
				if persisted, ok := jar.(*persistentCookieJar); ok {
					if saveErr := persisted.persistenceError(); saveErr != nil {
						result["session_persisted"] = false
						result["session_note"] = "Cookie 写入任务会话失败: " + saveErr.Error()
					} else {
						result["session_persisted"] = true
					}
				}
			}
			return jsonResult(result)
		})
}

// sessionLogin uses only credentials already attached to a task-scoped asset.
// The endpoint is constrained to that asset's origin, and neither credentials
// nor Set-Cookie values are returned in the tool result.
func (t *ToolSet) sessionLogin() actool.CoreTool {
	return writeTool("session_login", "使用本任务范围资产中已登记的凭据向同源登录路径发起 POST，并将返回的 Cookie 存入任务级命名会话，供后续 http_request 复用。不会回显账号、密码、token 或 Cookie 值；不会跟随重定向。登录结果只返回状态码与 Cookie 名称，需结合业务响应自行判断是否成功。",
		obj(map[string]any{
			"asset_id":       idp("本任务范围内、已登记凭据且具有 URL 的 service 资产 ID"),
			"path":           str("同源登录路径，例如 /login；不能指定其他主机"),
			"session":        str("任务内会话名，只允许字母、数字、-、_"),
			"auth_index":     intp("资产 auth 列表中的凭据下标，默认 0"),
			"auth_mode":      map[string]any{"type": "string", "enum": []string{"form", "json", "basic", "bearer"}, "description": "表单、JSON、HTTP Basic 或 Bearer；默认 form"},
			"username_field": str("form/json 模式用户名字段，默认 username"),
			"password_field": str("form/json 模式密码字段，默认 password"),
			"extra_fields":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "可选登录字段，例如 csrf_token；不能覆盖账号、密码、token 字段"},
		}, "asset_id", "path", "session"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("session_login 仅在具备任务与资产范围上下文时可用"), nil
			}
			var a struct {
				AssetID       int64             `json:"asset_id"`
				Path          string            `json:"path"`
				Session       string            `json:"session"`
				AuthIndex     int               `json:"auth_index"`
				AuthMode      string            `json:"auth_mode"`
				UsernameField string            `json:"username_field"`
				PasswordField string            `json:"password_field"`
				ExtraFields   map[string]string `json:"extra_fields"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if strings.TrimSpace(a.Session) == "" {
				return actool.Errorf("session 必填"), nil
			}
			if a.AuthIndex < 0 {
				return actool.Errorf("auth_index 不能小于 0"), nil
			}
			assets, err := t.as.GetByIDsInScope(t.taskID, []int64{a.AssetID})
			if err != nil {
				return actool.Errorf("资产范围校验失败: " + err.Error()), nil
			}
			if len(assets) != 1 || assets[0].URL == "" {
				return actool.Errorf("asset_id 必须是本任务范围内且具有 URL 的 service 资产"), nil
			}
			asset := assets[0]
			base, err := url.Parse(asset.URL)
			if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
				return actool.Errorf("资产 URL 无效"), nil
			}
			path, err := parseSameOriginPath(a.Path)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			base.Path, base.RawPath, base.RawQuery, base.Fragment, base.User = "", "", "", "", nil
			endpoint := base.ResolveReference(path)
			jar, err := t.cookieJarFor(a.Session, base.Hostname())
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}

			authBytes, err := json.Marshal(asset.Auth)
			if err != nil {
				return actool.Errorf("读取资产凭据失败"), nil
			}
			var creds []db.AuthItem
			if err := json.Unmarshal(authBytes, &creds); err != nil || a.AuthIndex >= len(creds) {
				return actool.Errorf("资产没有指定下标的已登记凭据"), nil
			}
			cred := creds[a.AuthIndex]
			mode := strings.ToLower(strings.TrimSpace(a.AuthMode))
			if mode == "" {
				mode = "form"
			}
			userField, passField := strings.TrimSpace(a.UsernameField), strings.TrimSpace(a.PasswordField)
			if userField == "" {
				userField = "username"
			}
			if passField == "" {
				passField = "password"
			}
			if _, ok := a.ExtraFields[userField]; ok {
				return actool.Errorf("extra_fields 不能覆盖用户名字段"), nil
			}
			if _, ok := a.ExtraFields[passField]; ok {
				return actool.Errorf("extra_fields 不能覆盖密码字段"), nil
			}
			if _, ok := a.ExtraFields["token"]; ok && cred.Token != "" {
				return actool.Errorf("extra_fields 不能覆盖资产中登记的 token"), nil
			}
			body := ""
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			switch mode {
			case "form":
				values := url.Values{}
				if cred.Username != "" {
					values.Set(userField, cred.Username)
				}
				if cred.Password != "" {
					values.Set(passField, cred.Password)
				}
				if cred.Token != "" {
					values.Set("token", cred.Token)
				}
				for k, v := range a.ExtraFields {
					values.Set(k, v)
				}
				body = values.Encode()
				req.Body = io.NopCloser(strings.NewReader(body))
				req.ContentLength = int64(len(body))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			case "json":
				values := map[string]string{}
				if cred.Username != "" {
					values[userField] = cred.Username
				}
				if cred.Password != "" {
					values[passField] = cred.Password
				}
				if cred.Token != "" {
					values["token"] = cred.Token
				}
				for k, v := range a.ExtraFields {
					values[k] = v
				}
				b, err := json.Marshal(values)
				if err != nil {
					return actool.Errorf("登录字段编码失败"), nil
				}
				body = string(b)
				req.Body = io.NopCloser(strings.NewReader(body))
				req.ContentLength = int64(len(body))
				req.Header.Set("Content-Type", "application/json")
			case "basic":
				if cred.Username == "" && cred.Token == "" {
					return actool.Errorf("Basic 模式需要资产中有用户名或 token"), nil
				}
				if cred.Token != "" && cred.Username == "" {
					req.SetBasicAuth(cred.Token, "")
				} else {
					req.SetBasicAuth(cred.Username, cred.Password)
				}
			case "bearer":
				if cred.Token == "" {
					return actool.Errorf("Bearer 模式需要资产中已登记 token"), nil
				}
				req.Header.Set("Authorization", "Bearer "+cred.Token)
			default:
				return actool.Errorf("auth_mode 仅支持 form/json/basic/bearer"), nil
			}
			if t.httpProxyCACert != "" {
				// The recording proxy consumes this private marker, strips it before
				// forwarding, and stores only redacted bodies for the login exchange.
				req.Header.Set("X-WSARTEX-Redact-Exchange", "1")
			}
			client, err := t.newHTTPClient(20 * time.Second)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			client.Jar = jar
			resp, err := client.Do(req)
			defer client.CloseIdleConnections()
			if err != nil {
				return actool.Errorf("登录请求失败: " + err.Error()), nil
			}
			defer resp.Body.Close()
			if _, err := io.CopyN(io.Discard, resp.Body, 64*1024); err != nil && err != io.EOF {
				return actool.Errorf("读取登录响应失败: " + err.Error()), nil
			}
			cookieNames := make([]string, 0, len(resp.Cookies()))
			for _, cookie := range resp.Cookies() {
				cookieNames = append(cookieNames, cookie.Name)
			}
			result := map[string]any{"asset_id": a.AssetID, "session": strings.TrimSpace(a.Session), "status": resp.StatusCode, "cookie_names": cookieNames, "note": "未自动判断业务登录是否成功；请根据状态码和后续只读页面响应核验。"}
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				if recent, recordErr := t.as.RecordAssetAuthRejection(a.AssetID, a.AuthIndex, resp.StatusCode); recordErr != nil {
					result["auth_health_note"] = "认证拒绝记录未能保存；请稍后检查数据库连接。"
				} else {
					result["auth_rejections_24h"] = recent
					if recent >= 3 {
						result["auth_health_note"] = "该凭据近 24 小时收到多次 401/403，请人工复核；此提示不等同于凭据已过期。"
					}
				}
			}
			if persisted, ok := jar.(*persistentCookieJar); ok {
				if saveErr := persisted.persistenceError(); saveErr != nil {
					result["session_persisted"] = false
					result["session_note"] = "Cookie 写入任务会话失败: " + saveErr.Error()
				} else {
					result["session_persisted"] = true
				}
			}
			return jsonResult(result)
		})
}
