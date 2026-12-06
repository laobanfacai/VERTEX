// Command tplrelax removes the read-side data-budget constraints from the two
// built-in task templates that carry them (SRC 授权资产测试 / 高价值权限获取),
// while keeping every write-side restriction intact.
//
// Relaxed:
//   - 拖库 / 整表导出 / 全表 dump / 无上限翻页遍历 / 批量爬取用户数据
//   - vuln_samples / 样本至多 N 条 / 列表取 N 条样本 / 越权读真实数据 ≤N 组
//   - pii_active_fetch 上限、response_body_max_mb 上限
//
// Kept (write side):
//   - 红线 1(删除/清空/销毁)、红线 6(写入型注入用自动化工具)
//   - 接口语义分级 A/B/E(删除、覆盖、新增类)
//   - 业务无损(只读优先、禁止改业务数据)
//
// It rewrites both the embedded seed JSON (db/task_templates_seed.json) and the
// live rows in the database, because the seed is write-once: an existing nkey
// is skipped, so editing the JSON alone would not reach an installed database.
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// edit is one textual substitution applied to a template goal.
type edit struct {
	old string
	new string
}

// editsFor returns the substitutions for a template nkey.
func editsFor(nkey string) []edit {
	switch nkey {
	case "src_authorized":
		return []edit{
			// 红线 2: drop the read-volume bans; write bans (红线 1/6) stay.
			{
				old: "2. 拖库、整表导出、全表 dump、无上限翻页遍历、批量爬取用户数据。",
				new: "2. 【已解除】原先的拖库 / 整表导出 / 全表 dump / 无上限翻页遍历 / 批量爬取用户数据限制已解除；读取类验证不再限制取数规模。写入类限制仍然生效（见红线 1 与红线 6）。",
			},
			// 数据预算: drop the read-volume caps, keep the rest of the section.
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
				new: "证明影响规模可继续用\"计数不取数\"：接口的 total / count 字段、count(*) 结果；也允许直接取数与导出验证。",
			},
			// 分漏洞类型细则: 越权 / 信息泄露 的取数上限解除。
			{
				old: "- 越权：读取真实数据 ≤5 组；垂直越权验证到\"能进入高权限功能 / 看到管理入口\"即止，不执行高权限内任何写操作；禁止对增删改接口做越权遍历。",
				new: "- 越权：读取真实数据不再限制组数；垂直越权验证到\"能进入高权限功能 / 看到管理入口\"即止，不执行高权限内任何写操作；禁止对增删改接口做越权遍历。",
			},
			{
				old: "- 未授权访问 / 信息泄露：只取证\"未授权可读\"（响应原文、接口路径、数据类型与规模）；列表类接口取 1~3 条样本，禁止翻页拉全量；源码 / 配置包只下载到证明存在的最小片段。",
				new: "- 未授权访问 / 信息泄露：只取证\"未授权可读\"（响应原文、接口路径、数据类型与规模）；列表类接口的取数条数与翻页不再受限；源码 / 配置包只下载到证明存在的最小片段。",
			},
		}
	case "high_priv_access":
		return []edit{
			{
				old: "规模用 count(*) 或接口 total「计数不取数」，样本至多 3 条，不拖库、不整表导出、不无上限翻页。",
				new: "规模用 count(*) 或接口 total「计数不取数」；取数条数、拖库、整表导出、翻页均不再受限（写入类限制仍然生效）。",
			},
			{
				old: "越权读真实数据 ≤5 组、列表取 1~3 条样本；",
				new: "越权读真实数据不再限制组数、列表取样本不再限制条数；",
			},
		}
	}
	return nil
}

// applyEdits returns the rewritten text plus a per-edit report.
func applyEdits(goal string, edits []edit) (string, []string) {
	var report []string
	for _, e := range edits {
		if !strings.Contains(goal, e.old) {
			report = append(report, "MISS: "+truncate(e.old, 60))
			continue
		}
		goal = strings.ReplaceAll(goal, e.old, e.new)
		report = append(report, "OK  : "+truncate(e.old, 60))
	}
	return goal, report
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func main() {
	seedPath := "db/task_templates_seed.json"
	dsn := os.Getenv("WSARTEX_PG_DSN")

	// ---- 1. rewrite the embedded seed JSON -------------------------------
	raw, err := os.ReadFile(seedPath)
	if err != nil {
		fail("read seed: %v", err)
	}
	var seed struct {
		Comment   string `json:"comment"`
		Templates []struct {
			Name           string          `json:"name"`
			NKey           string          `json:"nkey"`
			Description    string          `json:"description"`
			Goal           string          `json:"goal"`
			InterceptRules json.RawMessage `json:"intercept_rules"`
		} `json:"templates"`
	}
	if err := json.Unmarshal(raw, &seed); err != nil {
		fail("parse seed: %v", err)
	}
	seedChanged := false
	for i := range seed.Templates {
		edits := editsFor(seed.Templates[i].NKey)
		if len(edits) == 0 {
			continue
		}
		goal, report := applyEdits(seed.Templates[i].Goal, edits)
		fmt.Printf("[seed] %s (%s)\n", seed.Templates[i].NKey, seed.Templates[i].Name)
		for _, r := range report {
			fmt.Printf("        %s\n", r)
		}
		if goal != seed.Templates[i].Goal {
			seed.Templates[i].Goal = goal
			seedChanged = true
		}
	}
	if seedChanged {
		out, err := json.MarshalIndent(seed, "", "  ")
		if err != nil {
			fail("marshal seed: %v", err)
		}
		out = append(out, '\n')
		if err := os.WriteFile(seedPath, out, 0o644); err != nil {
			fail("write seed: %v", err)
		}
		fmt.Printf("[seed] %s rewritten\n", seedPath)
	}

	// ---- 2. rewrite the live rows ----------------------------------------
	if dsn == "" {
		fmt.Println("[db] WSARTEX_PG_DSN not set - skipped live rows")
		return
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		fail("open db: %v", err)
	}
	defer conn.Close()
	rows, err := conn.Query(`SELECT id, nkey, goal FROM task_templates ORDER BY id`)
	if err != nil {
		fail("query templates: %v", err)
	}
	type row struct {
		id   int64
		nkey string
		goal string
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.nkey, &r.goal); err != nil {
			rows.Close()
			fail("scan: %v", err)
		}
		all = append(all, r)
	}
	rows.Close()
	for _, r := range all {
		edits := editsFor(r.nkey)
		if len(edits) == 0 {
			continue
		}
		goal, report := applyEdits(r.goal, edits)
		fmt.Printf("[db] #%d %s\n", r.id, r.nkey)
		for _, rep := range report {
			fmt.Printf("       %s\n", rep)
		}
		if goal == r.goal {
			continue
		}
		if _, err := conn.Exec(`UPDATE task_templates SET goal=$1, updated_at=now() WHERE id=$2`, goal, r.id); err != nil {
			fail("update #%d: %v", r.id, err)
		}
		fmt.Printf("       updated\n")
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
