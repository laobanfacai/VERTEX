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

// curatorTools returns the curator-only knowledge tools: browse the corpus by
// dimension and edit an entry's classification. They are deliberately NOT part
// of knowledgeTools() — a worker may search and append, but it must not
// rewrite or re-classify the shared corpus. Only the curator agent gets them.
func (t *ToolSet) curatorTools() []actool.CoreTool {
	if t.kb == nil {
		return nil
	}
	return []actool.CoreTool{t.listKnowledge(), t.updateKnowledge()}
}

// KnowledgeCuratorTools returns the full knowledge tool set a curator agent
// needs (search / categories / add / list / update). Exported so the server
// can seed them into the tools table with a curator binding. Returns ok=false
// when the shared knowledge store is not wired yet (the tools degrade to nil
// and are skipped).
func KnowledgeCuratorTools(ts *ToolSet) ([]actool.CoreTool, bool) {
	if ts == nil || ts.kb == nil {
		return nil, false
	}
	return append(ts.knowledgeTools(), ts.curatorTools()...), true
}

func (t *ToolSet) searchKnowledge() actool.CoreTool {
	return readTool("search_knowledge",
		"Search the shared and task-specific knowledge base for relevant methodology, authorization notes, scoring rules, and evidence standards. Use natural-language queries. Narrow with the optional filter dimensions (categories/polarity/verified/component/cve/language/tags/action/asset) when you need a specific slice of the corpus.",
		obj(map[string]any{
			"query":      str("Search topic"),
			"top_k":      intp("Maximum results (default 5)"),
			"categories": arr("Optional: restrict to these categories (e.g. sqli, auth-bypass, recon)"),
			"polarity":   arr("Optional: 'positive' (ammo) | 'negative' (pitfalls). Empty = both"),
			"verified":   map[string]any{"type": "boolean", "description": "Optional: true = only verified entries, false = only unverified"},
			"source":     arr("Optional: manual | upload | migrated | agent | finding"),
			"component":  str("Optional: component/product name, e.g. nginx, log4j"),
			"cve":        str("Optional: CVE id, e.g. CVE-2021-44228"),
			"language":   str("Optional: target language/stack, e.g. java, php, go"),
			"tags":       arr("Optional: match documents carrying ANY of these tags"),
			"action":     str("Optional: related engagement/project name"),
			"asset":      str("Optional: related asset target"),
		}, "query"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				Query      string   `json:"query"`
				TopK       int      `json:"top_k"`
				Categories []string `json:"categories"`
				Polarity   []string `json:"polarity"`
				Verified   *bool    `json:"verified"`
				Source     []string `json:"source"`
				Component  string   `json:"component"`
				CVE        string   `json:"cve"`
				Language   string   `json:"language"`
				Tags       []string `json:"tags"`
				Action     string   `json:"action"`
				Asset      string   `json:"asset"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.Query) == "" && len(req.Categories) == 0 && len(req.Tags) == 0 &&
				len(req.Polarity) == 0 && len(req.Source) == 0 && req.Verified == nil &&
				strings.TrimSpace(req.Component) == "" && strings.TrimSpace(req.CVE) == "" &&
				strings.TrimSpace(req.Language) == "" && strings.TrimSpace(req.Action) == "" &&
				strings.TrimSpace(req.Asset) == "" {
				return actool.Errorf("query is required"), nil
			}
			if req.TopK <= 0 || req.TopK > 20 {
				req.TopK = 5
			}
			f := db.KnowledgeFilter{
				Query:      req.Query,
				TopK:       req.TopK,
				Categories: req.Categories,
				Polarity:   req.Polarity,
				Verified:   req.Verified,
				Source:     req.Source,
				Tags:       req.Tags,
				Component:  req.Component,
				CVE:        req.CVE,
				Language:   req.Language,
				Action:     req.Action,
				Asset:      req.Asset,
			}
			hits, mode, err := t.kb.SearchAndLogFiltered(ctx, req.Query, t.taskID, f, t.worker)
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
			"component":  str("可选：涉及的组件/产品名，如 nginx、log4j"),
			"language":   str("可选：目标语言/技术栈，如 java、php、go"),
			"tags":       arr("可选：标签列表，如 [\"sqli\",\"mysql\",\"绕过\"]"),
			"action":     str("可选：关联的行动/项目名"),
			"asset":      str("可选：关联的资产目标"),
			"global":     map[string]any{"type": "boolean", "description": "可选：true=写入全局知识库(跨任务可见)；默认 false=仅当前任务"},
		}, "title", "content"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.kb == nil {
				return actool.Errorf("知识库不可用"), nil
			}
			var req struct {
				Title     string   `json:"title"`
				Content   string   `json:"content"`
				Category  string   `json:"category"`
				Polarity  string   `json:"polarity"`
				CVE       string   `json:"cve"`
				SourceURL string   `json:"source_url"`
				Component string   `json:"component"`
				Language  string   `json:"language"`
				Tags      []string `json:"tags"`
				Action    string   `json:"action"`
				Asset     string   `json:"asset"`
				Global    bool     `json:"global"`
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
				Component: strings.TrimSpace(req.Component),
				Language:  strings.TrimSpace(req.Language),
				Tags:      strings.Join(req.Tags, ","),
				Action:    strings.TrimSpace(req.Action),
				Asset:     strings.TrimSpace(req.Asset),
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

// listKnowledge browses the corpus with the same filter dimensions as
// search_knowledge, but without semantic ranking — it is the curator's
// inventory tool (see list/curate knowledge entries). Content is truncated so
// a large corpus doesn't flood the context.
func (t *ToolSet) listKnowledge() actool.CoreTool {
	return readTool("list_knowledge",
		"列出知识库条目（可按分类/极性/核验状态/组件/CVE/语言/标签/行动/资产筛选）。用于盘点与整理知识库：先列目录，再按需看单条正文（用 get_knowledge 读取全文）。",
		obj(map[string]any{
			"limit":      intp("最多返回条数（默认 30，最大 100）"),
			"categories": arr("可选：限定分类"),
			"polarity":   arr("可选：'positive' | 'negative'"),
			"verified":   map[string]any{"type": "boolean", "description": "可选：true=只看已核验，false=只看未核验"},
			"source":     arr("可选：manual | upload | migrated | agent | finding"),
			"component":  str("可选：组件/产品名"),
			"cve":        str("可选：CVE 编号"),
			"language":   str("可选：语言/技术栈"),
			"tags":       arr("可选：标签（匹配任一）"),
			"action":     str("可选：行动/项目名"),
			"asset":      str("可选：资产目标"),
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				Limit      int      `json:"limit"`
				Categories []string `json:"categories"`
				Polarity   []string `json:"polarity"`
				Verified   *bool    `json:"verified"`
				Source     []string `json:"source"`
				Component  string   `json:"component"`
				CVE        string   `json:"cve"`
				Language   string   `json:"language"`
				Tags       []string `json:"tags"`
				Action     string   `json:"action"`
				Asset      string   `json:"asset"`
			}
			_ = json.Unmarshal(in, &req)
			if req.Limit <= 0 || req.Limit > 100 {
				req.Limit = 30
			}
			f := db.KnowledgeFilter{
				TopK:       req.Limit,
				Categories: req.Categories, Polarity: req.Polarity, Verified: req.Verified,
				Source: req.Source, Tags: req.Tags,
				Component: req.Component, CVE: req.CVE, Language: req.Language,
				Action: req.Action, Asset: req.Asset,
			}
			docs, err := t.kb.BrowseDocs(t.taskID, f)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("列出知识库失败: %v", err)), nil
			}
			if len(docs) == 0 {
				return actool.Text("没有匹配的条目。"), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%d 条：\n", len(docs))
			for i, h := range docs {
				tag := "弹药"
				if h.Polarity == "negative" {
					tag = "踩坑"
				}
				if h.Verified {
					tag += "·已核验"
				}
				meta := make([]string, 0, 6)
				if h.Component != "" {
					meta = append(meta, "组件="+h.Component)
				}
				if h.Language != "" {
					meta = append(meta, "语言="+h.Language)
				}
				if h.CVE != "" {
					meta = append(meta, h.CVE)
				}
				if h.Tags != "" {
					meta = append(meta, "标签="+h.Tags)
				}
				if h.Action != "" {
					meta = append(meta, "行动="+h.Action)
				}
				if h.Asset != "" {
					meta = append(meta, "资产="+h.Asset)
				}
				metaStr := ""
				if len(meta) > 0 {
					metaStr = " | " + strings.Join(meta, " | ")
				}
				fmt.Fprintf(&b, "\n%d. #%d [%s|%s] %s%s\n", i+1, h.ID, h.Category, tag, h.Title, metaStr)
			}
			return actool.Text(b.String()), nil
		})
}

// updateKnowledge edits an existing entry's body and/or its classification
// axes. This is the curator's write half: it fixes duplicates, polarity
// mislabels, missing dimensions, and vague titles.
func (t *ToolSet) updateKnowledge() actool.CoreTool {
	return writeTool("update_knowledge",
		"修改一条已有知识条目：改正文/标题，或修正分类维度（category/polarity/verified/cve/component/language/tags/action/asset）。只传要改的字段；不传的保持原样。polarity=positive 记「弹药」，negative 记「踩坑」。整理知识库时用这个，别重复新增近似条目。",
		obj(map[string]any{
			"doc_id":    intp("要修改的知识条目 id（list_knowledge / search_knowledge 返回的 #id）"),
			"title":     str("可选：新标题"),
			"content":   str("可选：新正文"),
			"category":  str("可选：分类"),
			"polarity":  str("可选：positive(弹药) | negative(踩坑)"),
			"verified":  map[string]any{"type": "boolean", "description": "可选：是否已核验"},
			"cve":       str("可选：CVE 编号"),
			"component": str("可选：组件/产品名"),
			"language":  str("可选：语言/技术栈"),
			"tags":      arr("可选：标签列表（整体替换）"),
			"action":    str("可选：行动/项目名"),
			"asset":     str("可选：资产目标"),
		}, "doc_id"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				DocID     int64    `json:"doc_id"`
				Title     *string  `json:"title"`
				Content   *string  `json:"content"`
				Category  *string  `json:"category"`
				Polarity  *string  `json:"polarity"`
				Verified  *bool    `json:"verified"`
				CVE       *string  `json:"cve"`
				Component *string  `json:"component"`
				Language  *string  `json:"language"`
				Tags      []string `json:"tags"`
				HasTags   bool     `json:"-"`
				Action    *string  `json:"action"`
				Asset     *string  `json:"asset"`
			}
			_ = json.Unmarshal(in, &req)
			if req.DocID <= 0 {
				return actool.Errorf("doc_id 必填"), nil
			}
			cur, err := t.kb.Doc(req.DocID)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("读取条目失败: %v", err)), nil
			}
			if cur == nil {
				return actool.Errorf(fmt.Sprintf("条目 #%d 不存在", req.DocID)), nil
			}
			doc := *cur
			if req.Title != nil {
				doc.Title = *req.Title
			}
			if req.Content != nil {
				doc.Content = *req.Content
			}
			if req.Category != nil {
				doc.Category = *req.Category
			}
			if req.Polarity != nil {
				doc.Polarity = *req.Polarity
			}
			if req.Verified != nil {
				doc.Verified = *req.Verified
			}
			if req.CVE != nil {
				doc.CVE = *req.CVE
			}
			if req.Component != nil {
				doc.Component = *req.Component
			}
			if req.Language != nil {
				doc.Language = *req.Language
			}
			if req.Tags != nil {
				doc.Tags = strings.Join(req.Tags, ",")
			}
			if req.Action != nil {
				doc.Action = *req.Action
			}
			if req.Asset != nil {
				doc.Asset = *req.Asset
			}
			if err := t.kb.UpdateDoc(ctx, req.DocID, &doc); err != nil {
				return actool.Errorf(fmt.Sprintf("更新失败: %v", err)), nil
			}
			return actool.Text(fmt.Sprintf("knowledge updated: #%d", req.DocID)), nil
		})
}

var _ = knowledge.Service{}
