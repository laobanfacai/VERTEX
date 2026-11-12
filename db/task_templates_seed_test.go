package db

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestTaskTemplateSeedV2KeysResolvable 守住增量门最容易犯的错：
// builtinTaskTemplatesV2Keys 里写的 nkey 在种子文件里不存在（拼错、改名后忘同步），
// 结果老部署升级后静默地什么都不补，只有用户发现模版没出现时才暴露。
func TestTaskTemplateSeedV2KeysResolvable(t *testing.T) {
	all, err := loadTaskTemplateSeed()
	if err != nil {
		t.Fatalf("loadTaskTemplateSeed: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("种子文件里没有模版")
	}
	byKey := make(map[string]taskTemplateSeed, len(all))
	for _, tpl := range all {
		byKey[tpl.NKey] = tpl
	}
	for _, k := range builtinTaskTemplatesV2Keys {
		if _, ok := byKey[k]; !ok {
			t.Fatalf("builtinTaskTemplatesV2Keys 里的 %q 在种子文件里不存在", k)
		}
	}
	sub := seedTemplateSubset(all, builtinTaskTemplatesV2Keys)
	if len(sub) != len(builtinTaskTemplatesV2Keys) {
		t.Fatalf("挑出 %d 个，期望 %d 个", len(sub), len(builtinTaskTemplatesV2Keys))
	}
}

// TestTaskTemplateSeedShape 校验每条种子都满足建表/入库前的长度约束，
// 否则播种会写进一条空模版（播种走裸 SQL，不过 normalizeTaskTemplateInput）。
func TestTaskTemplateSeedShape(t *testing.T) {
	all, err := loadTaskTemplateSeed()
	if err != nil {
		t.Fatalf("loadTaskTemplateSeed: %v", err)
	}
	seen := map[string]bool{}
	for _, tpl := range all {
		if tpl.NKey == "" || tpl.Name == "" || tpl.Description == "" || tpl.Goal == "" {
			t.Fatalf("模版 %q 有空字段（name/description/goal/nkey 都必填）", tpl.NKey)
		}
		if strings.TrimSpace(tpl.Goal) != tpl.Goal || strings.TrimSpace(tpl.Description) != tpl.Description {
			t.Fatalf("模版 %q 的文本首尾有空白", tpl.NKey)
		}
		if seen[tpl.NKey] {
			t.Fatalf("nkey 重复: %s", tpl.NKey)
		}
		seen[tpl.NKey] = true
		if n := utf8.RuneCountInString(tpl.Name); n > MaxTaskTemplateNameRunes {
			t.Fatalf("模版 %q 的 name 有 %d 字，超过 %d", tpl.NKey, n, MaxTaskTemplateNameRunes)
		}
		if n := utf8.RuneCountInString(tpl.Goal); n > MaxTaskTemplateTextRunes {
			t.Fatalf("模版 %q 的 goal 有 %d 字，超过 %d", tpl.NKey, n, MaxTaskTemplateTextRunes)
		}
		if n := utf8.RuneCountInString(tpl.Description); n > MaxTaskTemplateTextRunes {
			t.Fatalf("模版 %q 的 description 超过 %d 字", tpl.NKey, MaxTaskTemplateTextRunes)
		}
	}
	// SRC 模版带来的红线/预算段落是它存在的意义，不能被改写成一个空壳。
	var src taskTemplateSeed
	for _, tpl := range all {
		if tpl.NKey == "src_authorized" {
			src = tpl
		}
	}
	if src.NKey == "" {
		t.Fatal("缺少 src_authorized 模版")
	}
	for _, must := range []string{"一票否决", "接口语义分级", "预算", "RULES_LOADED"} {
		if !strings.Contains(src.Goal, must) {
			t.Fatalf("src_authorized 的 goal 缺少关键段落 %q", must)
		}
	}
}

// TestTaskTemplateSeedToolPreflight 守住 WSARTEX 与上游的能力差集：
// 移动端/小程序模版引用的设备纳管与 Burp MCP 不在本仓分发范围内，必须自带
// 「工具前置」降级说明。否则 agent 会照着模版去调不存在的工具，用户看到的
// 就是「工具没安装所以整条链路卡住」。
func TestTaskTemplateSeedToolPreflight(t *testing.T) {
	all, err := loadTaskTemplateSeed()
	if err != nil {
		t.Fatalf("loadTaskTemplateSeed: %v", err)
	}
	for _, nkey := range []string{"mobile_app", "miniprogram"} {
		var goal string
		for _, tpl := range all {
			if tpl.NKey == nkey {
				goal = tpl.Goal
			}
		}
		if goal == "" {
			t.Fatalf("缺少 %s 模版", nkey)
		}
		if !strings.Contains(goal, "【工具前置】") {
			t.Fatalf("%s 缺少【工具前置】降级说明", nkey)
		}
	}
}
