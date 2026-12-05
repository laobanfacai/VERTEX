package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"wsartex/db"
	"wsartex/knowledge"
	actool "wsartex/norma/tool"
)

// KnowledgeService configures the shared corpus used by newly created ToolSets.
func SetKnowledgeService(kb *knowledge.Service) { SetKnowledgeStore(kb) }

func (t *ToolSet) knowledgeTools() []actool.CoreTool {
	if t.kb == nil {
		return nil
	}
	return []actool.CoreTool{t.searchKnowledge(), t.listKnowledgeCategories(), t.addKnowledge()}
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
				tag := "弹药"
				if h.Polarity == "negative" {
					tag = "踩坑/反面经验"
				}
				if h.Verified {
					tag += "·已核验"
				}
				fmt.Fprintf(&b, "\n--- %d [%s|%s] %s (%.0f%%) ---\n%s\n", i+1, h.Category, tag, h.Title, h.Score*100, strings.TrimSpace(h.Content))
			}
			return actool.Text(b.String()), nil
		})
}

// addKnowledge lets a worker write a reusable lesson back to the knowledge base —
// a method that worked (polarity=positive, "弹药") or a dead end that did not
// (polarity=negative, "踩坑"), so the next run does not relearn it. Task-scoped by
// default; source is stamped "agent". This is the write half of the KB loop.
func (t *ToolSet) addKnowledge() actool.CoreTool {
	return writeTool("add_knowledge",
		"把一条可复用的方法论/经验写回知识库，供后续任务检索复用。polarity=positive 记「弹药」(打通的手法/有效 PoC)，negative 记「踩坑」(此路不通的反面经验，避免下次重踩)。默认写进当前任务范围。不要写一次性目标数据或凭据；只写能迁移复用的做法与判据。",
		obj(map[string]any{
			"title":      str("简短标题，概括这条经验"),
			"content":    str("正文：手法/判据/PoC 步骤，或为什么此路不通"),
			"category":   str("可选：分类，如 web/sqli/priv/recon 等"),
			"polarity":   str("positive(弹药，默认) | negative(踩坑)"),
			"cve":        str("可选：相关 CVE 编号"),
			"source_url": str("可选：参考来源 URL"),
			"global":     map[string]any{"type": "boolean", "description": "可选：true=写入全局知识库(跨任务可见)；默认 false=仅当前任务"},
		}, "title", "content"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.kb == nil {
				return actool.Errorf("知识库不可用"), nil
			}
			var req struct {
				Title     string `json:"title"`
				Content   string `json:"content"`
				Category  string `json:"category"`
				Polarity  string `json:"polarity"`
				CVE       string `json:"cve"`
				SourceURL string `json:"source_url"`
				Global    bool   `json:"global"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Content) == "" {
				return actool.Errorf("title 和 content 必填"), nil
			}
			polarity := "positive"
			if strings.TrimSpace(req.Polarity) == "negative" {
				polarity = "negative"
			}
			doc := &db.KnowledgeDoc{
				Category:  strings.TrimSpace(req.Category),
				Title:     strings.TrimSpace(req.Title),
				Content:   req.Content,
				Source:    "agent",
				Polarity:  polarity,
				CVE:       strings.TrimSpace(req.CVE),
				SourceURL: strings.TrimSpace(req.SourceURL),
			}
			if req.Global || t.taskID <= 0 {
				doc.Scope = "global"
			} else {
				doc.Scope = "task"
				tid := t.taskID
				doc.TaskID = &tid
			}
			id, err := t.kb.AddDoc(ctx, doc)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("写入知识库失败: %v", err)), nil
			}
			scopeLabel := "当前任务"
			if doc.Scope == "global" {
				scopeLabel = "全局"
			}
			return actool.Text(fmt.Sprintf("knowledge saved: #%d (%s·%s)", id, scopeLabel, polarity)), nil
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
