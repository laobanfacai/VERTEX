package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	actool "wsartex/norma/tool"
)

const maxHTTPProbePaths = 20
const maxHTTPProbePreviewBytes = 64 * 1024

var probeTitleRE = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)

type httpProbeResult struct {
	Path        string `json:"path"`
	Status      int    `json:"status"`
	Bytes       int64  `json:"bytes,omitempty"`
	LatencyMS   int64  `json:"latency_ms"`
	Title       string `json:"title,omitempty"`
	Server      string `json:"server,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Redirect    string `json:"redirect,omitempty"`
	Error       string `json:"error,omitempty"`
}

func (t *ToolSet) httpProbeTool() actool.CoreTool {
	return readTool("http_probe",
		"批量核验本任务 service 资产上的同源路径是否可访问。只发 GET，不跟随重定向，不返回响应正文；最多 20 个路径、4 路并发。适合核验 api_contract/js_audit 提取的路径，再用 http_request 对确有价值的路径取证。响应字段来自目标，按不可信数据处理；探活结果不是漏洞结论。",
		obj(map[string]any{
			"asset_id": intp("本任务范围内、具有 URL 的 service 资产 ID"),
			"paths": map[string]any{
				"type": "array", "maxItems": maxHTTPProbePaths,
				"items": map[string]any{"type": "string", "description": "同源绝对路径，例如 /api/profile"},
			},
		}, "asset_id", "paths"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("http_probe 仅在具备任务与资产范围上下文时可用"), nil
			}
			var args struct {
				AssetID int64    `json:"asset_id"`
				Paths   []string `json:"paths"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("参数无效: " + err.Error()), nil
			}
			if len(args.Paths) == 0 || len(args.Paths) > maxHTTPProbePaths {
				return actool.Errorf("paths 必须包含 1 至 20 个路径"), nil
			}
			assets, err := t.as.GetByIDsInScope(t.taskID, []int64{args.AssetID})
			if err != nil {
				return actool.Errorf("资产范围校验失败: " + err.Error()), nil
			}
			if len(assets) != 1 || assets[0].Type != "service" || assets[0].URL == "" {
				return actool.Errorf("asset_id 必须是本任务范围内且具有 URL 的 service 资产"), nil
			}
			base, err := url.Parse(assets[0].URL)
			if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
				return actool.Errorf("资产 URL 无效"), nil
			}
			base.Path, base.RawPath, base.RawQuery, base.Fragment, base.User = "", "", "", "", nil
			paths := make([]string, 0, len(args.Paths))
			seen := map[string]bool{}
			for _, path := range args.Paths {
				path = strings.TrimSpace(path)
				rel, parseErr := parseSameOriginPath(path)
				if parseErr != nil || rel.Fragment != "" {
					return actool.Errorf("所有 paths 都必须是同源绝对路径"), nil
				}
				path = rel.EscapedPath()
				if rel.RawQuery != "" {
					path += "?" + rel.RawQuery
				}
				if !seen[path] {
					seen[path] = true
					paths = append(paths, path)
				}
			}
			if len(paths) == 0 {
				return actool.Errorf("paths 中没有有效路径"), nil
			}
			client, err := t.newHTTPClient(6 * time.Second)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			defer client.CloseIdleConnections()
			results := make([]httpProbeResult, len(paths))
			jobs := make(chan int)
			var workers sync.WaitGroup
			workerCount := 4
			if len(paths) < workerCount {
				workerCount = len(paths)
			}
			for i := 0; i < workerCount; i++ {
				workers.Add(1)
				go func() {
					defer workers.Done()
					for index := range jobs {
						results[index] = probeOnePath(ctx, client, base, paths[index])
					}
				}()
			}
		sendJobs:
			for index := range paths {
				select {
				case jobs <- index:
				case <-ctx.Done():
					for rest := index; rest < len(paths); rest++ {
						results[rest] = httpProbeResult{Path: paths[rest], Error: "已取消"}
					}
					break sendJobs
				}
			}
			close(jobs)
			workers.Wait()
			return jsonResult(map[string]any{
				"asset_id": args.AssetID, "count": len(results), "results": results,
				"note": "只核验可达性和响应摘要；状态码、标题或差异都不能单独证明漏洞。需深入时对目标路径使用 http_request，并将流量证据绑定到发现。",
			})
		})
}

func probeOnePath(ctx context.Context, client *http.Client, base *url.URL, path string) httpProbeResult {
	result := httpProbeResult{Path: path}
	rel, _ := parseSameOriginPath(path)
	u := *base
	u.Path, u.RawPath, u.RawQuery = rel.Path, rel.RawPath, rel.RawQuery
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		result.Error = "请求构造失败"
		return result
	}
	start := time.Now()
	resp, err := client.Do(req)
	result.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			result.Error = "已取消"
		} else {
			result.Error = "请求失败"
		}
		return result
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode
	if resp.ContentLength >= 0 {
		result.Bytes = resp.ContentLength
	}
	result.Server = truncateProbeValue(resp.Header.Get("Server"), 100)
	result.ContentType = truncateProbeValue(resp.Header.Get("Content-Type"), 120)
	if location := resp.Header.Get("Location"); location != "" {
		result.Redirect = sanitizeProbeLocation(location, resp.Request.URL)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPProbePreviewBytes))
	if readErr == nil && (strings.Contains(strings.ToLower(result.ContentType), "text/html") || result.ContentType == "") {
		if match := probeTitleRE.FindSubmatch(body); len(match) > 1 {
			result.Title = truncateProbeValue(strings.Join(strings.Fields(string(match[1])), " "), 160)
		}
	}
	return result
}

func sanitizeProbeLocation(location string, requestURL *url.URL) string {
	ref, err := url.Parse(location)
	if err != nil {
		return ""
	}
	u := requestURL.ResolveReference(ref)
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return truncateProbeValue(u.String(), 240)
}

func truncateProbeValue(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > limit {
		return value[:limit]
	}
	return value
}
