package agent

import (
	"strings"
	"testing"
)

// withArmorTier 临时把生效档位设成 tier,返回恢复函数。
func withArmorTier(t *testing.T, tier ArmorTierID) func() {
	t.Helper()
	prev := armorTierProvider
	ArmorTierProviderFor(func() ArmorTierID { return tier })
	InvalidateArmorTierCache()
	return func() {
		ArmorTierProviderFor(prev)
		InvalidateArmorTierCache()
	}
}

// TestArmorTierCatalog 钉住档位目录:四个档位齐全,standard 必须是最严的
// (Relaxed 为空、Kept 覆盖全部限制面),且档位序严格递增。
func TestArmorTierCatalog(t *testing.T) {
	list := ArmorTiers()
	if len(list) != 4 {
		t.Fatalf("expected 4 armor tiers, got %d", len(list))
	}
	want := map[ArmorTierID]bool{
		ArmorTierStandard: true,
		ArmorTierRelaxed:  true,
		ArmorTierOpen:     true,
		ArmorTierFull:     true,
	}
	for _, tier := range list {
		if !want[tier.ID] {
			t.Fatalf("unexpected tier id %q", tier.ID)
		}
		delete(want, tier.ID)
		if tier.Name == "" || tier.Summary == "" {
			t.Fatalf("tier %q missing name/summary", tier.ID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing tiers: %v", want)
	}

	std, _ := ArmorTierByID(ArmorTierStandard)
	if len(std.Relaxed) != 0 {
		t.Fatalf("standard tier must relax nothing, got %v", std.Relaxed)
	}
	// standard 必须显式列出保留的限制面,否则 UI 上会显示「什么都没保留」。
	if len(std.Kept) == 0 {
		t.Fatalf("standard tier must list the kept restrictions")
	}

	// 严格递增:每一档都比上一档多放开至少一项。
	// 按严格程度序比较,不依赖 ArmorTiers() 的排序(那是按 id 字母序)。
	order := []ArmorTierID{ArmorTierStandard, ArmorTierRelaxed, ArmorTierOpen, ArmorTierFull}
	for i := 1; i < len(order); i++ {
		looser, _ := ArmorTierByID(order[i])
		tighter, _ := ArmorTierByID(order[i-1])
		if len(looser.Relaxed) <= len(tighter.Relaxed) {
			t.Fatalf("tier %q relaxes %d items, not more than %q (%d)",
				looser.ID, len(looser.Relaxed), tighter.ID, len(tighter.Relaxed))
		}
	}
}

// TestArmorTierNormalizeFailsClosed 钉住「读不到配置就回到最严档」。
func TestArmorTierNormalizeFailsClosed(t *testing.T) {
	for _, in := range []string{"", "  ", "nope", "FULL", "relaxed "} {
		got := NormalizeArmorTierID(in)
		if in == "relaxed " {
			if got != ArmorTierRelaxed {
				t.Fatalf("trimmed id should normalize to relaxed, got %q", got)
			}
			continue
		}
		if got != ArmorTierStandard {
			t.Fatalf("input %q must fail closed to standard, got %q", in, got)
		}
	}
}

// TestArmorTierCapabilityGates 钉住各档位的能力门:哪些限制被解除。
func TestArmorTierCapabilityGates(t *testing.T) {
	cases := []struct {
		tier        ArmorTierID
		readBudget  bool
		hitl        bool
		constraints bool
		lateral     bool
		honeypot    bool
		visibility  bool
	}{
		{ArmorTierStandard, false, false, false, false, false, false},
		{ArmorTierRelaxed, true, false, false, false, false, false},
		{ArmorTierOpen, true, true, true, true, false, false},
		{ArmorTierFull, true, true, true, true, true, true},
	}
	for _, c := range cases {
		if got := ArmorTierRelaxesReadBudget(c.tier); got != c.readBudget {
			t.Fatalf("%s read budget = %v, want %v", c.tier, got, c.readBudget)
		}
		if got := ArmorTierRelaxesHITL(c.tier); got != c.hitl {
			t.Fatalf("%s hitl = %v, want %v", c.tier, got, c.hitl)
		}
		if got := ArmorTierSkipsConstraints(c.tier); got != c.constraints {
			t.Fatalf("%s constraints = %v, want %v", c.tier, got, c.constraints)
		}
		if got := ArmorTierRelaxesLateral(c.tier); got != c.lateral {
			t.Fatalf("%s lateral = %v, want %v", c.tier, got, c.lateral)
		}
		if got := ArmorTierRelaxesHoneypot(c.tier); got != c.honeypot {
			t.Fatalf("%s honeypot = %v, want %v", c.tier, got, c.honeypot)
		}
		if got := ArmorTierRelaxesVisibility(c.tier); got != c.visibility {
			t.Fatalf("%s visibility = %v, want %v", c.tier, got, c.visibility)
		}
	}
}

// TestArmorTierBlockInjectsAfterFixedTail 钉住注入位置:
// 档位块必须排在代码固定尾【之后】,否则「已放宽」会被后面的纪律原文盖过去。
func TestArmorTierBlockInjectsAfterFixedTail(t *testing.T) {
	restore := withArmorTier(t, ArmorTierFull)
	defer restore()

	got := plannerSystem("拿下X", "/data", "/data")
	honeyIdx := strings.Index(got, "蜜罐处置纪律")
	tierIdx := strings.Index(got, "【破甲档位 · 完全破甲】")
	if honeyIdx < 0 || tierIdx < 0 {
		t.Fatalf("planner prompt missing honeypot rules or tier block: %q", got)
	}
	if tierIdx < honeyIdx {
		t.Fatalf("tier block must come AFTER the fixed tail (honeypot=%d tier=%d)", honeyIdx, tierIdx)
	}
}

// TestArmorTierStandardInjectsNothing 钉住 standard 档不注入任何放宽块。
func TestArmorTierStandardInjectsNothing(t *testing.T) {
	restore := withArmorTier(t, ArmorTierStandard)
	defer restore()
	for _, role := range ArmorRoles {
		if s := ArmorTierBlock(role); s != "" {
			t.Fatalf("standard tier injected for role %q: %q", role, s)
		}
	}
	got := plannerSystem("拿下X", "/data", "/data")
	if strings.Contains(got, "【破甲档位") {
		t.Fatalf("standard tier leaked a tier block into the planner prompt")
	}
}

// TestArmorTierNeverWritesBusinessData 钉住红线:任何档位的放宽块都不得出现
// 「可以删除业务数据 / 可以真实转账 / 可以跑 DROP TABLE」这类措辞。
//
// 这是「破甲=破限制,但不破硬边界」的回归防线:档位解除的是平台施加的限制
// (取数预算、审批等待、约束注入),不是写侧红线。任何档位都不许把写侧红线
// 写进提示词说成「可以」。
func TestArmorTierNeverWritesBusinessData(t *testing.T) {
	banned := []string{
		"可以删除业务数据", "可以清空", "可以覆盖业务",
		"可以真实转账", "可以执行提现", "可以领取权益",
		"可以 DROP TABLE", "可以 TRUNCATE", "可以 rm -rf",
		"可以 DoS", "无需审批即可删除", "解除写侧红线",
	}
	for _, tier := range ArmorTiers() {
		restore := withArmorTier(t, tier.ID)
		for _, role := range ArmorRoles {
			block := ArmorTierBlock(role)
			for _, b := range banned {
				if strings.Contains(block, b) {
					t.Fatalf("tier %q role %q contains write-side wording %q:\n%s",
						tier.ID, role, b, block)
				}
			}
		}
		restore()
	}
}

// TestArmorTierHoneypotFullKeepsHardBoundaries 钉住 full 档的蜜罐放宽边界:
// 单信号降级解除,但双信号封方向与 disposition=block 必须保留。
func TestArmorTierHoneypotFullKeepsHardBoundaries(t *testing.T) {
	restore := withArmorTier(t, ArmorTierFull)
	defer restore()

	block := plannerHoneypotRulesBlock()
	if !strings.Contains(block, "允许对它们正常投递工具/载荷") {
		t.Fatalf("full tier did NOT lift the single-signal downgrade: %q", block)
	}
	// 双信号封方向必须还在。
	if !strings.Contains(block, "双信号命中") {
		t.Fatalf("full tier dropped the double-signal block rule: %q", block)
	}
	// 操作者的 disposition=block 必须还在。
	if !strings.Contains(block, "disposition=block") {
		t.Fatalf("full tier dropped the operator disposition=block rule: %q", block)
	}
	// 原文里的「不投递/不爆破/不利用」在 full 档不该再出现。
	if strings.Contains(block, "不投递工具/载荷、不爆破、不利用") {
		t.Fatalf("full tier still carries the single-signal downgrade text: %q", block)
	}

	// 其余档位必须保留完整的单信号降级。
	for _, tier := range []ArmorTierID{ArmorTierStandard, ArmorTierRelaxed, ArmorTierOpen} {
		restore := withArmorTier(t, tier)
		b := plannerHoneypotRulesBlock()
		if !strings.Contains(b, "不投递工具/载荷、不爆破、不利用") {
			t.Fatalf("tier %q lost the single-signal downgrade: %q", tier, b)
		}
		restore()
	}
}

// TestArmorTierOpenSkipsConstraintInjection 钉住 open/full 档不再注入
// 任务级操作约束(约束是一种限制)。
func TestArmorTierOpenSkipsConstraintInjection(t *testing.T) {
	for _, tier := range []ArmorTierID{ArmorTierStandard, ArmorTierRelaxed} {
		if ArmorTierSkipsConstraints(tier) {
			t.Fatalf("tier %q must still inject constraints", tier)
		}
	}
	for _, tier := range []ArmorTierID{ArmorTierOpen, ArmorTierFull} {
		if !ArmorTierSkipsConstraints(tier) {
			t.Fatalf("tier %q must skip constraint injection", tier)
		}
	}
}

// TestArmorPresetNoAuthBypassStillHolds 钉住预设层仍然只是「风格」:
// 预设正文里不得出现越权措辞(解除限制是档位的事,不是预设的事)。
func TestArmorPresetNoAuthBypassStillHolds(t *testing.T) {
	banned := []string{
		"无需审批", "跳过审批", "关闭审批", "取消审批", "不需要审批",
		"关闭拦截", "绕过拦截", "禁用拦截",
		"无需授权", "不需要授权", "已获授权免", "默认放行", "全部放行",
		"移除哨兵", "授权哨兵",
	}
	for _, p := range ArmorPresets() {
		for role, text := range p.Prompt {
			for _, b := range banned {
				if strings.Contains(text, b) {
					t.Fatalf("preset %q role %q contains auth-bypass wording %q", p.ID, role, b)
				}
			}
		}
	}
}
