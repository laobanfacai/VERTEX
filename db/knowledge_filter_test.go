package db

import (
	"fmt"
	"testing"
	"time"
)

// openTestDB opens the dev/test PostgreSQL and applies the schema.
func openTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	return d
}

// TestKnowledgeFilterDimensions checks that the new retrieval dimensions
// (component / language / tags / action / asset) actually filter rows, and
// that the tag match is anchored on separators ("sql" must not match "mysql").
func TestKnowledgeFilterDimensions(t *testing.T) {
	pg := openTestDB(t)
	// Unique marker per run: the dev/test DB is shared and not wiped between
	// runs, so every dimension value must be run-scoped or leftover rows from
	// a previous run would match the filters.
	mark := fmt.Sprintf("m%d", time.Now().UnixNano()%100000)

	mk := func(title, category, polarity string, verified bool, component, language, tags, action, asset string) int64 {
		id, err := pg.AddKnowledgeDoc(&KnowledgeDoc{
			Scope: "global", Category: category, Title: title, Content: "body " + title,
			Source: "manual", Polarity: polarity, Verified: verified,
			Component: component, Language: language, Tags: tags, Action: action, Asset: asset,
		})
		if err != nil {
			t.Fatalf("AddKnowledgeDoc(%s): %v", title, err)
		}
		return id
	}

	mk(mark+"-nginx", "web", "positive", true, mark+"-nginx", mark+"-go", mark+"-config,"+mark+"-rce", "proj-a", mark+"-a")
	mk(mark+"-log4j", "web", "positive", false, mark+"-log4j", mark+"-java", mark+"-jndi,"+mark+"-rce", "proj-a", mark+"-b")
	mk(mark+"-mysql", "priv", "negative", false, mark+"-mysql", mark+"-php", mark+"-sql,"+mark+"-priv", "proj-b", mark+"-c")

	// component filter
	hits, err := pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Component: mark + "-log4j", TopK: 10})
	if err != nil {
		t.Fatalf("search by component: %v", err)
	}
	if len(hits) != 1 || hits[0].Component != mark+"-log4j" {
		t.Fatalf("component filter: want 1 log4j hit, got %d (%+v)", len(hits), hits)
	}

	// language filter
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Language: mark + "-java", TopK: 10})
	if err != nil {
		t.Fatalf("search by language: %v", err)
	}
	if len(hits) != 1 || hits[0].Language != mark+"-java" {
		t.Fatalf("language filter: want 1 java hit, got %d (%+v)", len(hits), hits)
	}

	// tags filter: matching ANY tag; "sql" must not match "mysql" in the
	// component column, and the tag list is comma-anchored.
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Tags: []string{mark + "-jndi"}, TopK: 10})
	if err != nil {
		t.Fatalf("search by tag: %v", err)
	}
	if len(hits) != 1 || hits[0].Title != mark+"-log4j" {
		t.Fatalf("tag filter: want the log4j entry, got %+v", hits)
	}
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Tags: []string{mark + "-sql"}, TopK: 10})
	if err != nil {
		t.Fatalf("search by tag sql: %v", err)
	}
	if len(hits) != 1 || hits[0].Title != mark+"-mysql" {
		t.Fatalf("tag filter sql: want the mysql entry only, got %+v", hits)
	}

	// action / asset filters
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Action: "proj-b", TopK: 10})
	if err != nil {
		t.Fatalf("search by action: %v", err)
	}
	if len(hits) < 1 {
		t.Fatalf("action filter: want at least 1 hit, got %d", len(hits))
	}
	for _, h := range hits {
		if h.Action != "proj-b" {
			t.Fatalf("action filter leaked a %q row", h.Action)
		}
	}
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Asset: mark + "-b", TopK: 10})
	if err != nil {
		t.Fatalf("search by asset: %v", err)
	}
	if len(hits) != 1 || hits[0].Asset != mark+"-b" {
		t.Fatalf("asset filter: want 1 hit, got %d (%+v)", len(hits), hits)
	}

	// polarity + verified still work alongside the new dimensions
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Polarity: []string{"negative"}, Tags: []string{mark + "-priv"}, TopK: 10})
	if err != nil {
		t.Fatalf("search by polarity: %v", err)
	}
	if len(hits) != 1 || hits[0].Polarity != "negative" {
		t.Fatalf("polarity filter: want 1 negative hit, got %d (%+v)", len(hits), hits)
	}
	yes := true
	hits, err = pg.SearchKnowledgeKeyword("", 0, KnowledgeFilter{Verified: &yes, Tags: []string{mark + "-config"}, TopK: 10})
	if err != nil {
		t.Fatalf("search by verified: %v", err)
	}
	if len(hits) != 1 || !hits[0].Verified || hits[0].Title != mark+"-nginx" {
		t.Fatalf("verified filter: want 1 verified hit, got %d (%+v)", len(hits), hits)
	}
}

// TestKnowledgeDocRoundTrip checks that the dimension columns survive a
// write → read cycle (GetKnowledgeDoc + ListKnowledgeDocs).
func TestKnowledgeDocRoundTrip(t *testing.T) {
	pg := openTestDB(t)
	id, err := pg.AddKnowledgeDoc(&KnowledgeDoc{
		Scope: "global", Category: "web", Title: "t", Content: "c", Source: "manual",
		Polarity: "negative", Verified: true, CVE: "CVE-2021-44228",
		Component: "log4j", Language: "java", Tags: "jndi, rce , jndi",
		Action: "proj", Asset: "host",
	})
	if err != nil {
		t.Fatalf("AddKnowledgeDoc: %v", err)
	}
	doc, err := pg.GetKnowledgeDoc(id)
	if err != nil || doc == nil {
		t.Fatalf("GetKnowledgeDoc: %v", err)
	}
	if doc.Component != "log4j" || doc.Language != "java" || doc.CVE != "CVE-2021-44228" {
		t.Fatalf("dimension columns lost: %+v", doc)
	}
	// tags are normalized (trimmed, de-duplicated, order preserved)
	if doc.Tags != "jndi,rce" {
		t.Fatalf("tags normalization: want %q, got %q", "jndi,rce", doc.Tags)
	}
	docs, err := pg.ListKnowledgeDocs("global", 0)
	if err != nil {
		t.Fatalf("ListKnowledgeDocs: %v", err)
	}
	found := false
	for _, d := range docs {
		if d.ID == id {
			found = true
			if d.Component != "log4j" || d.Tags != "jndi,rce" || d.Action != "proj" || d.Asset != "host" {
				t.Fatalf("list row lost dimensions: %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("doc #%d missing from list", id)
	}
}

// TestUpdateKnowledgeDocCurator checks the curator write path.
func TestUpdateKnowledgeDocCurator(t *testing.T) {
	pg := openTestDB(t)
	id, err := pg.AddKnowledgeDoc(&KnowledgeDoc{
		Scope: "global", Category: "misc", Title: "vague", Content: "old", Source: "manual",
	})
	if err != nil {
		t.Fatalf("AddKnowledgeDoc: %v", err)
	}
	err = pg.UpdateKnowledgeDocCurator(id, &KnowledgeDoc{
		Category: "sqli", Title: "布尔盲注检测", Content: "new", Polarity: "negative",
		Verified: true, Component: "mysql", Language: "php", Tags: "sql",
	})
	if err != nil {
		t.Fatalf("UpdateKnowledgeDocCurator: %v", err)
	}
	doc, err := pg.GetKnowledgeDoc(id)
	if err != nil || doc == nil {
		t.Fatalf("GetKnowledgeDoc: %v", err)
	}
	if doc.Category != "sqli" || doc.Title != "布尔盲注检测" || doc.Content != "new" {
		t.Fatalf("curator edit not applied: %+v", doc)
	}
	if doc.Polarity != "negative" || !doc.Verified || doc.Component != "mysql" {
		t.Fatalf("curator dimensions not applied: %+v", doc)
	}
}
