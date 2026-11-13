package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	actool "wsartex/norma/tool"
)

// sharedTaskDir is the task-level area visible to every intent in this task.
func (t *ToolSet) sharedTaskDir() string {
	if t.workRoot == "" || t.taskID <= 0 {
		return ""
	}
	dir := filepath.Join(t.workRoot, "tasks", fmt.Sprint(t.taskID), "shared")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ""
	}
	return dir
}

func sanitizeScriptName(name string) string {
	name = strings.TrimSpace(name)
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return -1
	}, name)
	if clean == "" || clean == "." || clean == ".." || len(clean) > 120 {
		return ""
	}
	return clean
}

func (t *ToolSet) saveScript() actool.CoreTool {
	return writeTool("save_script", "把脚本保存到当前任务共享目录，供后续意图复用。文件只能写入本任务目录；脚本内容会落盘，避免硬编码凭据。脚本执行仍需通过 Bash 工具，并接受其现有审查。",
		obj(map[string]any{
			"name":    str("文件名，仅允许字母、数字、-、_、.；无扩展名按 lang 补齐"),
			"content": str("脚本正文，最多 256 KiB"),
			"lang":    str("bash 或 python，默认 bash"),
		}, "name", "content"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Name    string `json:"name"`
				Content string `json:"content"`
				Lang    string `json:"lang"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			name := sanitizeScriptName(a.Name)
			if name == "" {
				return actool.Errorf("name 非法：只允许字母、数字、-、_、.，且不能包含路径分隔符"), nil
			}
			if strings.TrimSpace(a.Content) == "" || len(a.Content) > 256<<10 {
				return actool.Errorf("content 不能为空且不能超过 256 KiB"), nil
			}
			lang := strings.ToLower(strings.TrimSpace(a.Lang))
			ext := strings.ToLower(filepath.Ext(name))
			prefix := "#!/usr/bin/env bash\nset -uo pipefail\n"
			if lang == "python" || lang == "py" {
				if ext == "" {
					name += ".py"
				}
				prefix = "#!/usr/bin/env python3\n"
			} else if lang == "" || lang == "bash" || lang == "sh" {
				if ext == "" {
					name += ".sh"
				}
			} else {
				return actool.Errorf("lang 仅支持 bash 或 python"), nil
			}
			if !strings.HasPrefix(a.Content, "#!") {
				a.Content = prefix + a.Content
			}
			dir := t.sharedTaskDir()
			if dir == "" {
				return actool.Errorf("任务共享目录不可用：缺少任务工作目录"), nil
			}
			path := filepath.Join(dir, "scripts", name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return actool.Errorf("创建脚本目录失败: " + err.Error()), nil
			}
			if err := os.WriteFile(path, []byte(a.Content), 0600); err != nil {
				return actool.Errorf("写入脚本失败: " + err.Error()), nil
			}
			return jsonResult(map[string]any{"path": path, "name": name, "note": "脚本已保存在任务共享目录；执行请使用 run_script 生成 Bash 命令。"})
		})
}

func (t *ToolSet) runScript() actool.CoreTool {
	return readTool("run_script", "为任务共享脚本生成 Bash 执行命令，不会由本工具直接执行。只允许运行当前任务 shared/scripts 下的普通文件；最终执行会经过 Bash 的审查和审计。",
		obj(map[string]any{
			"path":    str("save_script 返回的路径，或 shared/scripts 下的文件名"),
			"args":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "脚本参数"},
			"timeout": intp("超时秒数，默认 120，最大 1800"),
		}, "path"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Path    string   `json:"path"`
				Args    []string `json:"args"`
				Timeout int      `json:"timeout"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			dir := t.sharedTaskDir()
			if dir == "" {
				return actool.Errorf("任务共享目录不可用：缺少任务工作目录"), nil
			}
			p := strings.TrimSpace(a.Path)
			if p == "" {
				return actool.Errorf("path 必填"), nil
			}
			root := filepath.Join(dir, "scripts")
			if !filepath.IsAbs(p) {
				name := sanitizeScriptName(p)
				if name == "" {
					return actool.Errorf("脚本名包含非法字符"), nil
				}
				p = filepath.Join(root, name)
			}
			abs, err := filepath.Abs(p)
			if err != nil {
				return actool.Errorf("路径解析失败"), nil
			}
			absRoot, err := filepath.Abs(root)
			if err != nil {
				return actool.Errorf("脚本目录解析失败"), nil
			}
			rel, err := filepath.Rel(absRoot, abs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return actool.Errorf("只允许执行当前任务 shared/scripts 下的脚本"), nil
			}
			info, err := os.Stat(abs)
			if err != nil || !info.Mode().IsRegular() {
				return actool.Errorf("脚本不存在或不是普通文件"), nil
			}
			resolved, err := filepath.EvalSymlinks(abs)
			if err != nil {
				return actool.Errorf("脚本实际路径无法解析"), nil
			}
			resolvedRoot, err := filepath.EvalSymlinks(absRoot)
			if err != nil {
				return actool.Errorf("任务脚本目录无法解析"), nil
			}
			resolvedRel, err := filepath.Rel(resolvedRoot, resolved)
			if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) || filepath.IsAbs(resolvedRel) {
				return actool.Errorf("脚本符号链接不能指向任务目录之外"), nil
			}
			timeout := a.Timeout
			if timeout <= 0 {
				timeout = 120
			}
			if timeout > 1800 {
				timeout = 1800
			}
			q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
			parts := []string{"timeout", fmt.Sprint(timeout), "bash", q(abs)}
			for _, arg := range a.Args {
				parts = append(parts, q(arg))
			}
			return jsonResult(map[string]any{"run_with_bash": strings.Join(parts, " "), "timeout_sec": timeout, "note": "本工具只生成命令，不会自行执行。"})
		})
}
