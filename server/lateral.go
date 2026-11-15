package server

import (
	"net/http"
	"strings"

	"wsartex/db"
)

// D2 横向移动编排（基于战利品 + 发现的离线规划器）。
//
// 从一个任务树已捕获的战利品（凭证/会话/主机）和已确认的漏洞出发，产出一份横向移动计划：
// 哪些邻接资产可用现有凭据尝试、经哪些漏洞做支点（pivot/隧道）、下一跳枚举什么。只读规划，
// 不发包；真实横移由引擎在授权范围内驱动。
//   GET /api/tasks/{id}/lateral
func (s *Server) taskLateral(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeJSON(w, 200, map[string]any{"steps": []any{}})
		return
	}
	loot, _ := s.m.pg.ListLoot(id, 200)
	findings, _, _ := s.m.pg.ListFindingsPage(db.FindingFilter{TaskID: id}, 1, 500)

	// 盘点可复用凭据与支点漏洞。
	creds := []db.LootItem{}
	hosts := map[string]bool{}
	for _, l := range loot {
		switch l.Kind {
		case "credential", "token", "cookie", "session", "key", "hash":
			creds = append(creds, l)
		case "host":
			if l.Label != "" {
				hosts[l.Label] = true
			}
		}
		if l.ScopeAsset != "" {
			hosts[l.ScopeAsset] = true
		}
	}
	var pivotFindings []string
	for _, f := range findings {
		if f == nil {
			continue
		}
		k := strings.ToLower(f.VulnClass + " " + f.Name)
		if strings.Contains(k, "ssrf") || strings.Contains(k, "rce") || strings.Contains(k, "命令") || strings.Contains(k, "穿越") || strings.Contains(k, "文件读取") {
			nm := f.Name
			if nm == "" {
				nm = f.VulnClass
			}
			pivotFindings = append(pivotFindings, nm)
		}
	}

	type latStep struct {
		Phase     string `json:"phase"`
		Action    string `json:"action"`
		Basis     string `json:"basis"`
		Technique string `json:"technique"`
	}
	steps := []latStep{}
	if len(creds) > 0 {
		steps = append(steps, latStep{"凭据复用", "用已捕获凭据对邻接服务做喷洒/重放", itoa(len(creds)) + " 份可复用凭据", "password spraying / pass-the-hash / cookie 重放（仅授权主机）"})
	} else {
		steps = append(steps, latStep{"凭据获取", "先在当前立足点收集可复用凭据再横移", "战利品库为空", "本地凭据搜集 / LSASS/SAM / 配置明文"})
	}
	if len(pivotFindings) > 0 {
		steps = append(steps, latStep{"支点建立", "经漏洞建立内网通道", "可用支点：" + strings.Join(pivotFindings, "、"), "SSRF/RCE 打隧道（chisel/frp）或 gopher 打内网服务"})
	}
	steps = append(steps,
		latStep{"邻接枚举", "从立足点枚举同网段/同信任域资产", "已知主机 " + itoa(len(hosts)) + " 个", "内网存活扫描 + 服务指纹（授权网段）"},
		latStep{"信任关系", "识别可利用的信任链（SSO/域/云角色）", "跨资产信任", "域内枚举 / 云角色假设 / OAuth 令牌复用"},
	)
	writeJSON(w, 200, map[string]any{
		"cred_count":     len(creds),
		"host_count":     len(hosts),
		"pivot_findings": pivotFindings,
		"steps":          steps,
		"note":           "离线规划；横移仅限授权网段，执行前校验范围（scope）。",
	})
}
