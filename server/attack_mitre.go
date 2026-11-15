package server

import (
	"net/http"
	"sort"
	"strings"

	"wsartex/db"
)

// E1 MITRE ATT&CK 映射。
//
// 把任务里的每个漏洞按其类别确定性地映射到 ATT&CK 技战术（tactic + technique id），便于红队
// 复盘与合规交付。映射为内置静态表，命中后聚合出覆盖的战术分布。只读。
//   GET /api/tasks/{id}/attack-mitre

type mitreTag struct {
	Tactic      string `json:"tactic"`
	TechniqueID string `json:"technique_id"`
	Technique   string `json:"technique"`
}

var mitreMap = []struct {
	match []string
	tags  []mitreTag
}{
	{[]string{"sql", "注入", "sqli", "nosql"}, []mitreTag{{"Initial Access", "T1190", "Exploit Public-Facing Application"}, {"Collection", "T1005", "Data from Local System"}}},
	{[]string{"rce", "命令注入", "command", "反序列化", "deserial"}, []mitreTag{{"Execution", "T1203", "Exploitation for Client Execution"}, {"Initial Access", "T1190", "Exploit Public-Facing Application"}}},
	{[]string{"ssrf"}, []mitreTag{{"Discovery", "T1046", "Network Service Discovery"}, {"Credential Access", "T1552.005", "Cloud Instance Metadata API"}}},
	{[]string{"xss"}, []mitreTag{{"Execution", "T1059.007", "JavaScript"}, {"Credential Access", "T1539", "Steal Web Session Cookie"}}},
	{[]string{"idor", "越权", "访问控制", "bola", "bfla"}, []mitreTag{{"Privilege Escalation", "T1068", "Exploitation for Privilege Escalation"}, {"Collection", "T1530", "Data from Cloud Storage"}}},
	{[]string{"jwt", "token", "认证", "oauth", "sso"}, []mitreTag{{"Defense Evasion", "T1550.001", "Application Access Token"}, {"Credential Access", "T1528", "Steal Application Access Token"}}},
	{[]string{"上传", "upload", "webshell"}, []mitreTag{{"Persistence", "T1505.003", "Web Shell"}}},
	{[]string{"xxe"}, []mitreTag{{"Collection", "T1005", "Data from Local System"}, {"Discovery", "T1046", "Network Service Discovery"}}},
	{[]string{"ssti", "模板注入"}, []mitreTag{{"Execution", "T1203", "Exploitation for Client Execution"}}},
	{[]string{"泄露", "disclosure", "secret", "密钥", "key"}, []mitreTag{{"Credential Access", "T1552", "Unsecured Credentials"}}},
	{[]string{"csrf", "重定向", "redirect"}, []mitreTag{{"Initial Access", "T1566", "Phishing"}}},
	{[]string{"穿越", "traversal", "文件读取", "lfi"}, []mitreTag{{"Collection", "T1005", "Data from Local System"}}},
}

func (s *Server) attackMitreByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeJSON(w, 200, map[string]any{"items": []any{}, "tactics": []any{}})
		return
	}
	findings, _, err := s.m.pg.ListFindingsPage(db.FindingFilter{TaskID: id}, 1, 500)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	type item struct {
		FindingID string     `json:"finding_id"`
		Name      string     `json:"name"`
		VulnClass string     `json:"vulnclass"`
		Severity  string     `json:"severity"`
		Tags      []mitreTag `json:"tags"`
	}
	items := []item{}
	tacticCount := map[string]int{}
	for _, f := range findings {
		if f == nil {
			continue
		}
		key := strings.ToLower(f.VulnClass + " " + f.Name)
		seen := map[string]bool{}
		var tags []mitreTag
		for _, m := range mitreMap {
			hit := false
			for _, kw := range m.match {
				if strings.Contains(key, kw) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			for _, t := range m.tags {
				if seen[t.TechniqueID] {
					continue
				}
				seen[t.TechniqueID] = true
				tags = append(tags, t)
				tacticCount[t.Tactic]++
			}
		}
		if len(tags) == 0 {
			continue
		}
		nm := f.Name
		if nm == "" {
			nm = f.VulnClass
		}
		items = append(items, item{FindingID: i64s(f.ID), Name: nm, VulnClass: f.VulnClass, Severity: f.Severity, Tags: tags})
	}
	type tc struct {
		Tactic string `json:"tactic"`
		Count  int    `json:"count"`
	}
	tactics := []tc{}
	for k, v := range tacticCount {
		tactics = append(tactics, tc{k, v})
	}
	sort.SliceStable(tactics, func(i, j int) bool { return tactics[i].Count > tactics[j].Count })
	writeJSON(w, 200, map[string]any{"items": items, "tactics": tactics, "mapped": len(items)})
}
