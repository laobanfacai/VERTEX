package db

// auxTables lists the tables this project creates outside schema.sql — every
// one of them is declared with CREATE TABLE IF NOT EXISTS inside its owning
// Go file and materialized lazily on first use.
//
// Factory reset must treat them as project tables; otherwise a legitimate
// reset is rejected with "database contains tables outside this project" as
// soon as one of them has been touched. TestAuxTablesInSync guards the list
// against drift, so adding a new CREATE TABLE IF NOT EXISTS in Go code without
// updating this list fails the build rather than the reset button.
var auxTables = []string{
	"asset_claims",
	"attack_hypotheses",
	"board_entries",
	"code_sources",
	"exploration_chain_verifications",
	"finding_fp_signatures",
	"knowledge_chunks",
	"llm_records",
	"llm_usage",
	"loot_items",
	"persistence_marks",
	"proxy_subs",
	"scope_rules",
}

// auxTableSet returns auxTables as a lookup set.
func auxTableSet() map[string]bool {
	set := make(map[string]bool, len(auxTables))
	for _, name := range auxTables {
		set[name] = true
	}
	return set
}
