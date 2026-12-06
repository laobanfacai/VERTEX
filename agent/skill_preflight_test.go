package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestSkillPreflightBlock checks the pre-run skill hint block: it stays silent
// when the feature is off, names the matching skill when the intent matches,
// and never names a skill the agent cannot see.
func TestSkillPreflightBlock(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{
		"summary":    "对目标做 MQTT broker 的匿名接入与主题枚举越权验证",
		"chain_tags": []string{"web"},
	})

	// off by default → no block
	SetSkillPreflightIndex("worker", []SkillHint{
		{Name: "mqtt-iov", Description: "测试 MQTT broker 或车联网后端时调用", Keywords: []string{"CWE-284"}},
	})
	if got := skillPreflightBlock(t.Context(), "worker", payload); got != "" {
		t.Fatalf("preflight must be silent when disabled, got %q", got)
	}

	SkillPreflightEnabled = func() bool { return true }
	defer func() { SkillPreflightEnabled = nil }()

	// no visible skills for this agent → silent
	if got := skillPreflightBlock(t.Context(), "pentest", payload); got != "" {
		t.Fatalf("preflight must not name skills of another agent, got %q", got)
	}

	// matching intent → the mqtt skill is named
	got := skillPreflightBlock(t.Context(), "worker", payload)
	if got == "" {
		t.Fatal("preflight produced no block for a matching intent")
	}
	if !strings.Contains(got, "mqtt-iov") {
		t.Fatalf("preflight did not name the matching skill: %q", got)
	}
	if !strings.Contains(got, "Skill") {
		t.Fatalf("preflight block lacks the section header: %q", got)
	}

	// unrelated intent → silent
	other, _ := json.Marshal(map[string]any{"summary": "整理报告排版"})
	if got := skillPreflightBlock(t.Context(), "worker", other); got != "" {
		t.Fatalf("preflight must stay silent for an unrelated intent, got %q", got)
	}
}

// TestSkillPreflightCWEHint checks that a CWE in the intent points at the
// skill carrying that CWE tag.
func TestSkillPreflightCWEHint(t *testing.T) {
	SkillPreflightEnabled = func() bool { return true }
	defer func() { SkillPreflightEnabled = nil }()
	SetSkillPreflightIndex("worker", []SkillHint{
		{Name: "iot-protocols", Description: "IoT 协议测试速查", Keywords: []string{"CWE-284", "CWE-862"}},
	})
	payload, _ := json.Marshal(map[string]any{"summary": "检查 CWE-862 缺失鉴权"})
	got := skillPreflightBlock(t.Context(), "worker", payload)
	if !strings.Contains(got, "iot-protocols") {
		t.Fatalf("CWE hint did not match the tagged skill: %q", got)
	}
}
