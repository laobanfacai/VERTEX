package agent

import (
	"strings"
	"testing"
)

func TestBodySimilarity(t *testing.T) {
	x := []byte(strings.Repeat("the quick brown fox jumps over the lazy dog. ", 50))
	if s := bodySimilarity(x, x); s < 0.999 {
		t.Fatalf("identical bodies should be ~1, got %v", s)
	}
	y := []byte(strings.Repeat("completely different textual payload here! ", 50))
	if s := bodySimilarity(x, y); s > 0.2 {
		t.Fatalf("disjoint bodies should be low, got %v", s)
	}
	if s := bodySimilarity(nil, nil); s != 1 {
		t.Fatalf("two empty bodies should be 1, got %v", s)
	}
	if s := bodySimilarity(x, nil); s != 0 {
		t.Fatalf("one empty body should be 0, got %v", s)
	}
}

func probe(session string, status int, body string, ok bool) authzProbe {
	return authzProbe{Session: session, Status: status, body: []byte(body), ok: ok}
}

func TestClassifyAuthz(t *testing.T) {
	owner := strings.Repeat("ORDER#1024 total=$42.00 buyer=alice ", 40)
	another := strings.Repeat("welcome generic dashboard home page ", 40)

	t.Run("bola", func(t *testing.T) {
		v, conf, _, _, _ := classifyAuthz(
			probe("owner", 200, owner, true),
			probe("mallory", 200, owner, true), // other identity reads owner's object
			nil)
		if v != "likely_bola" || conf != "high" {
			t.Fatalf("got %s/%s, want likely_bola/high", v, conf)
		}
	})

	t.Run("authz_enforced", func(t *testing.T) {
		v, _, _, _, _ := classifyAuthz(
			probe("owner", 200, owner, true),
			probe("mallory", 403, "", true),
			nil)
		if v != "authz_enforced" {
			t.Fatalf("got %s, want authz_enforced", v)
		}
	})

	t.Run("unauth_access", func(t *testing.T) {
		anon := probe("", 200, owner, true)
		v, conf, _, _, _ := classifyAuthz(
			probe("owner", 200, owner, true),
			probe("mallory", 403, "", true),
			&anon)
		if v != "likely_unauth_access" || conf != "high" {
			t.Fatalf("got %s/%s, want likely_unauth_access/high", v, conf)
		}
	})

	t.Run("control_distinct", func(t *testing.T) {
		v, _, _, _, _ := classifyAuthz(
			probe("owner", 200, owner, true),
			probe("mallory", 200, another, true), // control sees its own/generic page
			nil)
		if v != "control_sees_distinct" {
			t.Fatalf("got %s, want control_sees_distinct", v)
		}
	})

	t.Run("baseline_not_2xx", func(t *testing.T) {
		v, _, _, _, _ := classifyAuthz(
			probe("owner", 401, "", true),
			probe("mallory", 200, owner, true),
			nil)
		if v != "inconclusive_baseline_not_2xx" {
			t.Fatalf("got %s, want inconclusive_baseline_not_2xx", v)
		}
	})

	t.Run("same_session_warns", func(t *testing.T) {
		_, _, _, _, reasons := classifyAuthz(
			probe("same", 200, owner, true),
			probe("same", 403, "", true),
			nil)
		joined := strings.Join(reasons, " ")
		if !strings.Contains(joined, "无法测试横向越权") {
			t.Fatalf("expected same-session warning, got %q", joined)
		}
	})
}
