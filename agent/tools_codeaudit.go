package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	actool "wsartex/norma/tool"
)

// 源码审计工具（白盒/灰盒）。
//
// 设计原则：不做独立静态分析引擎，而是把源码交给 LLM agent 自己挖——像对 HTTP 目标那样。
// agent 用下面三个只读工具在任务沙箱内的源码里导航（列目录 / 读文件 / 正则检索），
// 自行定位危险汇聚点（sink）、回溯数据流、形成漏洞假设，命中后走现有 report_finding /
// poc_scaffold 管线上报。源码永不执行——这里只有只读文件访问。
//
// 源码落盘位置与任务工作目录对齐：<workRoot>/tasks/<taskID>/shared/code/<来源 slug>/…
// server 侧上传 ZIP / git clone 时写入同一路径（见 server/code_audit.go）。

const (
	codeMaxTreeEntries = 4000     // list_source_tree 单次返回条目上限
	codeMaxReadBytes   = 96 << 10 // read_source 单次返回字节上限（无行区间时）
	codeMaxGrepHits    = 300      // grep_source 命中上限
	codeMaxFileScan    = 2 << 20  // grep/读取时单文件扫描字节上限（跳过超大文件）
)

// codeSkipDir 是检索/列举时默认跳过的噪音目录（仍会在树里显示为目录，但不深入）。
var codeSkipDir = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true,
	"build": true, ".next": true, "out": true, "target": true,
	"__pycache__": true, ".venv": true, "venv": true, ".idea": true,
}

// codeRoot 返回本任务的源码根目录；taskID/workRoot 缺失时返回空串。
func (t *ToolSet) codeRoot() string {
	if t.taskID <= 0 || strings.TrimSpace(t.workRoot) == "" {
		return ""
	}
	return filepath.Join(t.workRoot, "tasks", fmt.Sprint(t.taskID), "shared", "code")
}

// resolveCodePath 把模型给的相对路径安全解析到源码根内，防目录穿越。
func (t *ToolSet) resolveCodePath(rel string) (string, string, error) {
	root := t.codeRoot()
	if root == "" {
		return "", "", fmt.Errorf("当前不在任务上下文，无法访问源码")
	}
	rel = strings.TrimSpace(rel)
	rel = strings.TrimPrefix(rel, "./")
	clean := filepath.Clean("/" + filepath.ToSlash(rel)) // 以 / 锚定后再清理，吃掉 ../
	abs := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	relOut, err := filepath.Rel(root, abs)
	if err != nil || relOut == ".." || strings.HasPrefix(relOut, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("路径越界：%s", rel)
	}
	return abs, filepath.ToSlash(relOut), nil
}

func (t *ToolSet) codeAuditTools() []actool.CoreTool {
	return []actool.CoreTool{t.listSourceTree(), t.readSource(), t.grepSource()}
}

// hasCodeSource 报告本任务是否已附加源码（根目录存在且非空）。
func (t *ToolSet) hasCodeSource() bool {
	root := t.codeRoot()
	if root == "" {
		return false
	}
	ents, err := os.ReadDir(root)
	return err == nil && len(ents) > 0
}

func (t *ToolSet) noSourceResult() actool.Result {
	return actool.Text("本任务尚未附加源码。用户可在「源码审计」页上传 ZIP 或填入 GitHub 地址；附加后再用本工具审计。")
}

func (t *ToolSet) listSourceTree() actool.CoreTool {
	return readTool("list_source_tree",
		"列出本任务已附加源码的目录树（白盒审计用）。先用它摸清代码结构与技术栈，再 read_source 读关键文件、grep_source 搜危险汇聚点。源码只读、绝不执行。",
		obj(map[string]any{
			"subpath":     str("要列举的子目录（相对源码根，默认根）"),
			"max_entries": intp("返回条目上限（默认 2000，最大 4000）"),
		}),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if !t.hasCodeSource() {
				return t.noSourceResult(), nil
			}
			var req struct {
				Subpath    string `json:"subpath"`
				MaxEntries int    `json:"max_entries"`
			}
			_ = json.Unmarshal(in, &req)
			if req.MaxEntries <= 0 || req.MaxEntries > codeMaxTreeEntries {
				req.MaxEntries = 2000
			}
			base, relBase, err := t.resolveCodePath(req.Subpath)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			info, err := os.Stat(base)
			if err != nil {
				return actool.Errorf("路径不存在：" + req.Subpath), nil
			}
			if !info.IsDir() {
				return actool.Errorf("不是目录（读文件请用 read_source）：" + req.Subpath), nil
			}
			var lines []string
			count := 0
			truncated := false
			walkErr := filepath.WalkDir(base, func(p string, d os.DirEntry, werr error) error {
				if werr != nil {
					return nil
				}
				if p == base {
					return nil
				}
				rel, _ := filepath.Rel(base, p)
				rel = filepath.ToSlash(rel)
				name := d.Name()
				if d.IsDir() {
					if codeSkipDir[name] {
						lines = append(lines, rel+"/  (已跳过)")
						count++
						return filepath.SkipDir
					}
					lines = append(lines, rel+"/")
				} else {
					sz := int64(0)
					if fi, e := d.Info(); e == nil {
						sz = fi.Size()
					}
					lines = append(lines, fmt.Sprintf("%s  (%s)", rel, humanBytes(sz)))
				}
				count++
				if count >= req.MaxEntries {
					truncated = true
					return filepath.SkipAll
				}
				return nil
			})
			if walkErr != nil {
				return actool.Errorf("遍历失败：" + walkErr.Error()), nil
			}
			sort.Strings(lines)
			var b strings.Builder
			root := relBase
			if root == "." {
				root = "(源码根)"
			}
			fmt.Fprintf(&b, "目录：%s，共 %d 项%s\n\n", root, count, map[bool]string{true: "（已截断）", false: ""}[truncated])
			b.WriteString(strings.Join(lines, "\n"))
			return actool.Text(b.String()), nil
		})
}

func (t *ToolSet) readSource() actool.CoreTool {
	return readTool("read_source",
		"读取本任务已附加源码中的一个文件（可按行区间）。返回带行号的内容，便于在 report_finding 里精确引用 file:line。源码只读。",
		obj(map[string]any{
			"path":       str("文件路径（相对源码根）"),
			"start_line": intp("起始行（1 基，可选）"),
			"end_line":   intp("结束行（含，可选）"),
		}, "path"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if !t.hasCodeSource() {
				return t.noSourceResult(), nil
			}
			var req struct {
				Path      string `json:"path"`
				StartLine int    `json:"start_line"`
				EndLine   int    `json:"end_line"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.Path) == "" {
				return actool.Errorf("path 不能为空"), nil
			}
			abs, rel, err := t.resolveCodePath(req.Path)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			fi, err := os.Stat(abs)
			if err != nil {
				return actool.Errorf("文件不存在：" + req.Path), nil
			}
			if fi.IsDir() {
				return actool.Errorf("这是目录（列举请用 list_source_tree）：" + req.Path), nil
			}
			if fi.Size() > codeMaxFileScan {
				return actool.Errorf(fmt.Sprintf("文件过大（%s），请用 grep_source 定位后按行区间读", humanBytes(fi.Size()))), nil
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				return actool.Errorf("读取失败：" + err.Error()), nil
			}
			if looksBinary(data) {
				return actool.Errorf("疑似二进制文件，跳过：" + req.Path), nil
			}
			allLines := strings.Split(string(data), "\n")
			start, end := req.StartLine, req.EndLine
			if start <= 0 {
				start = 1
			}
			if end <= 0 || end > len(allLines) {
				end = len(allLines)
			}
			if start > len(allLines) {
				return actool.Errorf(fmt.Sprintf("start_line 超出文件总行数 %d", len(allLines))), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "%s  （行 %d-%d / 共 %d）\n\n", rel, start, end, len(allLines))
			byteBudget := codeMaxReadBytes
			for i := start; i <= end; i++ {
				line := fmt.Sprintf("%6d  %s\n", i, allLines[i-1])
				if byteBudget-len(line) < 0 {
					fmt.Fprintf(&b, "...（已达返回上限，用 start_line/end_line 继续读）\n")
					break
				}
				byteBudget -= len(line)
				b.WriteString(line)
			}
			return actool.Text(b.String()), nil
		})
}

func (t *ToolSet) grepSource() actool.CoreTool {
	return readTool("grep_source",
		"在本任务已附加源码里做正则检索，返回 file:line 命中（白盒审计的主力）。搜危险汇聚点与可控输入，如 eval/exec/system、SQL 拼接、反序列化、file_get_contents/include、Runtime.exec、模板渲染、硬编码密钥等。",
		obj(map[string]any{
			"pattern":     str("正则（Go RE2 语法）"),
			"glob":        str("文件名通配过滤，如 *.php、*.go（可选）"),
			"ignore_case": map[string]any{"type": "boolean", "description": "忽略大小写（默认否）"},
			"max_results": intp("命中上限（默认 150，最大 300）"),
		}, "pattern"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if !t.hasCodeSource() {
				return t.noSourceResult(), nil
			}
			var req struct {
				Pattern    string `json:"pattern"`
				Glob       string `json:"glob"`
				IgnoreCase bool   `json:"ignore_case"`
				MaxResults int    `json:"max_results"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.Pattern) == "" {
				return actool.Errorf("pattern 不能为空"), nil
			}
			if req.MaxResults <= 0 || req.MaxResults > codeMaxGrepHits {
				req.MaxResults = 150
			}
			pat := req.Pattern
			if req.IgnoreCase {
				pat = "(?i)" + pat
			}
			re, err := regexp.Compile(pat)
			if err != nil {
				return actool.Errorf("正则编译失败：" + err.Error()), nil
			}
			root := t.codeRoot()
			var hits []string
			scanned, truncated := 0, false
			_ = filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
				if werr != nil {
					return nil
				}
				if d.IsDir() {
					if p != root && codeSkipDir[d.Name()] {
						return filepath.SkipDir
					}
					return nil
				}
				if req.Glob != "" {
					if ok, _ := filepath.Match(req.Glob, d.Name()); !ok {
						return nil
					}
				}
				fi, e := d.Info()
				if e != nil || fi.Size() > codeMaxFileScan {
					return nil
				}
				data, e := os.ReadFile(p)
				if e != nil || looksBinary(data) {
					return nil
				}
				scanned++
				rel, _ := filepath.Rel(root, p)
				rel = filepath.ToSlash(rel)
				for i, line := range strings.Split(string(data), "\n") {
					if re.MatchString(line) {
						trimmed := strings.TrimSpace(line)
						if len(trimmed) > 240 {
							trimmed = trimmed[:240] + "…"
						}
						hits = append(hits, fmt.Sprintf("%s:%d: %s", rel, i+1, trimmed))
						if len(hits) >= req.MaxResults {
							truncated = true
							return filepath.SkipAll
						}
					}
				}
				return nil
			})
			if len(hits) == 0 {
				return actool.Text(fmt.Sprintf("无命中（已扫描 %d 个文件）。", scanned)), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "命中 %d 处%s（扫描 %d 文件）：\n\n", len(hits), map[bool]string{true: "（已截断，缩小范围或加 glob）", false: ""}[truncated], scanned)
			b.WriteString(strings.Join(hits, "\n"))
			return actool.Text(b.String()), nil
		})
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%dB", n)
	}
}

// looksBinary 粗判二进制：前 8KB 含 NUL 字节即视为二进制。
func looksBinary(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	for i := 0; i < n; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}
