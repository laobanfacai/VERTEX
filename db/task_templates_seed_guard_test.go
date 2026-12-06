package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSeedFileNeverRewrittenByTool 钉住「种子 JSON 只读」这条约束。
//
// 破甲档位机制把 db/task_templates_seed.json 当作「标准档」的权威定义:
// 档位切回 standard 时,内置模版正文直接用种子原文恢复
// (见 RestoreTemplatesBudget 的注释)。
//
// cmd/tplrelax 早先是「一次性放宽存量正文」的工具,它同时改种子和库里的行。
// 那会造成一个很难发现的连锁问题:跑一次 tplrelax 之后,种子里的正文已经
// 变成宽松版,于是「标准档」的定义被悄悄换掉了 —— 之后再切回 standard,
// 恢复出来的仍然是宽松正文,档位与正文对不上,而且没有任何报错。
//
// 所以这里做两件事:
//   1. 断言种子文件本身仍是标准档(带取数上限、不带「已解除/unlimited」标记);
//   2. 断言 cmd/tplrelax 里不再出现写种子文件的代码路径。
func TestSeedFileNeverRewrittenByTool(t *testing.T) {
	// ---- 1. 种子文件内容必须是标准档 ----------------------------------
	raw, err := os.ReadFile("task_templates_seed.json")
	if err != nil {
		t.Fatalf("read seed file: %v", err)
	}
	text := string(raw)
	for _, m := range []string{
		"vuln_samples = 5",
		"pii_active_fetch = 10",
		"response_body_max_mb = 10",
		"internal_lateral_hosts = 0",
	} {
		if !strings.Contains(text, m) {
			t.Errorf("seed file must carry the standard limit %q (seed = standard tier)", m)
		}
	}
	for _, m := range []string{"unlimited", "已解除"} {
		if strings.Contains(text, m) {
			t.Errorf("seed file must NOT carry the relaxed marker %q "+
				"(the seed defines the standard tier — a relaxed seed breaks "+
				"RestoreTemplatesBudget)", m)
		}
	}

	// ---- 2. cmd/tplrelax 不得再写种子文件 -------------------------------
	// 相对路径:测试跑在 db 包目录下,仓库根在上一层。
	toolPath := filepath.Join("..", "cmd", "tplrelax", "main.go")
	toolSrc, err := os.ReadFile(toolPath)
	if err != nil {
		t.Fatalf("read %s: %v", toolPath, err)
	}
	src := string(toolSrc)
	for _, m := range []string{
		"os.WriteFile",
		"json.MarshalIndent",
	} {
		if strings.Contains(src, m) {
			t.Errorf("cmd/tplrelax must not rewrite the seed file "+
				"(found %q) — the seed is the standard-tier definition; "+
				"use the armor tier mechanism instead", m)
		}
	}
}
