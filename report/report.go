// Package report renders a deliverable Markdown report from the exploration
// graph: confirmed findings (with severity/evidence) (docs §15 P5).
package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"wsartex/db"
)

// Input bundles what the report needs.
type Input struct {
	Title       string
	Goal        string
	GeneratedAt time.Time
	AssetCounts map[string]int
	Findings    []*db.Node
	// Audience selects the rendering. "" / "tech" = full technical report (with PoC);
	// "exec" = management edition: risk-first, severity table, no PoC/technical detail.
	Audience string
}

type findingView struct {
	VulnClass string
	Name      string
	Severity  string
	Summary   string
	PoC       string
}

func parseFinding(n *db.Node) findingView {
	var p struct {
		VulnClass string `json:"vulnclass"`
		Name      string `json:"name"`
		Severity  string `json:"severity"`
		Summary   string `json:"summary"`
		Evidence  struct {
			PoC string `json:"poc"`
		} `json:"evidence"`
	}
	_ = json.Unmarshal(n.Payload, &p)
	return findingView{p.VulnClass, p.Name, p.Severity, p.Summary, p.Evidence.PoC}
}

var sevRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "": 4}

// Markdown renders the report. Audience "exec" renders the management edition.
func Markdown(in Input) string {
	if in.Audience == "exec" {
		return markdownExec(in)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# 渗透测试报告 — %s\n\n", nz(in.Title, "未命名任务"))
	fmt.Fprintf(&b, "- **任务目标**：%s\n", nz(in.Goal, "（未指定）"))
	fmt.Fprintf(&b, "- **生成时间**：%s\n\n", in.GeneratedAt.Format("2006-01-02 15:04:05"))

	// summary
	fmt.Fprintf(&b, "## 摘要\n\n")
	fmt.Fprintf(&b, "- 确认发现：**%d** 个\n", len(in.Findings))
	fmt.Fprintf(&b, "- 资产：")
	var types []string
	for t := range in.AssetCounts {
		types = append(types, t)
	}
	sort.Strings(types)
	for i, t := range types {
		if i > 0 {
			b.WriteString("、")
		}
		fmt.Fprintf(&b, "%s %d", t, in.AssetCounts[t])
	}
	b.WriteString("\n\n")

	// findings
	fmt.Fprintf(&b, "## 发现\n\n")
	if len(in.Findings) == 0 {
		b.WriteString("_本次未确认漏洞。_\n\n")
	} else {
		fs := make([]findingView, 0, len(in.Findings))
		for _, n := range in.Findings {
			fs = append(fs, parseFinding(n))
		}
		sort.SliceStable(fs, func(i, j int) bool { return sevRank[fs[i].Severity] < sevRank[fs[j].Severity] })
		for i, f := range fs {
			fmt.Fprintf(&b, "### %d. [%s] %s\n\n", i+1, strings.ToUpper(nz(f.Severity, "info")), nz(f.Name, nz(f.VulnClass, "未分类")))
			fmt.Fprintf(&b, "%s\n\n", nz(f.Summary, ""))
			if f.PoC != "" {
				fmt.Fprintf(&b, "**PoC / 证据：**\n\n```\n%s\n```\n\n", f.PoC)
			}
		}
	}

	return b.String()
}

// markdownExec renders the executive / management edition: risk posture first, a
// severity count table, and one line per finding (name + business impact), with no
// PoC or technical reproduction detail.
func markdownExec(in Input) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 安全评估报告（管理层版）— %s\n\n", nz(in.Title, "未命名任务"))
	fmt.Fprintf(&b, "- **评估目标**：%s\n", nz(in.Goal, "（未指定）"))
	fmt.Fprintf(&b, "- **生成时间**：%s\n\n", in.GeneratedAt.Format("2006-01-02 15:04:05"))

	// tally by severity
	counts := map[string]int{}
	fs := make([]findingView, 0, len(in.Findings))
	for _, n := range in.Findings {
		f := parseFinding(n)
		fs = append(fs, f)
		counts[nz(f.Severity, "info")]++
	}
	sort.SliceStable(fs, func(i, j int) bool { return sevRank[fs[i].Severity] < sevRank[fs[j].Severity] })

	// risk posture
	posture := "良好"
	if counts["critical"] > 0 {
		posture = "严峻 — 存在可被直接利用的严重风险，建议立即处置"
	} else if counts["high"] > 0 {
		posture = "需关注 — 存在高危风险，建议优先修复"
	} else if counts["medium"] > 0 {
		posture = "一般 — 存在中危风险，建议纳入修复计划"
	}
	fmt.Fprintf(&b, "## 整体风险评级\n\n**%s**\n\n", posture)

	// severity table
	fmt.Fprintf(&b, "## 风险概览\n\n")
	fmt.Fprintf(&b, "| 严重度 | 数量 |\n| --- | ---: |\n")
	for _, lv := range []struct{ key, label string }{{"critical", "严重"}, {"high", "高危"}, {"medium", "中危"}, {"low", "低危"}} {
		fmt.Fprintf(&b, "| %s | %d |\n", lv.label, counts[lv.key])
	}
	fmt.Fprintf(&b, "| **合计** | **%d** |\n\n", len(in.Findings))

	// findings, business-facing one-liners (no PoC)
	fmt.Fprintf(&b, "## 关键风险\n\n")
	if len(fs) == 0 {
		b.WriteString("_本次评估未发现确认风险。_\n\n")
	} else {
		for i, f := range fs {
			fmt.Fprintf(&b, "%d. **[%s] %s** — %s\n", i+1, sevLabel(f.Severity), nz(f.Name, nz(f.VulnClass, "未分类")), nz(firstSentence(f.Summary), "（无摘要）"))
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "## 处置建议\n\n")
	b.WriteString("- 按严重度优先级安排修复，严重与高危项应在最短周期内闭环。\n")
	b.WriteString("- 修复后建议进行复测，确认风险已消除。\n")
	b.WriteString("- 技术细节与复现步骤见《技术版》报告。\n\n")
	return b.String()
}

func sevLabel(s string) string {
	switch s {
	case "critical":
		return "严重"
	case "high":
		return "高危"
	case "medium":
		return "中危"
	case "low":
		return "低危"
	default:
		return "提示"
	}
}

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{"。", ". ", "\n"} {
		if idx := strings.Index(s, sep); idx > 0 {
			return strings.TrimSpace(s[:idx])
		}
	}
	if len([]rune(s)) > 120 {
		return string([]rune(s)[:120]) + "…"
	}
	return s
}

func nz(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}
