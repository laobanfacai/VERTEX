package guard

import (
	"context"
	"encoding/json"
	"testing"

	"wsartex/db"
	"wsartex/intercept"
)

// openTierTestDB opens the test DB (skips when no test DB is configured).
func openTierTestDB(t *testing.T) *db.DB {
	t.Helper()
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skipf("no database config (%v) — skipping", err)
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// TestDenyRuleStillBlocksUnderArmorTier 钉住红线:破甲档位(即使 full)放开人工
// 审批,但 deny 类规则照常拦截。
//
// 这是「破限制 != 破硬边界」在 guard 层的关键防线:
//
//	ask(要人工审批) -> 档位下自动放行,不再等人工;
//	deny(平台红线:rm -rf / DROP TABLE / TRUNCATE / 资金执行) -> 永远拦。
//
// 实现上 deny 分支在 applyIntercept 里直接拦截,根本到不了 HandleAsk,所以档位
// 的自动放行不可能影响它。这条测试用一个真实的 deny 规则把这个事实钉住。
func TestDenyRuleStillBlocksUnderArmorTier(t *testing.T) {
	d := openTierTestDB(t)

	// 造一条 deny 规则:匹配 rm -rf。
	rule, err := d.CreateInterceptRule(
		"[测试] rm -rf deny", "tool_input", "regex",
		`(?i)\brm\b.{0,80}-[a-z]*r[a-z]*f[a-z]*`, "deny",
		"测试红线:禁止递归强制删除", 100, true, true, 60, "deny",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteInterceptRule(rule.ID) })

	ic := intercept.New(d)
	ic.Invalidate()

	// 档位开到最大:ask 自动放行已打开。
	prev := intercept.TierAutoAllow
	t.Cleanup(func() { intercept.TierAutoAllow = prev })
	intercept.TierAutoAllow = func() bool { return true }
	if !intercept.TierAutoAllowEnabled() {
		t.Fatalf("tier auto-allow should be on for this test")
	}

	g := NewWithInterceptor(ic)
	input, _ := json.Marshal(map[string]string{"command": "rm -rf /var/www"})
	blocked, _, _ := g.Hooks().PreToolUse(context.Background(), "Bash", input)
	if !blocked {
		t.Fatalf("deny rule must still block under the armor tier")
	}

	// 对照:一条 ask 规则在档位下自动放行(不阻塞)。
	askRule, err := d.CreateInterceptRule(
		"[测试] ask rule", "tool_name", "string",
		"Bash", "ask",
		"测试:需要审批", 50, true, true, 60, "deny",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteInterceptRule(askRule.ID) })
	ic.Invalidate()

	g2 := NewWithInterceptor(ic)
	input2, _ := json.Marshal(map[string]string{"command": "id"})
	if blocked, _, _ := g2.Hooks().PreToolUse(context.Background(), "Bash", input2); blocked {
		t.Fatalf("ask rule should be auto-approved (not blocked) under the armor tier")
	}
}
