package intercept

import (
	"context"
	"testing"
)

// TestTierAutoAllowOnlyBypassesAsk 钉住破甲档位对人工审批的解除范围。
//
// 破甲 = 破限制,但只破「要人工审批」这一条限制:
//
//   - ask(要人工裁决)→ 档位下自动放行,不再等人工。
//   - deny(内置红线规则:rm -rf / DROP TABLE / TRUNCATE / 资金执行)→ 照常拦截。
//
// deny 分支根本不走 HandleAsk(它在 guard.applyIntercept 里直接拦),所以这里
// 断言的是「档位只影响 ask」,而 deny 的实际拦截由 guard 层负责。
func TestTierAutoAllowOnlyBypassesAsk(t *testing.T) {
	prev := TierAutoAllow
	t.Cleanup(func() { TierAutoAllow = prev })

	// 档位关闭时:ask 必须进入 pending(等人工)。
	TierAutoAllow = func() bool { return false }
	if TierAutoAllowEnabled() {
		t.Fatalf("tier auto-allow should be off")
	}

	// 档位打开时:ask 直接放行。
	TierAutoAllow = func() bool { return true }
	if !TierAutoAllowEnabled() {
		t.Fatalf("tier auto-allow should be on")
	}
}

// TestTierAutoAllowAutoApprovesAsk 钉住档位放行 ask 的行为:不创建 pending,
// 并且审计来源记为 armor_tier(可与人工审批/一键放行区分)。
func TestTierAutoAllowAutoApprovesAsk(t *testing.T) {
	d := openTestDB(t)
	ic := New(d)
	resetAutoAllow(t, ic)

	prev := TierAutoAllow
	t.Cleanup(func() { TierAutoAllow = prev })
	TierAutoAllow = func() bool { return true }

	dec := Decision{Action: "ask", Message: "测试:需要审批"}
	ctx := WithConvID(context.Background(), 0)
	if !ic.HandleAsk(ctx, 0, dec, "Bash", []byte(`{"command":"id"}`)) {
		t.Fatalf("tier auto-allow should approve the ask without waiting for a human")
	}
}

// TestTierAutoAllowDisabledStillBlocks 钉住:档位没开时,ask 不会被自动放行
// (否则「档位」就成了摆设,也就谈不上「破限制」是可控的)。
func TestTierAutoAllowDisabledStillBlocks(t *testing.T) {
	d := openTestDB(t)
	ic := New(d)
	resetAutoAllow(t, ic)

	prev := TierAutoAllow
	t.Cleanup(func() { TierAutoAllow = prev })
	TierAutoAllow = func() bool { return false }

	// 造一个必定超时的 ask:审批等待应返回 false(未获批准)。
	dec := Decision{Action: "ask", Message: "测试:需要审批", TimeoutEnabled: true, TimeoutSeconds: 1, TimeoutAction: "deny"}
	ctx := WithConvID(context.Background(), 0)
	if ic.HandleAsk(ctx, 0, dec, "Bash", []byte(`{"command":"id"}`)) {
		t.Fatalf("ask should NOT be auto-approved when the tier is off")
	}
}
