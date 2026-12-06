package agent

// Skill 预查（SkillPreflightBlock）：worker 领取意图、开跑前，平台按本意图
// 在【该 agent 可见的 skill】里做一次关键词匹配，把最可能用得上的 skill
// 名称 + 一句话用途作为「参考块」注入 system 提示。
//
// 目的：老魏版 ARTEX 有「Skill 预查」——worker 不用每次自己想起来去翻
// 技能清单，而是由平台先点名。这一层只做**点名 + 一句话说明**，不注入
// skill 正文（正文由 worker 自行调用 Skill 工具加载，避免上下文膨胀）。
//
// 纪律：默认关（与知识库预查一致）；条数有上限；匹配不中静默不注入。

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
)

// SkillPreflightEnabled gates the pre-run skill reference block. Wired from
// the server (settings). nil/false = off (default).
var SkillPreflightEnabled func() bool

// SkillPreflightTopK resolves how many skill hints to inject. nil/<=0 → default.
var SkillPreflightTopK func() int

const (
	defaultSkillPreflightTopK = 3
	maxSkillPreflightTopK     = 6
	skillPreflightDescRunes   = 160
	skillPreflightMinHit      = 2 // 至少命中这么多关键词才点名，避免误报
)

// SkillHint is one installed skill's identity, used for preflight matching.
// Exported so the server can build the index from the skill registry.
type SkillHint struct {
	Name        string
	Description string
	Keywords    []string
}

// skillPreflightByAgent holds map[agentKey][]SkillHint — the preflight may only
// name skills the agent can actually see (visibility is a security boundary:
// naming an invisible skill would leak its existence).
var skillPreflightByAgent atomic.Value // map[string][]SkillHint

// SetSkillPreflightIndex wires the visible skills (name + description + cwe
// tags) of one agent, used by the preflight matcher. The server rebuilds it
// whenever the skill directory / visibility bindings change.
func SetSkillPreflightIndex(agentKey string, list []SkillHint) {
	m, _ := skillPreflightByAgent.Load().(map[string][]SkillHint)
	next := make(map[string][]SkillHint, len(m)+1)
	for k, v := range m {
		next[k] = v
	}
	next[agentKey] = list
	skillPreflightByAgent.Store(next)
}

// SkillPreflightHints returns the indexed hints for an agent (nil when none).
func SkillPreflightHints(agentKey string) []SkillHint {
	m, _ := skillPreflightByAgent.Load().(map[string][]SkillHint)
	return m[agentKey]
}

func skillPreflightEnabled() bool {
	return SkillPreflightEnabled != nil && SkillPreflightEnabled()
}

func skillPreflightTopK() int {
	if SkillPreflightTopK != nil {
		if k := SkillPreflightTopK(); k > 0 {
			if k > maxSkillPreflightTopK {
				return maxSkillPreflightTopK
			}
			return k
		}
	}
	return defaultSkillPreflightTopK
}

// skillPreflightBlock matches the intent text against the installed skills and
// returns a reference block naming the best candidates. Returns "" when the
// feature is off, no skills are indexed, or nothing matches.
func skillPreflightBlock(ctx context.Context, agentKey string, payload json.RawMessage) string {
	if !skillPreflightEnabled() {
		return ""
	}
	list := SkillPreflightHints(agentKey)
	if len(list) == 0 {
		return ""
	}
	var p struct {
		Summary   string   `json:"summary"`
		ChainTags []string `json:"chain_tags"`
	}
	_ = json.Unmarshal(payload, &p)
	text := strings.ToLower(strings.TrimSpace(p.Summary))
	if len(p.ChainTags) > 0 {
		text += " " + strings.ToLower(strings.Join(p.ChainTags, " "))
	}
	if text == "" {
		return ""
	}

	type scored struct {
		h     SkillHint
		score int
	}
	var hits []scored
	for _, s := range list {
		score := 0
		// name tokens are strong signals (the model would search for them)
		for _, tok := range tokenize(s.Name) {
			if len(tok) < 3 {
				continue
			}
			if strings.Contains(text, tok) {
				score += 3
			}
		}
		// description tokens: weaker, but they carry the trigger phrasing
		// ("当目标是…时调用").
		for _, tok := range tokenize(s.Description) {
			if len(tok) < 4 {
				continue
			}
			if strings.Contains(text, tok) {
				score++
			}
		}
		// cwe tags: an intent mentioning CWE-xxx points straight at a skill
		for _, cwe := range s.Keywords {
			if cwe == "" {
				continue
			}
			if strings.Contains(text, strings.ToLower(cwe)) {
				score += 2
			}
		}
		if score >= skillPreflightMinHit {
			hits = append(hits, scored{s, score})
		}
	}
	if len(hits) == 0 {
		return ""
	}
	// stable sort: score desc, then name asc
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].h.Name < hits[j].h.Name
	})
	topK := skillPreflightTopK()
	if len(hits) > topK {
		hits = hits[:topK]
	}

	var b strings.Builder
	b.WriteString("\n\n【Skill 预查(平台按本意图在可见 skill 中匹配,供参考)】")
	b.WriteString("下列 skill 可能与本意图匹配——若确实适用,用 Skill 工具加载其完整步骤后执行;不适用就忽略,不要硬套。")
	for i, h := range hits {
		desc := strings.TrimSpace(h.h.Description)
		if r := []rune(desc); len(r) > skillPreflightDescRunes {
			desc = string(r[:skillPreflightDescRunes]) + "…"
		}
		fmt.Fprintf(&b, "\n%d. %s —— %s", i+1, h.h.Name, desc)
	}
	return b.String()
}

// tokenize splits a name/description into lowercase tokens. ASCII words split
// on separators; CJK characters are emitted individually (Chinese has no word
// separators) so a single-character intent keyword still matches.
func tokenize(s string) []string {
	s = strings.ToLower(s)
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() >= 2 {
			out = append(out, cur.String())
		}
		cur.Reset()
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			cur.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			flush()
		case r > 127:
			flush()
			out = append(out, string(r))
		default:
			flush()
		}
	}
	flush()
	return out
}
