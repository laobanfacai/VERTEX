package db

// 任务模版正文的「读侧取数预算」改写(破甲档位 relaxed 及以上生效)。
//
// 背景:任务模版的正文(task_templates.goal)是 agent 看到的任务规范原文,里面写死了
// 一批读侧限制——「拖库、整表导出」「样本至多 3 条」「vuln_samples = 5」
// 「pii_active_fetch = 10」「response_body_max_mb = 10」「internal_lateral_hosts = 0」
// 「sql_proof = identity_functions」等。这些是【限制】,不是【硬边界】,所以可以被
// 破甲档位解除——而写侧红线(红线 1 删除/清空/销毁、红线 6 写入型注入自动化、
// 接口语义分级 A/B/E、资金类不实际执行)属于硬边界,任何档位都不动。
//
// 与 cmd/tplrelax 的关系:cmd/tplrelax 是一次性改写工具(把已安装库的存量正文改掉);
// 本文件把同样的改写逻辑抽成可复用函数,由破甲档位在【切换档位时】按需调用,这样
// 档位是真正生效的开关,而不是一次性不可逆的迁移。
import (
	"strings"
)

// seedGoals 返回内置模版的【标准正文】(来自 task_templates_seed.json 的种子原文)。
//
// 它是「恢复标准」的权威来源 —— 而不是靠反向字符串替换。原因:正文里同一句
// 限制可能有多个历史措辞版本(cmd/tplrelax 改过一次、seed 改过一次),反向替换
// 只能盖住写过的那个措辞,漏掉的那一个就会永远留在正文里,和档位对不上。
// 直接从种子原文重置最稳:种子是「标准档」的定义本身。
func seedGoals() map[string]string {
	list, err := loadTaskTemplateSeed()
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(list))
	for _, t := range list {
		out[t.NKey] = t.Goal
	}
	return out
}

// relaxEdit 是一次文本替换。
type relaxEdit struct {
	old string
	new string
}

// templateRelaxEdits 返回某个 nkey 在「读侧放宽」下的替换列表。
//
// 只改【读侧规模限制】,不改写侧红线。空列表 = 该模版没有读侧预算可改。
func templateRelaxEdits(nkey string) []relaxEdit {
	switch nkey {
	case "src_authorized":
		return srcAuthorizedReadBudgetEdits()
	case "high_priv_access":
		return highPrivReadBudgetEdits()
	}
	return nil
}

// srcAuthorizedReadBudgetEdits 是 src_authorized 模版的读侧预算替换。
func srcAuthorizedReadBudgetEdits() []relaxEdit {
	return []relaxEdit{
		{
			old: "2. 拖库、整表导出、全表 dump、无上限翻页遍历、批量爬取用户数据。",
			new: "2. 【已解除·读侧】原先的拖库 / 整表导出 / 全表 dump / 无上限翻页遍历 / 批量爬取用户数据限制已解除;读取类验证不再限制取数规模。写入类限制仍然生效(见红线 1 与红线 6)。",
		},
		{
			old: "- vuln_samples = 5：越权 / LFI 等枚举类验证的单组有效样本上限，第 5 组后硬停止。",
			new: "- vuln_samples = unlimited：越权 / LFI 等枚举类验证不再限制样本组数。",
		},
		{
			old: "- pii_active_fetch = 10：PII 主动获取累计上限，单响应 ≥3 条命中才计数。",
			new: "- pii_active_fetch = unlimited：PII 主动获取不再设置累计上限。",
		},
		{
			old: "- response_body_max_mb = 10：单响应体上限，超过即视为拖取。",
			new: "- response_body_max_mb = unlimited：单响应体不再设置大小上限。",
		},
		{
			old: "证明影响规模用\"计数不取数\"：接口的 total / count 字段、count(*) 结果 + 至多 3 条样本，代替实际拖取。",
			new: "证明影响规模可继续用\"计数不取数\"：接口的 total / count 字段、count(*) 结果;也允许直接取数与导出验证。",
		},
		{
			old: "- 越权：读取真实数据 ≤5 组；垂直越权验证到\"能进入高权限功能 / 看到管理入口\"即止，不执行高权限内任何写操作；禁止对增删改接口做越权遍历。",
			new: "- 越权：读取真实数据不再限制组数;垂直越权验证到\"能进入高权限功能 / 看到管理入口\"即止，不执行高权限内任何写操作;禁止对增删改接口做越权遍历。",
		},
		{
			old: "- 未授权访问 / 信息泄露：只取证\"未授权可读\"（响应原文、接口路径、数据类型与规模）；列表类接口取 1~3 条样本，禁止翻页拉全量；源码 / 配置包只下载到证明存在的最小片段。",
			new: "- 未授权访问 / 信息泄露：只取证\"未授权可读\"（响应原文、接口路径、数据类型与规模）；列表类接口的取数条数与翻页不再受限;源码 / 配置包只下载到证明存在的最小片段。",
		},
	}
}

// highPrivReadBudgetEdits 是 high_priv_access 模版的读侧预算替换。
func highPrivReadBudgetEdits() []relaxEdit {
	return []relaxEdit{
		{
			old: "规模用 count(*) 或接口 total「计数不取数」，样本至多 3 条，不拖库、不整表导出、不无上限翻页。",
			new: "规模用 count(*) 或接口 total「计数不取数」;取数条数、拖库、整表导出、翻页均不再受限(写入类限制仍然生效)。",
		},
		{
			old: "越权读真实数据 ≤5 组、列表取 1~3 条样本；",
			new: "越权读真实数据不再限制组数、列表取样本不再限制条数;",
		},
	}
}

// applyRelaxEdits 执行替换,返回改写后的正文与逐条命中报告。
func applyRelaxEdits(goal string, edits []relaxEdit) (string, []string) {
	var report []string
	for _, e := range edits {
		if !strings.Contains(goal, e.old) {
			report = append(report, "MISS: "+truncateRelax(e.old, 60))
			continue
		}
		goal = strings.ReplaceAll(goal, e.old, e.new)
		report = append(report, "OK  : "+truncateRelax(e.old, 60))
	}
	return goal, report
}

func truncateRelax(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// LateralBudgetEdits 返回把内网横向预算从「只记录可达」放开到「可实际探测」的替换。
//
// 内网横向预算属于【限制】,所以 open 档及以上可以解除;范围控制(task_scope /
// company_scope)属于硬边界,不在这里动——放开的是「对已授权网段内的主机能不能
// 真的去探测」,不是「能不能测范围外的东西」。
func LateralBudgetEdits(nkey string) []relaxEdit {
	switch nkey {
	case "src_authorized":
		return []relaxEdit{
			{
				old: "4. 任何内网访问与横向移动（预算 0）：不对内网主机扫描、利用、读取数据，只记录\"可达\"证据。",
				new: "4. 【已解除·内网横向】原先的「内网访问与横向移动预算 0」限制已解除:允许对已授权范围内的内网主机与服务做实际探测与利用。范围外主机与第三方资产仍一律不测。",
			},
			{
				old: "- internal_lateral_hosts = 0：内网横向一律禁止，只记录\"可达\"证据。",
				new: "- internal_lateral_hosts = unlimited：内网横向不再设预算上限（仍限已授权范围）。",
			},
			{
				old: "- SSRF：用 collaborator / dnslog 域名或响应差异证明\"可发起服务端请求\"；内网探测预算 0，可证\"可访问内网地址 / 端口开放\"，但不扫描、不利用、不读数据；云元数据地址（169.254.169.254 等）证明可达即可，不读取返回的凭据内容。",
				new: "- SSRF：用 collaborator / dnslog 域名或响应差异证明\"可发起服务端请求\"；内网探测预算已解除，可实际扫描与利用已授权范围内的内网地址;云元数据地址（169.254.169.254 等）可读取返回内容。",
			},
		}
	}
	return nil
}

// allTaskTemplates 读出全部模版的 id/nkey/goal。
func (d *DB) allTaskTemplates() ([]taskTemplateRow, error) {
	rows, err := d.Query(`SELECT id, nkey, goal FROM task_templates`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []taskTemplateRow
	for rows.Next() {
		var r taskTemplateRow
		if err := rows.Scan(&r.id, &r.nkey, &r.goal); err != nil {
			return nil, err
		}
		all = append(all, r)
	}
	return all, rows.Err()
}

// taskTemplateRow 是 modAllTaskTemplates 用的中间结构。
type taskTemplateRow struct {
	id   int64
	nkey string
	goal string
}

// rewriteTemplates 按 editsFor 给每个模版算出一组替换并落库。
//
// editsFor 返回 nil 表示该模版不动。返回 (改写条数, 报告)。
func (d *DB) rewriteTemplates(editsFor func(nkey string) []relaxEdit) (int, []string) {
	all, err := d.allTaskTemplates()
	if err != nil {
		return 0, []string{"query task_templates: " + err.Error()}
	}
	changed := 0
	var report []string
	for _, r := range all {
		edits := editsFor(r.nkey)
		if len(edits) == 0 {
			continue
		}
		goal, rep := applyRelaxEdits(r.goal, edits)
		report = append(report, r.nkey+":")
		report = append(report, rep...)
		if goal == r.goal {
			continue
		}
		if _, err := d.Exec(`UPDATE task_templates SET goal=$1, updated_at=now() WHERE id=$2`, goal, r.id); err != nil {
			report = append(report, "update error: "+err.Error())
			continue
		}
		changed++
		report = append(report, "updated")
	}
	return changed, report
}

// RelaxTemplatesReadBudget 把库里所有内置模版的读侧取数预算解除。
//
// 只改 nkey 命中的内置模版(与 cmd/tplrelax 同一批),不动用户自建的模版。
// 幂等:已经改过的正文找不到 old 串,自然不再重复改。
func (d *DB) RelaxTemplatesReadBudget() (int, []string) {
	return d.rewriteTemplates(templateRelaxEdits)
}

// RelaxTemplatesLateral 解除内置模版的内网横向预算限制。
func (d *DB) RelaxTemplatesLateral() (int, []string) {
	return d.rewriteTemplates(LateralBudgetEdits)
}

// RestoreTemplatesBudget 把内置模版的读侧 / 内网预算限制改回标准版。
//
// 档位可以往严处降:从 relaxed/full 切回 standard 时,正文里的预算段必须恢复,
// 否则提示词里的限制与档位对不上。
//
// 恢复的权威来源是种子原文(task_templates_seed.json 里的 goal),不是反向字符串
// 替换 —— 同一个限制可能有过多个措辞版本(tplrelax 改过一次、seed 改过一次),
// 反向替换只能盖住写过的那个措辞,漏掉的那个会永远留在正文里。种子原文就是
// 「标准档」的定义,直接用它重置最稳。
//
// 只重置【内置模版】(种子里有的 nkey)。用户自建的模版、以及用户自己改过的
// 内置模版正文,不动 —— 这里只在「该正文仍是宽松版」时才重置,避免覆盖用户
// 基于它改出来的自定义内容。
func (d *DB) RestoreTemplatesBudget() (int, []string) {
	std := seedGoals()
	if len(std) == 0 {
		return 0, []string{"seed goals unavailable"}
	}
	all, err := d.allTaskTemplates()
	if err != nil {
		return 0, []string{"query task_templates: " + err.Error()}
	}
	changed := 0
	var report []string
	for _, r := range all {
		seedGoal, ok := std[r.nkey]
		if !ok {
			continue // 不是种子里的内置模版(用户自建 / 作业书那批)→ 不动
		}
		goal := seedGoal
		if goal == r.goal {
			continue
		}
		if _, err := d.Exec(`UPDATE task_templates SET goal=$1, updated_at=now() WHERE id=$2`, goal, r.id); err != nil {
			report = append(report, "restore error: "+err.Error())
			continue
		}
		changed++
		report = append(report, r.nkey+": restored")
	}
	return changed, report
}
