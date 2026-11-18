package agent

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	actool "wsartex/norma/tool"
)

// match_fingerprint 把资产指纹（assets.technologies 里的 product+version）接进
// 现有漏洞情报闭环：解析每条技术指纹 → search_vulns 按 product+version 检索 →
// 用结构化版本区间（VersionInRange）裁掉版本不受影响的 CVE → 对强命中补 PoC 元数据，
// 产出「版本已对齐 + 有无公开 PoC」的候选短名单。
//
// 它只做读与编排，不下任何结论、不自动起利用意图：命中仅代表验证方向，必须在授权
// 范围内用 http_request/get_poc 独立取证，确证后才 report_chain_verification(usable)
// 并 add_finding。这保持了 search_vulns 既有纪律（公开情报命中 ≠ 目标受影响）。

const (
	fpMaxComponents     = 12 // 单资产最多解析的指纹条数（控成本）
	fpPerComponentLimit = 25 // 每个组件向 search_vulns 取的候选上限
	fpMaxOutputCands    = 20 // 返回给模型的候选上限（去重后按优先级裁剪）
	fpMaxPoCLookups     = 8  // 只对排在最前的强候选查 PoC，控住 DB 往返
)

// 版本形态：至少两个数字段（6.4 / 1.2.3 / 2.4.49）才认定为可用版本号；
// 单段数字（"Apache 2"）太粗，留空版本走 product-only 检索。
var fpVersionRE = regexp.MustCompile(`\b\d+(?:\.\d+)+[a-z]?\b`)

// 纯噪声 product token：和 vulnintel.usableProductLookupToken 对齐的本地副本。
var fpProductStop = map[string]bool{
	"apache": false, // 注意：apache 作为厂商太泛，但作为 product（httpd）仍可留给 search_vulns 的 ILIKE
	"server": true, "http": true, "https": true, "web": true,
	"service": true, "linux": true, "microsoft": true, "the": true,
	"powered": true, "by": true, "and": true,
}

// parseTechComponent 把一条自由文本指纹拆成 (product, version)。
//
//	"WordPress 6.4.2"          -> ("wordpress", "6.4.2")
//	"nginx/1.18.0"             -> ("nginx", "1.18.0")
//	"Elementor (plugin) 3.5.1" -> ("elementor plugin", "3.5.1")
//	"PHP"                      -> ("php", "")
func parseTechComponent(tech string) (product, version string) {
	s := strings.TrimSpace(tech)
	if s == "" {
		return "", ""
	}
	// 先把分隔符（/ _ ( ) , :）统一成空格，避免 "jQuery_3.6.0" 这类下划线把版本
	// 正则的 \b 边界切错（下划线在 RE2 里算单词字符）。
	norm := strings.NewReplacer("/", " ", "_", " ", "(", " ", ")", " ", ",", " ", ":", " ").Replace(strings.ToLower(s))
	version = fpVersionRE.FindString(norm)
	if version != "" {
		norm = strings.Replace(norm, version, " ", 1)
	}
	words := make([]string, 0, 4)
	for _, w := range strings.Fields(norm) {
		w = strings.Trim(w, ".-")
		if len(w) < 2 || w == "v" {
			continue
		}
		if isAllDigits(w) {
			continue
		}
		if stop, ok := fpProductStop[w]; ok && stop {
			continue
		}
		words = append(words, w)
	}
	product = strings.Join(words, " ")
	return product, version
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// fpCandidate 是一条「指纹 → CVE」候选，带版本对齐判定与 PoC 计数。
type fpCandidate struct {
	CVEID       string   `json:"cve_id"`
	Severity    string   `json:"severity,omitempty"`
	CVSS        *float64 `json:"cvss_score,omitempty"`
	KEV         bool     `json:"kev"`
	Component   string   `json:"component"`         // 命中的指纹组件（product version）
	Product     string   `json:"product"`           // 用于检索的 product
	Version     string   `json:"version,omitempty"` // 指纹里解析出的版本
	Status      string   `json:"status"`            // version_match / version_undetermined
	Source      string   `json:"source,omitempty"`  // nvd / ghsa
	Cwes        []string `json:"cwes,omitempty"`
	Title       string   `json:"title,omitempty"`
	PoCCount    int      `json:"poc_count"`
	PoCRepos    []string `json:"poc_repos,omitempty"`
	pocChecked  bool
	rankVersion int // 2=version_match, 1=undetermined
}

func (t *ToolSet) matchFingerprint() actool.CoreTool {
	return readTool("match_fingerprint",
		"把本任务范围内某个 service 资产的技术指纹（assets.technologies 里的 product+version）接进漏洞情报闭环：逐条解析指纹，按 product+version 检索已同步的公开漏洞情报（NVD/GHSA/KEV），用结构化版本区间裁掉版本不受影响的 CVE，并对强命中补 PoC 元数据，产出「版本已对齐 + 有无公开 PoC」的候选短名单。"+
			"只做检索与编排，不下漏洞结论、不自动发起利用：status=version_match 只代表版本落在受影响区间、值得优先验证；version_undetermined 代表情报无结构化区间需人工核对。命中后必须在授权范围内用 http_request/get_poc 独立取证，确证了再 report_chain_verification(usable) 并 add_finding。先用 insert_assets/http_probe 把 product+version 写进 technologies 指纹越准，这里越有用。",
		obj(map[string]any{
			"asset_id":             intp("本任务范围内、具有技术指纹的 service 资产 ID"),
			"include_undetermined": map[string]any{"type": "boolean", "description": "是否包含无结构化版本区间、无法判定的候选（默认 true）"},
			"limit":                intp("返回候选上限，默认 20，最大 20"),
		}, "asset_id"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("match_fingerprint 仅在具备任务与资产范围上下文时可用"), nil
			}
			var a struct {
				AssetID             int64 `json:"asset_id"`
				IncludeUndetermined *bool `json:"include_undetermined"`
				Limit               int   `json:"limit"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("参数无效: " + err.Error()), nil
			}
			includeUndet := a.IncludeUndetermined == nil || *a.IncludeUndetermined
			outLimit := a.Limit
			if outLimit <= 0 || outLimit > fpMaxOutputCands {
				outLimit = fpMaxOutputCands
			}
			assets, err := t.as.GetByIDsInScope(t.taskID, []int64{a.AssetID})
			if err != nil {
				return actool.Errorf("资产范围校验失败: " + err.Error()), nil
			}
			if len(assets) != 1 || assets[0].Type != "service" {
				return actool.Errorf("asset_id 必须是本任务范围内的 service 资产"), nil
			}
			asset := assets[0]
			if len(asset.Technologies) == 0 {
				return jsonResult(map[string]any{
					"asset_id": a.AssetID, "url": asset.URL,
					"components": []any{}, "candidates": []any{},
					"note": "该资产暂无技术指纹（technologies 为空）。先用 http_probe 探活、取证后用 insert_assets 把 product+version 写进 technologies，再调用本工具。",
				})
			}
			store := currentVulnIntelStore()
			if store == nil {
				return actool.Errorf("漏洞情报服务尚未初始化"), nil
			}

			// 1) 解析指纹组件（去重）
			type comp struct{ product, version, raw string }
			seenComp := map[string]bool{}
			comps := make([]comp, 0, len(asset.Technologies))
			for _, tech := range asset.Technologies {
				product, version := parseTechComponent(tech)
				if len(product) < 3 {
					continue
				}
				key := product + "@" + version
				if seenComp[key] {
					continue
				}
				seenComp[key] = true
				comps = append(comps, comp{product: product, version: version, raw: strings.TrimSpace(tech)})
				if len(comps) >= fpMaxComponents {
					break
				}
			}
			if len(comps) == 0 {
				return jsonResult(map[string]any{
					"asset_id": a.AssetID, "url": asset.URL,
					"components": []any{}, "candidates": []any{},
					"note": "技术指纹无法解析出可检索的 product（可能过于笼统）。补充更精确的组件名与版本后重试。",
				})
			}

			// 2) 逐组件检索 + 版本区间裁剪 + 去重
			byCVE := map[string]*fpCandidate{}
			parsedComps := make([]map[string]any, 0, len(comps))
			for _, c := range comps {
				parsedComps = append(parsedComps, map[string]any{"raw": c.raw, "product": c.product, "version": c.version})
				hits, herr := store.SearchVulns(ctx, "", c.product, c.version, fpPerComponentLimit)
				if herr != nil {
					continue
				}
				for _, h := range hits {
					// 版本有区间且判定为“不受影响”→ 直接裁掉
					if c.version != "" && h.VersionInRange != nil && !*h.VersionInRange {
						continue
					}
					status := "version_undetermined"
					rank := 1
					if c.version != "" && h.VersionInRange != nil && *h.VersionInRange {
						status = "version_match"
						rank = 2
					}
					if status == "version_undetermined" && !includeUndet {
						continue
					}
					// 去重：同一 CVE 保留版本判定更强的那条
					if prev, ok := byCVE[h.CVEID]; ok {
						if rank <= prev.rankVersion {
							continue
						}
					}
					cvss := h.Score
					byCVE[h.CVEID] = &fpCandidate{
						CVEID: h.CVEID, Severity: h.Severity, CVSS: cvss, KEV: h.KEV,
						Component: strings.TrimSpace(c.product + " " + c.version), Product: c.product, Version: c.version,
						Status: status, Source: h.Source, Cwes: h.Cwes, Title: h.Title, rankVersion: rank,
					}
				}
			}

			cands := make([]*fpCandidate, 0, len(byCVE))
			for _, cptr := range byCVE {
				cands = append(cands, cptr)
			}
			// 排序：version_match 优先 → KEV → CVSS 降序 → CVE 号
			sort.Slice(cands, func(i, j int) bool {
				ci, cj := cands[i], cands[j]
				if ci.rankVersion != cj.rankVersion {
					return ci.rankVersion > cj.rankVersion
				}
				if ci.KEV != cj.KEV {
					return ci.KEV
				}
				si, sj := 0.0, 0.0
				if ci.CVSS != nil {
					si = *ci.CVSS
				}
				if cj.CVSS != nil {
					sj = *cj.CVSS
				}
				if si != sj {
					return si > sj
				}
				return ci.CVEID > cj.CVEID
			})
			if len(cands) > outLimit {
				cands = cands[:outLimit]
			}

			// 3) 对最前的强候选补 PoC 元数据
			pocLookups := 0
			for _, cptr := range cands {
				if pocLookups >= fpMaxPoCLookups {
					break
				}
				pocLookups++
				cptr.pocChecked = true
				pocs, perr := store.GetPoCs(ctx, cptr.CVEID)
				if perr != nil {
					continue
				}
				cptr.PoCCount = len(pocs)
				for _, p := range pocs {
					if p.URL != "" && len(cptr.PoCRepos) < 3 {
						cptr.PoCRepos = append(cptr.PoCRepos, p.URL)
					}
				}
			}

			matchCount, pocBacked := 0, 0
			for _, cptr := range cands {
				if cptr.Status == "version_match" {
					matchCount++
				}
				if cptr.PoCCount > 0 {
					pocBacked++
				}
			}

			return jsonResult(map[string]any{
				"asset_id":            a.AssetID,
				"url":                 asset.URL,
				"components":          parsedComps,
				"candidate_count":     len(cands),
				"version_match_count": matchCount,
				"poc_backed_count":    pocBacked,
				"candidates":          cands,
				"note":                "公开情报命中只代表验证方向，不代表目标受影响、不可据此直接登记 finding。优先核查 status=version_match 且 poc_count>0 的候选：在授权范围内用 http_request / get_poc 取证，确证后用 report_chain_verification(usable) 闭环并 add_finding。status=version_undetermined 需人工核对 criteria 版本区间。只对前若干条强候选查了 PoC（poc_count 仅对已查条目有意义）。",
			})
		})
}
