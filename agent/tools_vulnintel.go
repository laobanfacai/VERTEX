package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"

	actool "wsartex/norma/tool"
	"wsartex/vulnintel"
)

var vulnIntelMu sync.RWMutex
var vulnIntelStore *vulnintel.Store
var cweSkillIndex atomic.Value // map[string][]string, derived from installed skill frontmatter

func SetVulnIntelStore(store *vulnintel.Store) {
	vulnIntelMu.Lock()
	vulnIntelStore = store
	vulnIntelMu.Unlock()
}
func currentVulnIntelStore() *vulnintel.Store {
	vulnIntelMu.RLock()
	defer vulnIntelMu.RUnlock()
	return vulnIntelStore
}

// SetCweSkillIndex wires installed skills' CWE tags to vulnerability intelligence.
func SetCweSkillIndex(index map[string][]string) {
	copyIndex := make(map[string][]string, len(index))
	for cwe, names := range index {
		key := strings.ToUpper(strings.TrimSpace(cwe))
		if key != "" && len(names) > 0 {
			copyIndex[key] = append([]string(nil), names...)
		}
	}
	cweSkillIndex.Store(copyIndex)
}

func relatedSkillsFor(cwes []string) []string {
	index, _ := cweSkillIndex.Load().(map[string][]string)
	if len(index) == 0 || len(cwes) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var names []string
	for _, cwe := range cwes {
		for _, name := range index[strings.ToUpper(strings.TrimSpace(cwe))] {
			if name = strings.TrimSpace(name); name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

func (t *ToolSet) vulnIntelTools() []actool.CoreTool {
	return []actool.CoreTool{t.searchVulns(), t.getVuln(), t.getPoCs(), t.searchRecentCritical()}
}

func (t *ToolSet) searchVulns() actool.CoreTool {
	return readTool("search_vulns", "按厂商/产品检索同步的公开漏洞情报（NVD、CISA KEV）。命中只代表公开情报线索，不代表目标受影响或漏洞已确认；必须核对版本区间并在授权范围内独立验证，不能据此直接登记 finding。",
		obj(map[string]any{"vendor": str("厂商，可选"), "product": str("产品/组件名"), "version": str("目标版本，可选"), "limit": intp("条数，默认 20，最大 50")}, "product"), func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Vendor  string `json:"vendor"`
				Product string `json:"product"`
				Version string `json:"version"`
				Limit   int    `json:"limit"`
			}
			_ = json.Unmarshal(in, &a)
			if strings.TrimSpace(a.Product) == "" {
				return actool.Errorf("product 不能为空"), nil
			}
			store := currentVulnIntelStore()
			if store == nil {
				return actool.Errorf("漏洞情报服务尚未初始化"), nil
			}
			hits, err := store.SearchVulns(ctx, a.Vendor, a.Product, a.Version, a.Limit)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			result := map[string]any{"count": len(hits), "vulnerabilities": hits, "note": "公开情报只用于确定验证方向；产品名匹配或版本范围不等于目标存在漏洞。"}
			var cwes []string
			for _, hit := range hits {
				cwes = append(cwes, hit.Cwes...)
			}
			if skills := relatedSkillsFor(cwes); len(skills) > 0 {
				result["related_skills"] = skills
			}
			return jsonResult(result)
		})
}

func (t *ToolSet) getVuln() actool.CoreTool {
	return readTool("get_vuln", "读取单条 CVE 的公开描述、影响版本条件和参考链接。此信息不能替代目标上的可复核证据。", obj(map[string]any{"cve_id": str("CVE 编号")}, "cve_id"), func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
		var a struct {
			CVEID string `json:"cve_id"`
		}
		_ = json.Unmarshal(in, &a)
		id := strings.ToUpper(strings.TrimSpace(a.CVEID))
		if !strings.HasPrefix(id, "CVE-") {
			return actool.Errorf("cve_id 格式无效"), nil
		}
		store := currentVulnIntelStore()
		if store == nil {
			return actool.Errorf("漏洞情报服务尚未初始化"), nil
		}
		d, err := store.GetVuln(ctx, id)
		if err != nil {
			return actool.Errorf(err.Error()), nil
		}
		if d == nil {
			return actool.Errorf("情报库中没有该 CVE"), nil
		}
		data, err := json.Marshal(d)
		if err != nil {
			return actool.Errorf(err.Error()), nil
		}
		var result map[string]any
		if err := json.Unmarshal(data, &result); err != nil {
			return actool.Errorf(err.Error()), nil
		}
		if skills := relatedSkillsFor(d.Cwes); len(skills) > 0 {
			result["related_skills"] = skills
		}
		return jsonResult(result)
	})
}

func (t *ToolSet) getPoCs() actool.CoreTool {
	return readTool("get_poc", "查询漏洞情报库中与 CVE 关联的公开 PoC 仓库链接。这里只返回元数据和外部链接，不下载或执行代码；第三方 PoC 不可信，不能直接运行。",
		obj(map[string]any{"cve_id": str("CVE 编号")}, "cve_id"), func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				CVEID string `json:"cve_id"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			id := strings.ToUpper(strings.TrimSpace(a.CVEID))
			if !strings.HasPrefix(id, "CVE-") {
				return actool.Errorf("cve_id 格式无效"), nil
			}
			store := currentVulnIntelStore()
			if store == nil {
				return actool.Errorf("漏洞情报服务尚未初始化"), nil
			}
			hits, err := store.GetPoCs(ctx, id)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{"cve_id": id, "count": len(hits), "pocs": hits, "note": "链接只用于人工审查来源；未验证安全性、适用性或目标授权，禁止直接执行未知 PoC。"})
		})
}

func (t *ToolSet) searchRecentCritical() actool.CoreTool {
	return readTool("search_recent_critical", "查询近期公开披露的严重漏洞情报。结果仅作线索；不得据此宣称目标受影响或自动登记漏洞。", obj(map[string]any{"days": intp("回溯天数，默认 7，最大 90"), "limit": intp("条数，默认 20，最大 100")}), func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
		var a struct {
			Days  int `json:"days"`
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(in, &a)
		if a.Days <= 0 {
			a.Days = 7
		}
		if a.Days > 90 {
			a.Days = 90
		}
		if a.Limit <= 0 {
			a.Limit = 20
		}
		if a.Limit > 100 {
			a.Limit = 100
		}
		store := currentVulnIntelStore()
		if store == nil {
			return actool.Errorf("漏洞情报服务尚未初始化"), nil
		}
		hits, err := store.SearchRecentCritical(ctx, a.Days, a.Limit)
		if err != nil {
			return actool.Errorf(err.Error()), nil
		}
		return jsonResult(map[string]any{"count": len(hits), "vulnerabilities": hits, "note": "近期披露不代表当前资产受影响；请按目标实际产品与版本核实。"})
	})
}
