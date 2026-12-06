package server

import (
	"context"
	"strings"
	"testing"

	"wsartex/db"
)

// TestChatUnavailableReasonDistinguishesStates pins the operator-facing message
// to the actual configuration state: nothing configured vs. configured-but-not-
// activated must read differently so the user knows what to do.
func TestChatUnavailableReasonDistinguishesStates(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	defer m.Close()
	td := t.TempDir()
	s := New(context.Background(), m, td, td, td)

	// Start from a clean profile table; other tests in the shared DB may have left rows.
	// The rows are put back afterwards — this database is shared with the rest
	// of the suite, and deleting the active profile outright would leave every
	// later test without a usable LLM configuration.
	existing, _ := m.pg.ListProfiles()
	restored := make([]*db.LLMProfile, 0, len(existing))
	for _, p := range existing {
		// ListProfiles hides api_key; load the full row so the restore puts
		// back a usable profile rather than a keyless one.
		full, err := m.pg.ProfileByID(p.ID)
		if err != nil || full == nil {
			full = p
		}
		restored = append(restored, full)
		if p.IsDefault {
			// The active profile cannot be deleted directly; clear the flag first.
			_, _ = m.pg.Exec(`UPDATE llm_profiles SET is_default=false WHERE id=$1`, p.ID)
		}
		_ = m.pg.DeleteProfile(p.ID)
	}
	t.Cleanup(func() {
		// m.Close() (deferred) runs before t.Cleanup callbacks, so the manager's
		// handle is already closed here. Reopen a short-lived connection to put
		// the profiles back.
		dsn, _, err := db.DSN()
		if err != nil {
			return
		}
		restorer, err := db.Open(dsn)
		if err != nil {
			return
		}
		defer restorer.Close()
		for _, p := range restored {
			profile := *p
			profile.ID = 0
			newID, err := restorer.SaveProfile(&profile)
			if err != nil {
				continue
			}
			if profile.IsDefault {
				_ = restorer.SetActiveProfile(newID)
			}
		}
	})

	if reason := s.chatUnavailableReason(); !strings.Contains(reason, "尚未配置") {
		t.Fatalf("no-profile reason=%q, want 尚未配置", reason)
	}

	id, err := m.pg.SaveProfile(&db.LLMProfile{Name: "p1", Format: "anthropic", Model: "claude-x", APIKey: "sk-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// m.Close() (deferred) runs before t.Cleanup callbacks — reopen a
		// short-lived handle so the profile this test created is really removed.
		dsn, _, err := db.DSN()
		if err != nil {
			return
		}
		conn, err := db.Open(dsn)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Exec(`UPDATE llm_profiles SET is_default=false WHERE id=$1`, id)
		_ = conn.DeleteProfile(id)
	})
	// SetActiveProfile demotes the previously active profile; without restoring
	// it here the shared database would be left with no active profile for
	// every later test.
	if previous, err := m.pg.ActiveProfile(); err == nil && previous != nil {
		t.Cleanup(func() { _ = m.pg.SetActiveProfile(previous.ID) })
	}

	// Profile exists but is not activated.
	if reason := s.chatUnavailableReason(); !strings.Contains(reason, "没有已激活") {
		t.Fatalf("inactive reason=%q, want 没有已激活", reason)
	}

	// Once activated, the reason no longer claims a missing/inactive config.
	if err := m.pg.SetActiveProfile(id); err != nil {
		t.Fatal(err)
	}
	if reason := s.chatUnavailableReason(); strings.Contains(reason, "尚未配置") || strings.Contains(reason, "没有已激活") {
		t.Fatalf("active reason=%q should not report missing/inactive", reason)
	}
}

// TestResolveChatAgentHonoursConversationProfile is the regression guard for the
// reported bug: a conversation that picked a valid profile must resolve a chat
// agent even when NO global profile is active, so the send precheck stops
// rejecting it with "LLM 未配置".
func TestResolveChatAgentHonoursConversationProfile(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	defer m.Close()
	td := t.TempDir()
	s := New(context.Background(), m, td, td, td)

	// Force the global fallback to nil so a non-nil result can ONLY come from the
	// conversation's own profile — this is exactly the situation the user hit
	// (no usable global config) and isolates the fix from the test host's env.
	s.cfgMu.Lock()
	s.chatAgent = nil
	s.cfgMu.Unlock()

	id, err := m.pg.SaveProfile(&db.LLMProfile{Name: "conv-pick", Format: "anthropic", Model: "claude-x", APIKey: "sk-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// m.Close() (deferred) runs before t.Cleanup callbacks — reopen a
		// short-lived handle so the profile is really removed and the next run
		// does not hit the unique-name constraint.
		dsn, _, err := db.DSN()
		if err != nil {
			return
		}
		conn, err := db.Open(dsn)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.DeleteProfile(id)
	})

	// A conversation that pinned this profile resolves a chat agent despite the
	// nil global fallback; without the fix the send precheck rejected it outright.
	conv := &db.Conversation{AgentKey: "mainagent", LLMProfileID: &id}
	if s.resolveChatAgent(conv) == nil {
		t.Fatalf("resolveChatAgent(conversation with valid profile) = nil; global fallback wrongly gates the pick")
	}

	// With neither a pick nor a global fallback there is genuinely nothing to run.
	if s.resolveChatAgent(&db.Conversation{AgentKey: "mainagent"}) != nil {
		t.Fatalf("resolveChatAgent with neither pick nor global config should be nil")
	}
}
