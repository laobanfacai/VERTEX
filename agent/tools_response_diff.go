package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	actool "wsartex/norma/tool"
)

const maxDiffResponseBytes = 256 * 1024
const maxResponseDiffs = 128

type responseValueDiff struct {
	Path   string `json:"path"`
	KindA  string `json:"kind_a"`
	KindB  string `json:"kind_b"`
	ValueA string `json:"value_a,omitempty"`
	ValueB string `json:"value_b,omitempty"`
	Change string `json:"change"`
}

type responseDiffResult struct {
	StatusA        int                 `json:"status_a"`
	StatusB        int                 `json:"status_b"`
	StatusKnown    bool                `json:"status_known"`
	SameStatus     bool                `json:"same_status"`
	LengthA        int                 `json:"length_a"`
	LengthB        int                 `json:"length_b"`
	SameBody       bool                `json:"same_body"`
	JSON           bool                `json:"json"`
	Differences    []responseValueDiff `json:"differences"`
	Omitted        bool                `json:"omitted_differences"`
	Interpretation string              `json:"interpretation"`
}

// responseDiffTool compares two already-obtained HTTP responses. It performs
// no network access and redacts values under credential-like JSON keys.
func (t *ToolSet) responseDiffTool() actool.CoreTool {
	return readTool("http_response_diff",
		"比较两份已取得的 HTTP 响应，列出状态码、长度、JSON 字段新增/缺失/类型或值变化。只做本地比较，不会联网，也不会判定漏洞。敏感字段值（密码、token、cookie、secret 等）会遮蔽。每份正文最多 256 KiB，差异最多列 128 项。适合比较不同身份或对象的响应；确认权限问题前仍需核实请求条件和目标授权范围。",
		obj(map[string]any{
			"status_a": intp("响应 A 的 HTTP 状态码；未知时填 0"),
			"body_a":   str("响应 A 正文，最大 256 KiB"),
			"status_b": intp("响应 B 的 HTTP 状态码；未知时填 0"),
			"body_b":   str("响应 B 正文，最大 256 KiB"),
		}, "body_a", "body_b"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var args struct {
				StatusA int    `json:"status_a"`
				BodyA   string `json:"body_a"`
				StatusB int    `json:"status_b"`
				BodyB   string `json:"body_b"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("响应差分参数无效: " + err.Error()), nil
			}
			if len(args.BodyA) > maxDiffResponseBytes || len(args.BodyB) > maxDiffResponseBytes {
				return actool.Errorf("每份响应正文不得超过 256 KiB"), nil
			}
			return jsonResult(compareHTTPResponses(args.StatusA, args.BodyA, args.StatusB, args.BodyB))
		})
}

func compareHTTPResponses(statusA int, bodyA string, statusB int, bodyB string) responseDiffResult {
	result := responseDiffResult{
		StatusA: statusA, StatusB: statusB, SameStatus: statusA == statusB,
		StatusKnown: statusA != 0 || statusB != 0,
		LengthA:     len(bodyA), LengthB: len(bodyB), SameBody: bodyA == bodyB,
		Differences: make([]responseValueDiff, 0),
	}
	var a, b any
	if json.Unmarshal([]byte(bodyA), &a) == nil && json.Unmarshal([]byte(bodyB), &b) == nil {
		result.JSON = true
		collectResponseDiffs(&result, "$", "", a, b)
	} else if !result.SameBody {
		result.Differences = append(result.Differences, responseValueDiff{
			Path: "$", KindA: "text", KindB: "text", Change: "正文不同（非 JSON；仅比较长度和完整正文是否相同）",
		})
	}
	if !result.SameStatus {
		result.Interpretation = "状态码不同或一侧未知；请结合请求身份、对象归属和业务语义核实，单独的响应差异不是漏洞证明。"
	} else if len(result.Differences) > 0 {
		result.Interpretation = "发现正文结构或值差异；请核验差异是否属于权限、对象归属或业务状态字段，并保留两次请求作为证据。差异本身不等于漏洞。"
	} else {
		result.Interpretation = "未发现可报告的结构差异；这不能证明目标不存在漏洞。"
	}
	return result
}

func collectResponseDiffs(result *responseDiffResult, path, key string, a, b any) {
	if reflect.DeepEqual(a, b) {
		return
	}
	if responseSensitiveKey(key) {
		appendValueDiff(result, path, key, a, b, "敏感字段发生变化（值已遮蔽）")
		return
	}
	if len(result.Differences) >= maxResponseDiffs {
		result.Omitted = true
		return
	}
	mapA, okA := a.(map[string]any)
	mapB, okB := b.(map[string]any)
	if okA && okB {
		keys := make([]string, 0, len(mapA)+len(mapB))
		seen := make(map[string]bool, len(mapA)+len(mapB))
		for k := range mapA {
			keys = append(keys, k)
			seen[k] = true
		}
		for k := range mapB {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			va, hasA := mapA[k]
			vb, hasB := mapB[k]
			child := path + "/" + strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
			switch {
			case !hasA:
				appendValueDiff(result, child, k, nil, vb, "新增字段")
			case !hasB:
				appendValueDiff(result, child, k, va, nil, "字段缺失")
			default:
				collectResponseDiffs(result, child, k, va, vb)
			}
			if result.Omitted {
				return
			}
		}
		return
	}
	arrayA, arrayOKA := a.([]any)
	arrayB, arrayOKB := b.([]any)
	if arrayOKA && arrayOKB {
		common := len(arrayA)
		if len(arrayB) < common {
			common = len(arrayB)
		}
		for i := 0; i < common; i++ {
			collectResponseDiffs(result, fmt.Sprintf("%s/%d", path, i), key, arrayA[i], arrayB[i])
		}
		if len(arrayA) != len(arrayB) {
			appendValueDiff(result, path, key, len(arrayA), len(arrayB), "数组长度变化")
		}
		return
	}
	change := "值变化"
	if responseJSONKind(a) != responseJSONKind(b) {
		change = "类型变化"
	}
	appendValueDiff(result, path, key, a, b, change)
}

func appendValueDiff(result *responseDiffResult, path, key string, a, b any, change string) {
	if len(result.Differences) >= maxResponseDiffs {
		result.Omitted = true
		return
	}
	item := responseValueDiff{Path: path, KindA: responseJSONKind(a), KindB: responseJSONKind(b), Change: change}
	if responseSensitiveKey(key) {
		item.ValueA, item.ValueB = "[已遮蔽]", "[已遮蔽]"
	} else {
		item.ValueA, item.ValueB = responsePreview(a), responsePreview(b)
	}
	result.Differences = append(result.Differences, item)
}

func responseJSONKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "unknown"
	}
}

func responseSensitiveKey(key string) bool {
	k := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), " ", "_"))
	for _, marker := range []string{"password", "passwd", "secret", "token", "cookie", "authorization", "credential", "api_key", "access_key", "private_key"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

func responsePreview(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[无法展示]"
	}
	s := string(b)
	if len(s) > 160 {
		s = s[:157] + "..."
	}
	return s
}
