package db

// Knowledge base (two-layer RAG): global library + per-task library.
// Docs live in knowledge_docs (scope=global|task). Semantic search adds
// knowledge_chunks (pgvector, created best-effort by ensureKnowledgeVectorSchema);
// when pgvector is absent everything degrades to keyword (ILIKE) search over docs.

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type KnowledgeDoc struct {
	ID        int64      `json:"id"`
	Scope     string     `json:"scope"` // global | task
	TaskID    *int64     `json:"task_id,omitempty"`
	Category  string     `json:"category"`
	Title     string     `json:"title"`
	Content   string     `json:"content,omitempty"` // omitted in list views
	Source    string     `json:"source"`            // manual | upload | migrated | agent | finding
	Polarity  string     `json:"polarity"`          // positive(弹药) | negative(踩坑)
	Verified  bool       `json:"verified"`          // 是否经人工/实打核验
	HitCount  int64      `json:"hit_count"`         // 被检索命中次数(复用热度)
	LastUsed  *time.Time `json:"last_used_at,omitempty"`
	CVE       string     `json:"cve,omitempty"`
	SourceURL string     `json:"source_url,omitempty"`
	Component string     `json:"component,omitempty"` // 组件/产品名（nginx/log4j…）
	Language  string     `json:"language,omitempty"`  // 目标语言/技术栈
	Tags      string     `json:"tags,omitempty"`      // 逗号分隔标签
	Action    string     `json:"action,omitempty"`    // 关联行动/项目名
	Asset     string     `json:"asset,omitempty"`     // 关联资产目标
	FileName  string     `json:"file_name,omitempty"`
	Bytes     int64      `json:"bytes"`
	Indexed   bool       `json:"indexed"`
	Chunks    int        `json:"chunks"` // vector chunk count (computed, 0 if keyword-only)
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// KnowledgeConfig is the singleton OpenAI-compatible embedder config.
type KnowledgeConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"-"` // never serialized to the UI
	HasKey  bool   `json:"has_key"`
	Dim     int    `json:"dim"`
}

// KnowledgeHit is one retrieved chunk (or doc, in keyword mode).
type KnowledgeHit struct {
	DocID     int64   `json:"doc_id"`
	Title     string  `json:"title"`
	Category  string  `json:"category"`
	Scope     string  `json:"scope"`
	Polarity  string  `json:"polarity"` // positive(弹药) | negative(踩坑)
	Verified  bool    `json:"verified"`
	Component string  `json:"component,omitempty"`
	Language  string  `json:"language,omitempty"`
	CVE       string  `json:"cve,omitempty"`
	Tags      string  `json:"tags,omitempty"`
	Action    string  `json:"action,omitempty"`
	Asset     string  `json:"asset,omitempty"`
	Content   string  `json:"content"` // the matching chunk (or doc excerpt)
	Score     float64 `json:"score"`   // cosine similarity (semantic) or lexical rank
}

// KnowledgeFilter narrows a knowledge search along the dimensions the corpus
// actually carries. Every field is optional: the zero value means "no filter
// on this dimension", so callers can build one incrementally.
//
// It mirrors the option set of the reference corpus (Laowei's SearchOptions):
// categories/type/verified/tags/component/CVE/action/asset/language/source/
// polarity plus the result cap. Dimensions the local corpus does not carry
// (language, action, asset) are stored as empty strings and simply match
// nothing when a caller filters on them — that is why a filtered search may
// legitimately return nothing rather than silently ignoring the filter.
type KnowledgeFilter struct {
	// Query is the free-text term. Empty means "match all documents" (a
	// pure browse over the filter dimensions).
	Query string
	// Categories restricts to these categories (OR within the list).
	Categories []string
	// Polarity restricts to "positive" (弹药) and/or "negative" (踩坑).
	// Empty means both.
	Polarity []string
	// Verified: nil = don't care; true = only verified; false = only unverified.
	Verified *bool
	// Source restricts to a source kind (manual/upload/migrated/agent/finding).
	Source []string
	// Tags matches documents carrying ANY of these tags.
	Tags []string
	// Component matches the component/product name (exact, case-insensitive).
	Component string
	// CVE matches the CVE id (exact, case-insensitive).
	CVE string
	// Language matches the target language/stack (exact, case-insensitive).
	Language string
	// Action matches the related action/project name (exact, case-insensitive).
	Action string
	// Asset matches the related asset target (exact, case-insensitive).
	Asset string
	// TopK caps the number of hits. <=0 means the caller's default.
	TopK int
}

// Normalized returns a copy with trimmed, de-duplicated list fields so the SQL
// builder sees stable input (and so "a", "a" doesn't produce two placeholders).
func (f KnowledgeFilter) Normalized() KnowledgeFilter {
	out := f
	out.Query = strings.TrimSpace(f.Query)
	out.Component = strings.TrimSpace(f.Component)
	out.CVE = strings.TrimSpace(f.CVE)
	out.Language = strings.TrimSpace(f.Language)
	out.Action = strings.TrimSpace(f.Action)
	out.Asset = strings.TrimSpace(f.Asset)
	out.Categories = dedupNonEmpty(f.Categories)
	out.Polarity = dedupNonEmpty(f.Polarity)
	out.Source = dedupNonEmpty(f.Source)
	out.Tags = dedupNonEmpty(f.Tags)
	return out
}

func dedupNonEmpty(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// HasDimension reports whether the filter carries any narrowing dimension
// besides the free-text query — i.e. whether a browse with an empty query
// could return anything meaningful.
func (f KnowledgeFilter) HasDimension() bool {
	n := f.Normalized()
	return len(n.Categories) > 0 || len(n.Polarity) > 0 || n.Verified != nil ||
		len(n.Source) > 0 || len(n.Tags) > 0 || n.Component != "" || n.CVE != "" ||
		n.Language != "" || n.Action != "" || n.Asset != ""
}

// KnowledgeChunkInsert is one chunk + its embedding to persist.
type KnowledgeChunkInsert struct {
	Index     int
	Content   string
	Embedding []float32
}

type KnowledgeRetrievalLog struct {
	ID        int64     `json:"id"`
	TaskID    *int64    `json:"task_id,omitempty"`
	AgentKey  string    `json:"agent_key"`
	Query     string    `json:"query"`
	Scope     string    `json:"scope"`
	Mode      string    `json:"mode"`
	TopK      int       `json:"top_k"`
	Hits      int       `json:"hits"`
	CreatedAt time.Time `json:"created_at"`
}

// KnowledgeVectorAvailable reports whether the pgvector semantic layer exists.
func (d *DB) KnowledgeVectorAvailable() bool { return d.GetBool("knowledge.vector_available", false) }

// ---------- embedder config ----------

func (d *DB) GetKnowledgeConfig() (*KnowledgeConfig, error) {
	var c KnowledgeConfig
	err := d.QueryRow(`SELECT enabled, base_url, model, COALESCE(api_key,''), dim FROM knowledge_config WHERE id=1`).
		Scan(&c.Enabled, &c.BaseURL, &c.Model, &c.APIKey, &c.Dim)
	if err == sql.ErrNoRows {
		return &KnowledgeConfig{BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "embedding-3", Dim: 1024}, nil
	}
	if err != nil {
		return nil, err
	}
	c.HasKey = strings.TrimSpace(c.APIKey) != ""
	return &c, nil
}

// SaveKnowledgeConfig upserts the embedder config. Empty apiKey keeps the existing key.
func (d *DB) SaveKnowledgeConfig(enabled bool, baseURL, model, apiKey string, dim int) error {
	if dim <= 0 {
		dim = 1024
	}
	if strings.TrimSpace(apiKey) == "" {
		_, err := d.Exec(`UPDATE knowledge_config SET enabled=$1, base_url=$2, model=$3, dim=$4, updated_at=now() WHERE id=1`,
			enabled, baseURL, model, dim)
		return err
	}
	_, err := d.Exec(`UPDATE knowledge_config SET enabled=$1, base_url=$2, model=$3, api_key=$4, dim=$5, updated_at=now() WHERE id=1`,
		enabled, baseURL, model, apiKey, dim)
	return err
}

// AdoptKnowledgeKeyFromProfile copies an LLM profile's api_key into knowledge_config
// when the embedder has no key yet — convenience for reusing a configured provider
// (e.g. a 智谱 profile) as the embedder. No-op if a key is already set or the
// profile has none. Returns whether a key was adopted.
func (d *DB) AdoptKnowledgeKeyFromProfile(profileID int64) (bool, error) {
	var res sql.Result
	res, err := d.Exec(`UPDATE knowledge_config
		SET api_key = p.api_key, updated_at = now()
		FROM llm_profiles p
		WHERE knowledge_config.id = 1
		  AND COALESCE(knowledge_config.api_key,'') = ''
		  AND p.id = $1 AND COALESCE(p.api_key,'') <> ''`, profileID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ---------- documents ----------

func (d *DB) AddKnowledgeDoc(doc *KnowledgeDoc) (int64, error) {
	scope := "global"
	var tid *int64
	if doc.Scope == "task" && doc.TaskID != nil && *doc.TaskID > 0 {
		scope, tid = "task", doc.TaskID
	}
	source := doc.Source
	if source == "" {
		source = "manual"
	}
	bytes := doc.Bytes
	if bytes == 0 {
		bytes = int64(len(doc.Content))
	}
	polarity := strings.TrimSpace(doc.Polarity)
	if polarity != "negative" {
		polarity = "positive"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO knowledge_docs (scope, task_id, category, title, content, source, file_name, bytes, polarity, verified, cve, source_url, component, language, tags, action, asset)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		scope, tid, strings.TrimSpace(doc.Category), strings.TrimSpace(doc.Title), doc.Content, source, doc.FileName, bytes,
		polarity, doc.Verified, strings.TrimSpace(doc.CVE), strings.TrimSpace(doc.SourceURL),
		strings.TrimSpace(doc.Component), strings.TrimSpace(doc.Language), normalizeTags(doc.Tags),
		strings.TrimSpace(doc.Action), strings.TrimSpace(doc.Asset)).Scan(&id)
	return id, err
}

// normalizeTags trims a comma-separated tag list, drops empties and duplicates
// while preserving the original order. The stored form is what the tag filter
// anchors on ("...,"||tag||",..."), so it must stay comma-separated.
func normalizeTags(in string) string {
	if strings.TrimSpace(in) == "" {
		return ""
	}
	parts := strings.Split(in, ",")
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return strings.Join(out, ",")
}

// BumpKnowledgeHits increments hit_count and stamps last_used_at for the docs that
// a retrieval returned (reuse heat). Best-effort: a failure never blocks search.
func (d *DB) BumpKnowledgeHits(docIDs []int64) {
	if len(docIDs) == 0 {
		return
	}
	ids := make([]string, 0, len(docIDs))
	for _, id := range docIDs {
		if id > 0 {
			ids = append(ids, strconv.FormatInt(id, 10))
		}
	}
	if len(ids) == 0 {
		return
	}
	arrLit := "{" + strings.Join(ids, ",") + "}" // ints only — safe to inline
	_, _ = d.Exec(`UPDATE knowledge_docs SET hit_count = hit_count + 1, last_used_at = now() WHERE id = ANY($1::bigint[])`, arrLit)
}

func (d *DB) UpdateKnowledgeDoc(id int64, category, title, content string) error {
	_, err := d.Exec(`UPDATE knowledge_docs SET category=$2, title=$3, content=$4, bytes=$5, indexed=false, updated_at=now() WHERE id=$1`,
		id, strings.TrimSpace(category), strings.TrimSpace(title), content, int64(len(content)))
	return err
}

// UpdateKnowledgeDocMeta updates a doc's searchable dimensions (category /
// title / content plus the component/language/tags/action/asset axes). The
// content change invalidates the vector index, so indexed is reset — the same
// contract as UpdateKnowledgeDoc.
func (d *DB) UpdateKnowledgeDocMeta(id int64, doc *KnowledgeDoc) error {
	if doc == nil {
		return fmt.Errorf("nil knowledge doc")
	}
	_, err := d.Exec(`UPDATE knowledge_docs SET
		category=$2, title=$3, content=$4, bytes=$5,
		component=$6, language=$7, tags=$8, action=$9, asset=$10,
		indexed=false, updated_at=now() WHERE id=$1`,
		id, strings.TrimSpace(doc.Category), strings.TrimSpace(doc.Title), doc.Content, int64(len(doc.Content)),
		strings.TrimSpace(doc.Component), strings.TrimSpace(doc.Language), normalizeTags(doc.Tags),
		strings.TrimSpace(doc.Action), strings.TrimSpace(doc.Asset))
	return err
}

// UpdateKnowledgeDocCurator applies a full curator edit: content + the
// classification axes (category / polarity / verified / cve / component /
// language / tags / action / asset). Polarity is normalised to
// positive|negative; the content change invalidates the vector index, so
// indexed is reset (same contract as the other update paths).
func (d *DB) UpdateKnowledgeDocCurator(id int64, doc *KnowledgeDoc) error {
	if doc == nil {
		return fmt.Errorf("nil knowledge doc")
	}
	polarity := strings.TrimSpace(doc.Polarity)
	if polarity != "negative" {
		polarity = "positive"
	}
	_, err := d.Exec(`UPDATE knowledge_docs SET
		category=$2, title=$3, content=$4, bytes=$5,
		polarity=$6, verified=$7, cve=$8, source_url=$9,
		component=$10, language=$11, tags=$12, action=$13, asset=$14,
		indexed=false, updated_at=now() WHERE id=$1`,
		id, strings.TrimSpace(doc.Category), strings.TrimSpace(doc.Title), doc.Content, int64(len(doc.Content)),
		polarity, doc.Verified, strings.TrimSpace(doc.CVE), strings.TrimSpace(doc.SourceURL),
		strings.TrimSpace(doc.Component), strings.TrimSpace(doc.Language), normalizeTags(doc.Tags),
		strings.TrimSpace(doc.Action), strings.TrimSpace(doc.Asset))
	return err
}

func (d *DB) GetKnowledgeDoc(id int64) (*KnowledgeDoc, error) {
	var doc KnowledgeDoc
	var tid sql.NullInt64
	var lastUsed sql.NullTime
	err := d.QueryRow(`SELECT id, scope, task_id, category, title, content, source, polarity, verified, hit_count, last_used_at, cve, source_url, component, language, tags, action, asset, file_name, bytes, indexed, created_at, updated_at
		FROM knowledge_docs WHERE id=$1`, id).
		Scan(&doc.ID, &doc.Scope, &tid, &doc.Category, &doc.Title, &doc.Content, &doc.Source, &doc.Polarity, &doc.Verified, &doc.HitCount, &lastUsed, &doc.CVE, &doc.SourceURL, &doc.Component, &doc.Language, &doc.Tags, &doc.Action, &doc.Asset, &doc.FileName, &doc.Bytes, &doc.Indexed, &doc.CreatedAt, &doc.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if tid.Valid {
		v := tid.Int64
		doc.TaskID = &v
	}
	if lastUsed.Valid {
		t := lastUsed.Time
		doc.LastUsed = &t
	}
	return &doc, nil
}

// ListKnowledgeDocs returns docs for a scope. scope="global" → global only;
// scope="task"+taskID → that task only; taskID>0 with empty scope → global + that
// task (what an agent sees); otherwise all. Content is omitted (use GetKnowledgeDoc).
func (d *DB) ListKnowledgeDocs(scope string, taskID int64) ([]*KnowledgeDoc, error) {
	return d.listKnowledgeDocs(scope, taskID, "", 0)
}

// ListKnowledgeDocsFiltered returns docs matching the filter dimensions
// (categories / polarity / verified / source / tags / component / CVE /
// language / action / asset), scoped like ListKnowledgeDocs. limit<=0 means
// no limit. Content is omitted (use GetKnowledgeDoc).
func (d *DB) ListKnowledgeDocsFiltered(taskID int64, f KnowledgeFilter) ([]*KnowledgeDoc, error) {
	return d.listKnowledgeDocs("", taskID, f.Normalized().Query, f.TopK)
}

// listKnowledgeDocs is the shared body of the two list entry points.
func (d *DB) listKnowledgeDocs(scope string, taskID int64, q string, limit int) ([]*KnowledgeDoc, error) {
	var where string
	var args []any
	switch {
	case scope == "global":
		where = "WHERE scope='global'"
	case scope == "task" && taskID > 0:
		where = "WHERE scope='task' AND task_id=$1"
		args = append(args, taskID)
	case taskID > 0:
		where = "WHERE scope='global' OR (scope='task' AND task_id=$1)"
		args = append(args, taskID)
	}
	if f := (KnowledgeFilter{Query: q}); f.HasDimension() {
		f = f.Normalized()
		conds := knowledgeDimensionConds(f, "", func(v any) string {
			args = append(args, v)
			ph := "$" + strconv.Itoa(len(args))
			return ph
		})
		if len(conds) > 0 {
			clause := strings.Join(conds, " AND ")
			if where == "" {
				where = "WHERE " + clause
			} else {
				where += " AND " + clause
			}
		}
	}
	sqlQ := `SELECT id, scope, task_id, category, title, source, polarity, verified, hit_count, last_used_at, cve, source_url, component, language, tags, action, asset, file_name, bytes, indexed, created_at, updated_at
		FROM knowledge_docs ` + where + ` ORDER BY scope, category, created_at DESC`
	if limit > 0 {
		sqlQ += ` LIMIT ` + strconv.Itoa(limit)
	}
	rows, err := d.Query(sqlQ, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*KnowledgeDoc{}
	for rows.Next() {
		var doc KnowledgeDoc
		var tid sql.NullInt64
		var lastUsed sql.NullTime
		if err := rows.Scan(&doc.ID, &doc.Scope, &tid, &doc.Category, &doc.Title, &doc.Source, &doc.Polarity, &doc.Verified, &doc.HitCount, &lastUsed, &doc.CVE, &doc.SourceURL, &doc.Component, &doc.Language, &doc.Tags, &doc.Action, &doc.Asset, &doc.FileName, &doc.Bytes, &doc.Indexed, &doc.CreatedAt, &doc.UpdatedAt); err != nil {
			return nil, err
		}
		if tid.Valid {
			v := tid.Int64
			doc.TaskID = &v
		}
		if lastUsed.Valid {
			tm := lastUsed.Time
			doc.LastUsed = &tm
		}
		out = append(out, &doc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Attach vector-chunk counts (best-effort; only when the semantic layer exists).
	if d.KnowledgeVectorAvailable() && len(out) > 0 {
		if cr, e := d.Query(`SELECT doc_id, count(*) FROM knowledge_chunks GROUP BY doc_id`); e == nil {
			counts := map[int64]int{}
			for cr.Next() {
				var id int64
				var n int
				if cr.Scan(&id, &n) == nil {
					counts[id] = n
				}
			}
			cr.Close()
			for _, doc := range out {
				doc.Chunks = counts[doc.ID]
			}
		}
	}
	return out, nil
}

func (d *DB) DeleteKnowledgeDoc(id int64) error {
	_, err := d.Exec(`DELETE FROM knowledge_docs WHERE id=$1`, id) // chunks cascade
	return err
}

// ListKnowledgeCategories returns distinct non-empty categories for the scope an
// agent/user can see (global always; + the given task when taskID>0).
func (d *DB) ListKnowledgeCategories(taskID int64) ([]string, error) {
	q := `SELECT DISTINCT category FROM knowledge_docs WHERE category<>'' AND (scope='global'`
	var args []any
	if taskID > 0 {
		q += ` OR (scope='task' AND task_id=$1)`
		args = append(args, taskID)
	}
	q += `) ORDER BY category`
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// KnowledgeDocCount returns total docs (for the stats/empty-state UI).
func (d *DB) KnowledgeDocCount() (global int, task int, err error) {
	err = d.QueryRow(`SELECT
		count(*) FILTER (WHERE scope='global'),
		count(*) FILTER (WHERE scope='task') FROM knowledge_docs`).Scan(&global, &task)
	return
}

// ---------- chunks (semantic layer) ----------

// ReplaceKnowledgeChunks re-indexes a doc: deletes its old chunks and inserts the
// new ones with embeddings, marking the doc indexed. Requires the vector layer.
func (d *DB) ReplaceKnowledgeChunks(docID int64, model string, dim int, chunks []KnowledgeChunkInsert) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM knowledge_chunks WHERE doc_id=$1`, docID); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := tx.Exec(`INSERT INTO knowledge_chunks (doc_id, chunk_index, content, embedding, embed_model, embed_dim)
			VALUES ($1,$2,$3,$4::vector,$5,$6)`,
			docID, c.Index, c.Content, vecLiteral(c.Embedding), model, dim); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE knowledge_docs SET indexed=true, updated_at=now() WHERE id=$1`, docID); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearKnowledgeChunks removes all chunks + marks all docs unindexed (reindex reset).
func (d *DB) ClearKnowledgeChunks() error {
	if !d.KnowledgeVectorAvailable() {
		return nil
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`TRUNCATE knowledge_chunks`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE knowledge_docs SET indexed=false`); err != nil {
		return err
	}
	return tx.Commit()
}

// SearchKnowledgeVector runs cosine similarity over chunks embedded with the given
// model (rows from other models/dims are skipped — the model-swap safety valve),
// scoped to global + the given task and narrowed by the filter dimensions.
// Returns hits sorted by similarity desc.
func (d *DB) SearchKnowledgeVector(queryVec []float32, model string, taskID int64, f KnowledgeFilter) ([]KnowledgeHit, error) {
	f = f.Normalized()
	topK := f.TopK
	if topK <= 0 {
		topK = 5
	}
	where, args := knowledgeWhere(f, taskID, "dc")
	args = append([]any{vecLiteral(queryVec), model}, args...)
	q := `SELECT dc.id, dc.title, dc.category, dc.scope, dc.polarity, dc.verified, dc.component, dc.language, dc.cve, dc.tags, dc.action, dc.asset, kc.content,
		1 - (kc.embedding <=> $1::vector) AS score
		FROM knowledge_chunks kc JOIN knowledge_docs dc ON dc.id = kc.doc_id
		WHERE kc.embed_model = $2 AND ` + where + `
		ORDER BY kc.embedding <=> $1::vector
		LIMIT ` + strconv.Itoa(topK)
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanKnowledgeHits(rows)
}

// SearchKnowledgeKeyword is the no-embedder fallback: ILIKE over title/content/
// category, scoped to global + the given task and narrowed by the filter
// dimensions. Returns doc excerpts.
func (d *DB) SearchKnowledgeKeyword(query string, taskID int64, f KnowledgeFilter) ([]KnowledgeHit, error) {
	f = f.Normalized()
	if f.Query == "" {
		f.Query = query
		f = f.Normalized()
	}
	topK := f.TopK
	if topK <= 0 {
		topK = 5
	}
	where, args := knowledgeWhere(f, taskID, "")
	// The lexical scorer needs the search term; when browsing by filter only
	// (empty query) every row scores the same, so fall back to recency.
	scoreExpr := "0.5"
	if f.Query != "" {
		scoreExpr = `(CASE WHEN title ILIKE $1 THEN 1.0 WHEN category ILIKE $1 THEN 0.8 ELSE 0.5 END)`
	}
	q := `SELECT id, title, category, scope, polarity, verified, component, language, cve, tags, action, asset, LEFT(content, 1200) AS content,
		` + scoreExpr + ` AS score
		FROM knowledge_docs
		WHERE ` + where + `
		ORDER BY score DESC, updated_at DESC
		LIMIT ` + strconv.Itoa(topK)
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanKnowledgeHits(rows)
}

// knowledgeWhere builds the shared WHERE clause for both search paths.
// prefix is the table alias to qualify column names ("dc." for the vector
// path, "" for the flat keyword path).
//
// Placeholder numbering is positional and must line up with the caller's
// argument slice:
//   - vector path: the caller has already bound $1 (vector) and $2 (model),
//     so this builder starts at $3. It does NOT add a free-text condition —
//     the vector similarity already is the text match, and an extra ILIKE
//     would only throw away semantically-close rows.
//   - keyword path: the caller has already bound $1 (the LIKE term), so this
//     builder starts at $2.
func knowledgeWhere(f KnowledgeFilter, taskID int64, prefix string) (string, []any) {
	col := func(name string) string { return prefix + name }
	var conds []string
	var args []any
	// Placeholder numbering must line up with the caller's argument slice:
	//   - vector path ("dc"): the caller bound $1 (vector) + $2 (model) → start at $3.
	//   - keyword path (""): $1 is the LIKE term, but only when a query exists.
	//     With an empty query (filter-only browse) there is no $1 → start at $1.
	next := 1
	switch {
	case prefix == "dc":
		next = 3
	case f.Query != "":
		next = 2
	}
	bind := func(v any) string {
		args = append(args, v)
		ph := "$" + strconv.Itoa(next)
		next++
		return ph
	}

	// free text — keyword path only (the vector path matched on the embedding)
	if prefix == "" && f.Query != "" {
		conds = append(conds, "(title ILIKE $1 OR content ILIKE $1 OR category ILIKE $1)")
	}
	// scope: global + this task
	scopeClause := "(" + col("scope") + "='global'"
	if taskID > 0 {
		scopeClause += " OR (" + col("scope") + "='task' AND " + col("task_id") + "=" + bind(taskID) + ")"
	}
	scopeClause += ")"
	conds = append(conds, scopeClause)
	conds = append(conds, knowledgeDimensionConds(f, prefix, bind)...)
	return strings.Join(conds, " AND "), args
}

// knowledgeDimensionConds builds the filter-dimension conditions (categories /
// polarity / verified / source / tags / component / CVE / language / action /
// asset) and the scope condition, using the caller's placeholder binder.
//
// It is split out of knowledgeWhere so the list/browse path can reuse the
// same dimension semantics with its own placeholder numbering.
func knowledgeDimensionConds(f KnowledgeFilter, prefix string, bind func(any) string) []string {
	col := func(name string) string { return prefix + name }
	var conds []string
	// categories (OR within the list)
	if len(f.Categories) > 0 {
		phs := make([]string, 0, len(f.Categories))
		for _, c := range f.Categories {
			phs = append(phs, col("category")+"="+bind(c))
		}
		conds = append(conds, "("+strings.Join(phs, " OR ")+")")
	}
	// polarity (OR within the list)
	if len(f.Polarity) > 0 {
		phs := make([]string, 0, len(f.Polarity))
		for _, p := range f.Polarity {
			phs = append(phs, col("polarity")+"="+bind(p))
		}
		conds = append(conds, "("+strings.Join(phs, " OR ")+")")
	}
	// verified
	if f.Verified != nil {
		conds = append(conds, col("verified")+"="+bind(*f.Verified))
	}
	// source (OR within the list)
	if len(f.Source) > 0 {
		phs := make([]string, 0, len(f.Source))
		for _, s := range f.Source {
			phs = append(phs, col("source")+"="+bind(s))
		}
		conds = append(conds, "("+strings.Join(phs, " OR ")+")")
	}
	// tags: match ANY of the listed tags. Tags are stored comma-separated, so
	// the check is a substring match against the whole list, anchored on the
	// separators so "sql" does not match "mysql".
	if len(f.Tags) > 0 {
		phs := make([]string, 0, len(f.Tags))
		for _, t := range f.Tags {
			t = strings.ReplaceAll(strings.TrimSpace(t), ",", " ")
			phs = append(phs, "POSITION(','||"+bind(t)+"||',' IN ','||"+col("tags")+"||',') > 0")
		}
		conds = append(conds, "("+strings.Join(phs, " OR ")+")")
	}
	// exact-ish text dimensions (case-insensitive)
	if f.Component != "" {
		conds = append(conds, col("component")+" ILIKE "+bind(f.Component))
	}
	if f.CVE != "" {
		conds = append(conds, col("cve")+" ILIKE "+bind(f.CVE))
	}
	if f.Language != "" {
		conds = append(conds, col("language")+" ILIKE "+bind(f.Language))
	}
	if f.Action != "" {
		conds = append(conds, col("action")+" ILIKE "+bind(f.Action))
	}
	if f.Asset != "" {
		conds = append(conds, col("asset")+" ILIKE "+bind(f.Asset))
	}
	return conds
}

func scanKnowledgeHits(rows *sql.Rows) ([]KnowledgeHit, error) {
	out := []KnowledgeHit{}
	for rows.Next() {
		var h KnowledgeHit
		if err := rows.Scan(&h.DocID, &h.Title, &h.Category, &h.Scope, &h.Polarity, &h.Verified,
			&h.Component, &h.Language, &h.CVE, &h.Tags, &h.Action, &h.Asset, &h.Content, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ---------- retrieval logs ----------

func (d *DB) AddKnowledgeRetrievalLog(taskID int64, agentKey, query, scope, mode string, topK, hits int, docIDs []int64) {
	var tid *int64
	if taskID > 0 {
		tid = &taskID
	}
	ids := make([]string, 0, len(docIDs))
	for _, id := range docIDs {
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	arrLit := "{" + strings.Join(ids, ",") + "}" // ints only — safe to inline
	_, _ = d.Exec(`INSERT INTO knowledge_retrieval_logs (task_id, agent_key, query, scope, mode, top_k, hits, doc_ids)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::bigint[])`, tid, agentKey, query, scope, mode, topK, hits, arrLit)
}

func (d *DB) ListKnowledgeRetrievalLogs(limit int) ([]*KnowledgeRetrievalLog, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := d.Query(`SELECT id, task_id, agent_key, query, scope, mode, top_k, hits, created_at
		FROM knowledge_retrieval_logs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*KnowledgeRetrievalLog{}
	for rows.Next() {
		var l KnowledgeRetrievalLog
		var tid sql.NullInt64
		if err := rows.Scan(&l.ID, &tid, &l.AgentKey, &l.Query, &l.Scope, &l.Mode, &l.TopK, &l.Hits, &l.CreatedAt); err != nil {
			return nil, err
		}
		if tid.Valid {
			v := tid.Int64
			l.TaskID = &v
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}

// vecLiteral renders a float32 slice as a pgvector text literal "[1,2,3]".
func vecLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

var _ = fmt.Sprintf
