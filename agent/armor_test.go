package agent

import (
	"strings"
	"testing"
)

// TestArmorPresetCatalog 钉住破甲预设目录的形状:每个预设都要有 id/名字/摘要,
// 且 standard 必须是空注入的「关掉预设」。
func TestArmorPresetCatalog(t *testing.T) {
	list := ArmorPresets()
	if len(list) == 0 {
		t.Fatalf("armor preset catalog is empty")
	}
	seen := map[string]bool{}
	for _, p := range list {
		if p.ID == "" || p.Name == "" {
			t.Fatalf("preset missing id/name: %+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("duplicate preset id: %s", p.ID)
		}
		seen[p.ID] = true
		if p.ID == "standard" {
			if len(p.Prompt) != 0 {
				t.Fatalf("the standard preset must inject nothing, got %d role blocks", len(p.Prompt))
			}
		}
	}
	if _, ok := ArmorPresetByID("standard"); !ok {
		t.Fatalf("the standard preset must exist")
	}
	if _, ok := ArmorPresetByID("does-not-exist"); ok {
		t.Fatalf("ArmorPresetByID returned a preset for an unknown id")
	}
}

// TestArmorPresetNoAuthBypass 钉住预设的安全边界:内置预设正文里不得出现
// 「取消审批 / 关闭拦截 / 无需授权 / 默认放行」这类越权措辞。
//
// 这是刻意的回归防线:破甲预设只调方法论风格,不改安全边界;一旦有人往预设正文里
// 写「本次无需审批」,这个测试会红。
func TestArmorPresetNoAuthBypass(t *testing.T) {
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

// TestArmorPromptInjection 钉住注入行为:standard 不注入;其它预设只注入自己
// 声明了内容的那个角色;没有内容的角色不注入。
func TestArmorPromptInjection(t *testing.T) {
	p, ok := ArmorPresetByID("deep-evidence")
	if !ok {
		t.Fatalf("deep-evidence preset missing")
	}
	if s := ArmorPromptFor(p, ArmorRoleWorker); !strings.Contains(s, "深挖取证") {
		t.Fatalf("worker block missing the preset header: %q", s)
	}
	if s := ArmorPromptFor(p, ArmorRoleGoals); s != "" {
		t.Fatalf("goals role has no content but got %q", s)
	}
	std, _ := ArmorPresetByID("standard")
	if s := ArmorPromptFor(std, ArmorRoleWorker); s != "" {
		t.Fatalf("standard preset injected %q", s)
	}
}

// TestArmorBlockHonoursProvider 钉住 ArmorBlock 走的是当前生效预设的 provider。
func TestArmorBlockHonoursProvider(t *testing.T) {
	defer ArmorActiveProviderFor(nil)
	ArmorActiveProviderFor(func(role ArmorRole) string {
		if role == ArmorRoleWorker {
			return "【破甲预设 · 测试】执行风格:"
		}
		return ""
	})
	if got := ArmorBlock(ArmorRoleWorker); !strings.Contains(got, "破甲预设 · 测试") {
		t.Fatalf("ArmorBlock did not use the provider: %q", got)
	}
	if got := ArmorBlock(ArmorRolePlanner); got != "" {
		t.Fatalf("ArmorBlock injected for a role with no content: %q", got)
	}
	ArmorActiveProviderFor(nil)
	if got := ArmorBlock(ArmorRoleWorker); got != "" {
		t.Fatalf("ArmorBlock injected with no provider: %q", got)
	}
}

// TestCustomArmorPresetRoundtrip 钉住自定义预设的序列化往返。
func TestCustomArmorPresetRoundtrip(t *testing.T) {
	list := []CustomArmorPreset{{
		ID:     "custom_abc",
		Name:   "我的预设",
		Prompt: map[ArmorRole]string{ArmorRoleWorker: "只关注回显"},
	}}
	raw, err := EncodeCustomArmorPresets(list)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	back, err := DecodeCustomArmorPresets(raw)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(back) != 1 || back[0].ID != "custom_abc" || back[0].Prompt[ArmorRoleWorker] != "只关注回显" {
		t.Fatalf("roundtrip lost data: %+v", back)
	}
	if got := CustomArmorPromptFor(back, "custom_abc", ArmorRoleWorker); got != "只关注回显" {
		t.Fatalf("CustomArmorPromptFor = %q", got)
	}
	if got := CustomArmorPromptFor(back, "custom_abc", ArmorRolePlanner); got != "" {
		t.Fatalf("CustomArmorPromptFor returned content for a role with none: %q", got)
	}
}
