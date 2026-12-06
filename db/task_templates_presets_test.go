package db

import (
	"fmt"
	"strings"
	"testing"
)

// TestPresetTemplatesSeeded 钉住快速启动 8 个预设对应的详细作业书模版已落库,
// 且每一份都有实质内容(不是空壳)。
func TestPresetTemplatesSeeded(t *testing.T) {
	pg := openTestDB(t)
	for _, nkey := range builtinTaskTemplatesV5Keys {
		var name, goal string
		err := pg.QueryRow(`SELECT name, goal FROM task_templates WHERE nkey=$1`, nkey).Scan(&name, &goal)
		if err != nil {
			t.Fatalf("template %s missing: %v", nkey, err)
		}
		if len([]rune(goal)) < 400 {
			t.Fatalf("template %s goal too short (%d runes) — the quick-start presets need a real playbook", nkey, len([]rune(goal)))
		}
		if !strings.Contains(goal, "授权") {
			t.Fatalf("template %s goal does not mention the authorization boundary", nkey)
		}
	}
}

// TestPresetTemplatesNoWriteSideEffects 钉住这批作业书不引入写入类动作:
// 资金/数据类预设必须明确写「只判定不执行」,后台/订单预设必须写「只改无害字段」。
func TestPresetTemplatesNoWriteSideEffects(t *testing.T) {
	pg := openTestDB(t)
	cases := map[string]string{
		"preset_payment_flow": "只做逻辑判定",
		"preset_admin_panel":  "只改昵称",
		"preset_order_data":   "不实际改动任何订单",
	}
	for nkey, mustContain := range cases {
		var goal string
		if err := pg.QueryRow(`SELECT goal FROM task_templates WHERE nkey=$1`, nkey).Scan(&goal); err != nil {
			t.Fatalf("template %s missing: %v", nkey, err)
		}
		if !strings.Contains(goal, mustContain) {
			t.Fatalf("template %s does not contain the write-side-effect guard %q", nkey, mustContain)
		}
	}
}

// TestPresetTemplateSubset 钉住 v5 增量门只挑自己那 8 个 nkey,不会误补别的。
func TestPresetTemplateSubset(t *testing.T) {
	rows := presetTemplateRows()
	if len(rows) != len(builtinTaskTemplatesV5Keys) {
		t.Fatalf("preset rows = %d, v5 keys = %d", len(rows), len(builtinTaskTemplatesV5Keys))
	}
	got := seedTemplateSubset(rows, builtinTaskTemplatesV5Keys)
	if len(got) != len(builtinTaskTemplatesV5Keys) {
		t.Fatalf("subset returned %d rows want %d", len(got), len(builtinTaskTemplatesV5Keys))
	}
	for _, r := range got {
		if r.Goal == "" {
			t.Fatalf("template %s has an empty goal", r.NKey)
		}
		if !strings.Contains(r.Name, "作业书") {
			t.Fatalf("template %s name %q should be marked as the detailed playbook", r.NKey, r.Name)
		}
	}
	// 空 keys → 空结果(不返回全部)。
	if got := seedTemplateSubset(rows, nil); got != nil {
		t.Fatalf("subset with no keys returned %d rows", len(got))
	}
}

// TestPresetTemplateRowsUnique 钉住 8 个 nkey 不重复、名字不空。
func TestPresetTemplateRowsUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range presetTemplateRows() {
		if r.NKey == "" || r.Name == "" {
			t.Fatalf("preset row missing nkey/name: %+v", r)
		}
		if seen[r.NKey] {
			t.Fatalf("duplicate preset nkey: %s", r.NKey)
		}
		seen[r.NKey] = true
		if fmt.Sprintf("%s", r.Description) == "" {
			t.Fatalf("preset %s has an empty description", r.NKey)
		}
	}
}
