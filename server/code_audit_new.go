package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"wsartex/db"
)

// 源码审计「直接新建」入口：不挂已有任务，仅凭 ZIP / GitHub 源码自动建一个白盒审计
// 任务，摸清技术栈后写入任务名与战略提示，再唤醒 agent 自主挖洞。
//
//	POST /api/code-audit/new/zip      multipart 字段 file，建任务并附加 ZIP 源码
//	POST /api/code-audit/new/github   JSON {url,ref,token}，建任务并 clone 附加源码
//
// 复用 code_audit.go 的 unzipSafe / flattenSingleTop / dirStats / codeDir /
// seedCodeAuditHint / AddCodeSource；源码只读、绝不执行。

// stackProfile 是对一份源码技术栈的轻量画像：用于生成任务名与审计侧重。
type stackProfile struct {
	Label string // 人类可读技术栈标签，如 "PHP / MySQL"
	Focus string // 该栈下优先排查的危险汇聚点，拼进战略提示
}

// langFocus 按语言给出优先排查方向。
var langFocus = map[string]struct {
	name  string
	focus string
}{
	".php":  {"PHP", "命令执行(system/exec/`反引号`)、SQL 拼接、反序列化(unserialize)、文件包含(include/require)、任意文件上传/读写、SSRF、变量覆盖(extract)"},
	".jsp":  {"Java(JSP)", "表达式注入、反序列化、JNDI/Log4j、SQL 拼接、任意文件读写、命令执行(Runtime.exec)"},
	".java": {"Java", "反序列化、JNDI 注入、SpEL/OGNL、SQL 拼接(MyBatis ${}）、SSRF、命令执行(Runtime.exec/ProcessBuilder)"},
	".py":   {"Python", "命令执行(os.system/subprocess shell=True)、反序列化(pickle/yaml.load)、SSTI(Jinja)、SQL 拼接、路径穿越、SSRF"},
	".js":   {"JavaScript/Node", "命令执行(child_process)、原型链污染、SSRF、NoSQL 注入、路径穿越、反序列化、eval/vm"},
	".ts":   {"TypeScript/Node", "命令执行(child_process)、原型链污染、SSRF、NoSQL 注入、路径穿越、eval"},
	".go":   {"Go", "命令执行(os/exec)、SQL 拼接、SSRF、路径穿越、模板注入(text/template)、反序列化"},
	".rb":   {"Ruby", "命令执行(system/`反引号`/eval)、反序列化(Marshal/YAML)、SQL 拼接、SSTI(ERB)、路径穿越"},
	".cs":   {"C#/.NET", "反序列化(BinaryFormatter)、SQL 拼接、命令执行、路径穿越、SSRF、XXE"},
	".asp":  {"ASP", "SQL 拼接、命令执行、任意文件读写、包含"},
}

// detectStack 走查源码目录，按扩展名投票得出技术栈画像与审计侧重。
func detectStack(root string) stackProfile {
	counts := map[string]int{}
	hasSQL := false
	frameworks := map[string]bool{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		base := strings.ToLower(d.Name())
		if d.IsDir() {
			// 常见无需深入的目录，略过但不中断。
			if base == ".git" || base == "node_modules" || base == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(base))
		if _, ok := langFocus[ext]; ok {
			counts[ext]++
		}
		switch {
		case ext == ".sql":
			hasSQL = true
		case base == "composer.json":
			frameworks["PHP"] = true
		case base == "pom.xml" || base == "build.gradle":
			frameworks["Java"] = true
		case base == "requirements.txt" || base == "pyproject.toml":
			frameworks["Python"] = true
		case base == "package.json":
			frameworks["Node"] = true
		case base == "go.mod":
			frameworks["Go"] = true
		case base == "gemfile":
			frameworks["Ruby"] = true
		}
		return nil
	})
	if len(counts) == 0 {
		focus := "注入、命令执行、反序列化、路径穿越、权限绕过、硬编码密钥等常见可利用缺陷"
		if hasSQL {
			focus = "SQL 注入、" + focus
		}
		return stackProfile{Label: "未知", Focus: focus}
	}
	// 取出现最多的前两种语言。
	type kv struct {
		ext string
		n   int
	}
	var arr []kv
	for e, n := range counts {
		arr = append(arr, kv{e, n})
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].n != arr[j].n {
			return arr[i].n > arr[j].n
		}
		return arr[i].ext < arr[j].ext
	})
	var labels, focuses []string
	seen := map[string]bool{}
	for i, it := range arr {
		if i >= 2 {
			break
		}
		lf := langFocus[it.ext]
		if !seen[lf.name] {
			labels = append(labels, lf.name)
			focuses = append(focuses, lf.focus)
			seen[lf.name] = true
		}
	}
	label := strings.Join(labels, " / ")
	if hasSQL && !strings.Contains(strings.ToLower(label), "sql") {
		label += " + SQL"
	}
	return stackProfile{Label: label, Focus: strings.Join(focuses, "；")}
}

// finalizeNewAudit 在源码落盘完成后：登记源码、按栈重命名任务、挂战略提示并唤醒 agent。
func (s *Server) finalizeNewAudit(w http.ResponseWriter, t *Task, kind, name, origin, slug, dest string) {
	n, sz := dirStats(dest)
	prof := detectStack(dest)
	note := ""
	if n > maxCodeFiles || sz > maxCodeTotalSize {
		note = "源码较大，审计时建议按模块用 grep_source 定位后再精读"
	}
	cid, err := s.m.pg.AddCodeSource(&db.CodeSource{
		TaskID: t.ID, Kind: kind, Name: name, Origin: origin, Slug: slug,
		FileCount: n, ByteSize: sz, Status: "ready", Note: note,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 用识别出的技术栈重命名任务，便于在列表里一眼认出。
	newName := fmt.Sprintf("白盒审计: %s (%s)", name, prof.Label)
	_, _ = s.m.UpdateTaskMetadata(t.ID, db.TaskPatch{Name: &newName})
	// 战略提示带上栈侧重，agent 据此优先排查。
	s.seedCodeAuditHintStack(t, name, kind, prof)
	writeJSON(w, 200, map[string]any{
		"ok": true, "task_id": t.ID, "source_id": cid,
		"stack": prof.Label, "file_count": n, "byte_size": sz, "note": note,
	})
}

// seedCodeAuditHintStack 与 seedCodeAuditHint 同义，但带技术栈侧重。
func (s *Server) seedCodeAuditHintStack(t *Task, name, kind string, prof stackProfile) {
	if t == nil || t.Store == nil {
		return
	}
	text := fmt.Sprintf("已附加源码《%s》（%s，技术栈 %s，白盒审计）。请用 list_source_tree 摸清结构、grep_source 搜危险汇聚点（优先：%s）、read_source 回溯可控输入到 sink，形成漏洞假设；命中后 report_finding 并用 poc_scaffold 产出可复现验证。源码只读、绝不执行；如目标站点在线，优先把静态命中的路由/参数接到动态验证做灰盒实打。",
		name, kind, prof.Label, prof.Focus)
	if _, err := t.Store.AddNode(db.KindHint, map[string]any{"text": text}, 0, "active", "human", nil); err != nil {
		return
	}
	if s.engine != nil {
		s.engine.Resume(t)
	}
}

func (s *Server) codeAuditNewZip(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCodeZipUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "解析上传失败或超出大小限制: "+err.Error())
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		writeErr(w, 400, "缺少上传文件(表单字段 file)")
		return
	}
	hdr := files[0]
	origName := filepath.Base(hdr.Filename)
	name := strings.TrimSuffix(origName, filepath.Ext(origName))

	t, err := s.m.CreateTask(fmt.Sprintf("源码白盒审计：%s", name), "对上传源码做白盒审计，自主挖掘可利用漏洞并产出 PoC", nil, 0, 0)
	if err != nil {
		writeErr(w, 500, "建任务失败: "+err.Error())
		return
	}
	slug := codeSlug(name)
	dest := s.codeDir(t.ID, slug)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		writeErr(w, 500, "建目录失败: "+err.Error())
		return
	}
	f, err := hdr.Open()
	if err != nil {
		writeErr(w, 500, "打开上传失败: "+err.Error())
		return
	}
	defer f.Close()
	tmpZip := dest + ".zip"
	out, err := os.Create(tmpZip)
	if err != nil {
		writeErr(w, 500, "暂存失败: "+err.Error())
		return
	}
	if _, err := io.Copy(out, f); err != nil {
		out.Close()
		writeErr(w, 500, "写入失败: "+err.Error())
		return
	}
	out.Close()
	defer os.Remove(tmpZip)
	if err := unzipSafe(tmpZip, dest); err != nil {
		_ = os.RemoveAll(dest)
		writeErr(w, 400, "解包失败: "+err.Error())
		return
	}
	flattenSingleTop(dest)
	s.finalizeNewAudit(w, t, "zip", name, origName, slug, dest)
}

func (s *Server) codeAuditNewGithub(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL, Ref, Token string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "请求格式错误")
		return
	}
	url := strings.TrimSpace(req.URL)
	if !githubURLRe.MatchString(url) {
		writeErr(w, 400, "无效的仓库地址（需 https:// 开头的 git 仓库 URL）")
		return
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(url, "/")), ".git")

	t, err := s.m.CreateTask(fmt.Sprintf("源码白盒审计：%s", name), "对该仓库做白盒审计，自主挖掘可利用漏洞并产出 PoC", nil, 0, 0)
	if err != nil {
		writeErr(w, 500, "建任务失败: "+err.Error())
		return
	}
	slug := codeSlug(name)
	dest := s.codeDir(t.ID, slug)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		writeErr(w, 500, "建目录失败: "+err.Error())
		return
	}
	cloneURL := url
	if tok := strings.TrimSpace(req.Token); tok != "" {
		cloneURL = strings.Replace(url, "https://", "https://x-access-token:"+tok+"@", 1)
	}
	ctx, cancel := context.WithTimeout(r.Context(), cloneTimeout)
	defer cancel()
	args := []string{"clone", "--depth=1", "--single-branch"}
	if ref := strings.TrimSpace(req.Ref); ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, cloneURL, dest)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/true", "GCM_INTERACTIVE=never")
	combined, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(dest)
		msg := sanitizeGitErr(string(combined), req.Token)
		if ctx.Err() == context.DeadlineExceeded {
			msg = "clone 超时（仓库过大或网络受限）"
		}
		writeErr(w, 400, "clone 失败: "+msg)
		return
	}
	_ = os.RemoveAll(filepath.Join(dest, ".git"))
	s.finalizeNewAudit(w, t, "github", name, url, slug, dest)
}
