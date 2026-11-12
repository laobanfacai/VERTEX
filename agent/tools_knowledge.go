package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"wsartex/knowledge"
	actool "wsartex/norma/tool"
)

// KnowledgeService configures the shared corpus used by newly created ToolSets.
func SetKnowledgeService(kb *knowledge.Service) { SetKnowledgeStore(kb) }

func (t *ToolSet) knowledgeTools() []actool.CoreTool {
	if t.kb == nil {
		return nil
	}
	return []actool.CoreTool{t.searchKnowledge(), t.listKnowledgeCategories()}
}

func (t *ToolSet) searchKnowledge() actool.CoreTool {
	return readTool("search_knowledge",
		"Search the shared and task-specific knowledge base for relevant methodology, authorization notes, scoring rules, and evidence standards. Use natural-language queries.",
		obj(map[string]any{"query": str("Search topic"), "top_k": intp("Maximum results (default 5)")}, "query"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				Query string `json:"query"`
				TopK  int    `json:"top_k"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.Query) == "" {
				return actool.Errorf("query is required"), nil
			}
			if req.TopK <= 0 || req.TopK > 20 {
				req.TopK = 5
			}
			hits, mode, err := t.kb.SearchAndLog(ctx, req.Query, t.taskID, req.TopK, t.worker)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("knowledge search failed: %v", err)), nil
			}
			if len(hits) == 0 {
				return actool.Text("No relevant knowledge found."), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Search mode: %s; %d results\n", mode, len(hits))
			for i, h := range hits {
				fmt.Fprintf(&b, "\n--- %d [%s] %s (%.0f%%) ---\n%s\n", i+1, h.Category, h.Title, h.Score*100, strings.TrimSpace(h.Content))
			}
			return actool.Text(b.String()), nil
		})
}

func (t *ToolSet) listKnowledgeCategories() actool.CoreTool {
	return readTool("list_knowledge_categories", "List categories available in the global and current task knowledge base.", obj(map[string]any{}),
		func(context.Context, json.RawMessage) (actool.Result, error) {
			cats, err := t.kb.Categories(t.taskID)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("cannot read categories: %v", err)), nil
			}
			if len(cats) == 0 {
				return actool.Text("No knowledge categories yet."), nil
			}
			return actool.Text(strings.Join(cats, "\n- ")), nil
		})
}

var _ = knowledge.Service{}
