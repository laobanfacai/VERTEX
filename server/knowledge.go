package server

// Knowledge-base HTTP surface: two-layer docs (global + per-task) CRUD, upload,
// keyword/semantic search preview, retrieval logs, and the embedder config.
// The heavy lifting (chunk/embed/retrieve) lives in the knowledge package.

import (
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"wsartex/db"
	"wsartex/knowledge"
)

func (s *Server) kb() *knowledge.Service { return knowledge.NewService(s.m.pg) }

// seedKnowledgeBase 幂等播种内置全局方法论/修复 playbook（按标题去重）。
// 开机异步执行：空库即可用、老库不被覆盖，语义就绪时顺带索引。
func (s *Server) seedKnowledgeBase() {
	n, err := s.kb().SeedGlobalDocs(s.ctx)
	if err != nil {
		log.Printf("[knowledge] 内置文档播种: 新增 %d 后出错: %v", n, err)
		return
	}
	if n > 0 {
		log.Printf("[knowledge] 内置文档播种: 新增 %d 篇全局 playbook", n)
	}
}

func (s *Server) indexKnowledgeAsync(id int64) {
	if err := s.kb().IndexDoc(s.ctx, id); err != nil {
		log.Printf("[knowledge] 索引文档 #%d 失败: %v", id, err)
	}
}

// GET /api/knowledge?scope=&task=
func (s *Server) listKnowledge(w http.ResponseWriter, r *http.Request) {
	scope := r.URL.Query().Get("scope")
	taskID, _ := strconv.ParseInt(r.URL.Query().Get("task"), 10, 64)
	docs, err := s.m.pg.ListKnowledgeDocs(scope, taskID)
	if err != nil {
		writeErr(w, 500, "读取失败: "+err.Error())
		return
	}
	writeJSON(w, 200, docs)
}

// GET /api/knowledge/{id}
func (s *Server) getKnowledge(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	doc, err := s.m.pg.GetKnowledgeDoc(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if doc == nil {
		writeErr(w, 404, "文档不存在")
		return
	}
	writeJSON(w, 200, doc)
}

type knowledgeDocBody struct {
	Scope     string `json:"scope"`
	TaskID    int64  `json:"task_id"`
	Category  string `json:"category"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Polarity  string `json:"polarity"`
	Verified  bool   `json:"verified"`
	CVE       string `json:"cve"`
	SourceURL string `json:"source_url"`
	Component string `json:"component"`
	Language  string `json:"language"`
	Tags      string `json:"tags"`
	Action    string `json:"action"`
	Asset     string `json:"asset"`
}

// POST /api/knowledge
func (s *Server) createKnowledge(w http.ResponseWriter, r *http.Request) {
	var b knowledgeDocBody
	if err := decode(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if strings.TrimSpace(b.Title) == "" {
		writeErr(w, 400, "标题不能为空")
		return
	}
	doc := &db.KnowledgeDoc{
		Scope: b.Scope, Category: b.Category, Title: b.Title, Content: b.Content, Source: "manual",
		Polarity: b.Polarity, Verified: b.Verified, CVE: b.CVE, SourceURL: b.SourceURL,
		Component: b.Component, Language: b.Language, Tags: b.Tags, Action: b.Action, Asset: b.Asset,
	}
	if b.Scope == "task" && b.TaskID > 0 {
		doc.TaskID = &b.TaskID
	}
	id, err := s.m.pg.AddKnowledgeDoc(doc)
	if err != nil {
		writeErr(w, 500, "保存失败: "+err.Error())
		return
	}
	go s.indexKnowledgeAsync(id)
	out, _ := s.m.pg.GetKnowledgeDoc(id)
	writeJSON(w, 200, out)
}

// PUT /api/knowledge/{id}
func (s *Server) updateKnowledge(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var b knowledgeDocBody
	if err := decode(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if err := s.m.pg.UpdateKnowledgeDocMeta(id, &db.KnowledgeDoc{
		Category: b.Category, Title: b.Title, Content: b.Content,
		Component: b.Component, Language: b.Language, Tags: b.Tags, Action: b.Action, Asset: b.Asset,
	}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	go s.indexKnowledgeAsync(id)
	out, _ := s.m.pg.GetKnowledgeDoc(id)
	writeJSON(w, 200, out)
}

// DELETE /api/knowledge/{id}
func (s *Server) deleteKnowledge(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.m.pg.DeleteKnowledgeDoc(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// POST /api/knowledge/upload — multipart: file + scope + task_id + category.
func (s *Server) uploadKnowledge(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "上传解析失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "缺少文件")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (32<<20)+1))
	if err != nil {
		writeErr(w, 400, "读取失败")
		return
	}
	if len(raw) > 32<<20 {
		writeErr(w, 400, "上传文件超过 32 MB 限制")
		return
	}
	text, err := knowledge.ExtractText(hdr.Filename, raw)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(text) == "" {
		writeErr(w, 400, "文档内容为空或无法抽取文本")
		return
	}
	scope := r.FormValue("scope")
	taskID, _ := strconv.ParseInt(r.FormValue("task_id"), 10, 64)
	// A task-scoped upload MUST name a task — otherwise it silently lands as an
	// orphan (scope=task, task_id=NULL) that reads back as global. Reject instead.
	if scope == "task" && taskID <= 0 {
		writeErr(w, 400, "任务知识需指定所属任务：请选择要归属的运行任务，或到该任务详情页的「知识」标签页上传")
		return
	}
	doc := &db.KnowledgeDoc{
		Scope:    scope,
		Category: r.FormValue("category"),
		Title:    strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename)),
		Content:  text,
		Source:   "upload",
		FileName: hdr.Filename,
		Bytes:    int64(len(raw)),
	}
	if scope == "task" && taskID > 0 {
		doc.TaskID = &taskID
	}
	id, err := s.m.pg.AddKnowledgeDoc(doc)
	if err != nil {
		writeErr(w, 500, "保存失败: "+err.Error())
		return
	}
	go s.indexKnowledgeAsync(id)
	out, _ := s.m.pg.GetKnowledgeDoc(id)
	writeJSON(w, 200, out)
}

// GET /api/knowledge/categories?task=
func (s *Server) knowledgeCategories(w http.ResponseWriter, r *http.Request) {
	taskID, _ := strconv.ParseInt(r.URL.Query().Get("task"), 10, 64)
	cats, err := s.m.pg.ListKnowledgeCategories(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, cats)
}

// POST /api/knowledge/search {query, task_id, top_k, ...filters} — preview retrieval
// from the UI. The filter fields mirror db.KnowledgeFilter (categories/polarity/
// verified/source/tags/component/cve/language/action/asset).
func (s *Server) searchKnowledge(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Query      string   `json:"query"`
		TaskID     int64    `json:"task_id"`
		TopK       int      `json:"top_k"`
		Categories []string `json:"categories"`
		Polarity   []string `json:"polarity"`
		Verified   *bool    `json:"verified"`
		Source     []string `json:"source"`
		Tags       []string `json:"tags"`
		Component  string   `json:"component"`
		CVE        string   `json:"cve"`
		Language   string   `json:"language"`
		Action     string   `json:"action"`
		Asset      string   `json:"asset"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	f := db.KnowledgeFilter{
		Query: b.Query, TopK: b.TopK,
		Categories: b.Categories, Polarity: b.Polarity, Verified: b.Verified,
		Source: b.Source, Tags: b.Tags,
		Component: b.Component, CVE: b.CVE, Language: b.Language,
		Action: b.Action, Asset: b.Asset,
	}
	hits, mode, err := s.kb().SearchAndLogFiltered(s.ctx, b.Query, b.TaskID, f, "手动检索")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"mode": mode, "hits": hits})
}

// GET /api/knowledge/logs
func (s *Server) knowledgeLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.m.pg.ListKnowledgeRetrievalLogs(200)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, logs)
}

// GET /api/knowledge/config
func (s *Server) getKnowledgeConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.m.pg.GetKnowledgeConfig()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	global, task, _ := s.m.pg.KnowledgeDocCount()
	writeJSON(w, 200, map[string]any{
		"enabled":          cfg.Enabled,
		"base_url":         cfg.BaseURL,
		"model":            cfg.Model,
		"dim":              cfg.Dim,
		"has_key":          cfg.HasKey,
		"vector_available": s.m.pg.KnowledgeVectorAvailable(),
		"semantic_ready":   s.kb().SemanticReady(),
		"docs_global":      global,
		"docs_task":        task,
	})
}

// PUT /api/knowledge/config {enabled, base_url, model, api_key, dim}
func (s *Server) saveKnowledgeConfig(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Enabled bool   `json:"enabled"`
		BaseURL string `json:"base_url"`
		Model   string `json:"model"`
		APIKey  string `json:"api_key"`
		Dim     int    `json:"dim"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	if err := s.m.pg.SaveKnowledgeConfig(b.Enabled, b.BaseURL, b.Model, b.APIKey, b.Dim); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// POST /api/knowledge/config/test — probe the configured embedder.
func (s *Server) testKnowledgeEmbedder(w http.ResponseWriter, r *http.Request) {
	dim, err := s.kb().TestEmbedder(s.ctx)
	if err != nil {
		writeErr(w, 400, "连通失败: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "dim": dim})
}

// POST /api/knowledge/reindex — re-embed every doc (after an embedder/model change).
func (s *Server) reindexKnowledge(w http.ResponseWriter, r *http.Request) {
	n, err := s.kb().Reindex(s.ctx)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "indexed": n})
}

// GET /api/exploration/findings/{id}/advice?top_k=
//
// RAG 联动：拿一条漏洞自动去知识库检索最相关的方法论/修复 playbook，返回命中片段
// 作为"修复建议 / 知识参考"。查询由漏洞标题 + 漏洞类别 + 摘要拼成，走与手动检索同一
// 条语义/关键词通路（kb.SearchAndLog），语义不可用时自动降级为关键词兜底。
func (s *Server) findingAdvice(w http.ResponseWriter, r *http.Request) {
	id := int64(atoiDefault(r.PathValue("id"), 0))
	if id <= 0 {
		writeErr(w, 400, "bad finding id")
		return
	}
	f, err := s.m.pg.GetFinding(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if f == nil {
		writeErr(w, 404, "finding not found")
		return
	}
	topK := atoiDefault(r.URL.Query().Get("top_k"), 4)
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	// 组查询：标题/类别权重最高，摘要截断避免稀释语义向量。
	parts := make([]string, 0, 3)
	for _, v := range []string{strings.TrimSpace(f.Name), strings.TrimSpace(f.VulnClass)} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	if sum := strings.TrimSpace(f.Summary); sum != "" {
		if len(sum) > 400 {
			sum = sum[:400]
		}
		parts = append(parts, sum)
	}
	query := strings.TrimSpace(strings.Join(parts, " "))
	if query == "" {
		writeJSON(w, 200, map[string]any{"mode": "empty", "query": "", "hits": []any{}})
		return
	}
	var taskID int64
	if f.TaskID != nil {
		taskID = *f.TaskID
	}
	hits, mode, err := s.kb().SearchAndLog(s.ctx, query, taskID, topK, "漏洞修复建议")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"mode": mode, "query": query, "hits": hits})
}
