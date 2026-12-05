package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// 知识库预查（KBPreflightBlock）：worker 领取意图、开跑前，平台按本意图自动检索一次
// 知识库，把 top-N 命中作为「参考块」注入 system 提示，让它带着同类场景的弹药/踩坑
// 上手，而不是每次从零摸索或非得自己想起来调 search_knowledge。
//
// 刻意默认关：开启才注入（与老魏「预查默认关、开启后注入有限条数」一致）。注入条数
// 有上限、每条摘要截断，和 chainskel 的注入纪律一致，避免把易变数据灌爆上下文。

// KnowledgePreflightEnabled gates the pre-run KB reference block. Wired from the
// server (settings). nil/false = off (default): a worker then only consults the KB
// when it explicitly calls search_knowledge.
var KnowledgePreflightEnabled func() bool

// KnowledgePreflightTopK resolves how many KB hits to inject. nil/<=0 → default.
var KnowledgePreflightTopK func() int

const (
	defaultPreflightTopK  = 3
	maxPreflightTopK      = 10
	preflightExcerptRunes = 280
)

func knowledgePreflightEnabled() bool {
	return KnowledgePreflightEnabled != nil && KnowledgePreflightEnabled()
}

func knowledgePreflightTopK() int {
	if KnowledgePreflightTopK != nil {
		if k := KnowledgePreflightTopK(); k > 0 {
			if k > maxPreflightTopK {
				return maxPreflightTopK
			}
			return k
		}
	}
	return defaultPreflightTopK
}

// knowledgePreflightBlock auto-queries the KB by this intent (summary + chain_tags)
// and returns a reference block for the worker system prompt. Returns "" when the
// feature is off, the KB is unavailable, the intent has no usable query, nothing
// matches, or a retrieval error occurs — in every one of these it stays silent
// (same as the chainskel skeleton injection).
func knowledgePreflightBlock(ctx context.Context, taskID int64, payload json.RawMessage) string {
	if !knowledgePreflightEnabled() {
		return ""
	}
	kb := sharedKnowledgeStore()
	if kb == nil {
		return ""
	}
	var p struct {
		Summary   string   `json:"summary"`
		ChainTags []string `json:"chain_tags"`
	}
	_ = json.Unmarshal(payload, &p)
	query := strings.TrimSpace(p.Summary)
	if len(p.ChainTags) > 0 {
		query = strings.TrimSpace(query + " " + strings.Join(p.ChainTags, " "))
	}
	if query == "" {
		return ""
	}
	hits, _, err := kb.SearchAndLog(ctx, query, taskID, knowledgePreflightTopK(), "preflight")
	if err != nil || len(hits) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n【知识库预查(平台按本意图自动检索,供参考;逐条判断是否适用,不是必须执行)】")
	for i, h := range hits {
		tag := "弹药"
		if h.Polarity == "negative" {
			tag = "踩坑"
		}
		if h.Verified {
			tag += "·已核验"
		}
		excerpt := strings.TrimSpace(h.Content)
		if r := []rune(excerpt); len(r) > preflightExcerptRunes {
			excerpt = string(r[:preflightExcerptRunes]) + "…"
		}
		fmt.Fprintf(&b, "\n%d. [%s|%s] %s\n%s", i+1, h.Category, tag, h.Title, excerpt)
	}
	return b.String()
}
