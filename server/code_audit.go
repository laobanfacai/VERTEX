package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wsartex/db"
)

// 源码审计（白盒）入口：把源码交给 LLM agent 自己挖，不做独立静态分析引擎。
//
//	POST   /api/tasks/{id}/code-source/zip      上传 ZIP 源码包（multipart 字段 file）
//	POST   /api/tasks/{id}/code-source/github   clone GitHub 仓库（JSON {url,ref,token}）
//	GET    /api/tasks/{id}/code-source          列出本任务已附加的源码
//	DELETE /api/code-source/{sid}               删除一份源码（含落盘文件）
//
// 源码落盘：<workDir>/tasks/<taskID>/shared/code/<slug>/…，与 agent 的 read_source /
// grep_source / list_source_tree 读取路径一致。源码永不执行——zip 仅解包、git 仅 clone。

const (
	maxCodeZipUpload = 256 << 20 // 单个 ZIP 上传上限
	maxCodeTotalSize = 400 << 20 // 解包/clone 后总字节软上限（超出仍接受，仅在 note 标注）
	maxCodeFiles     = 20000     // 文件数软上限
	maxCodePerFile   = 16 << 20  // 解包单文件上限（更大的跳过，避免 zip 炸弹）
	cloneTimeout     = 180 * time.Second
)

var slugClean = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
var githubURLRe = regexp.MustCompile(`^https://[A-Za-z0-9.-]+/[A-Za-z0-9._/-]+?(?:\.git)?$`)

func codeSlug(name string) string {
	s := slugClean.ReplaceAllString(strings.TrimSpace(name), "-")
	s = strings.Trim(s, "-._")
	if len(s) > 48 {
		s = s[:48]
	}
	if s == "" {
		s = "src"
	}
	return fmt.Sprintf("%s-%d", s, time.Now().UnixNano()%1000000)
}

func (s *Server) codeDir(taskID, slug string) string {
	return filepath.Join(s.m.dir, "tasks", taskID, "shared", "code", slug)
}

// dirStats 统计目录内文件数与总字节。
func dirStats(root string) (int, int64) {
	var n int
	var sz int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			n++
			sz += fi.Size()
		}
		return nil
	})
	return n, sz
}

// seedCodeAuditHint 给任务挂一条战略提示，并唤醒 planner 去审计源码。
func (s *Server) seedCodeAuditHint(t *Task, name, kind string) {
	if t == nil || t.Store == nil {
		return
	}
	text := fmt.Sprintf("已附加源码《%s》（%s，白盒审计）。请用 list_source_tree 摸清结构、grep_source 搜危险汇聚点（eval/exec/system、SQL 拼接、反序列化、include/文件读写、模板渲染、硬编码密钥等）、read_source 回溯可控输入到 sink，形成漏洞假设；命中后 report_finding 并用 poc_scaffold 产出可复现验证。源码只读、绝不执行；如目标站点在线，优先把静态命中的路由/参数接到动态验证做灰盒实打。", name, kind)
	if _, err := t.Store.AddNode(db.KindHint, map[string]any{"text": text}, 0, "active", "human", nil); err != nil {
		return
	}
	if s.engine != nil {
		s.engine.Resume(t)
	}
}

func (s *Server) codeSourceZip(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.m.Task(id)
	if !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	if !s.engine.beginTaskOperation(id) {
		writeErr(w, http.StatusConflict, "任务正在删除，无法上传源码")
		return
	}
	defer s.engine.decInflight(id)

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
	slug := codeSlug(name)
	dest := s.codeDir(id, slug)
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
	// 落盘到临时 zip 再解包（zip.Reader 需要 ReaderAt）。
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
	// 若压缩包只有一个顶层目录，提升其内容到 slug 根（去掉多余嵌套）。
	flattenSingleTop(dest)

	n, sz := dirStats(dest)
	note := ""
	if n > maxCodeFiles || sz > maxCodeTotalSize {
		note = "源码较大，审计时建议按模块用 grep_source 定位后再精读"
	}
	cid, err := s.m.pg.AddCodeSource(&db.CodeSource{
		TaskID: id, Kind: "zip", Name: name, Origin: origName, Slug: slug,
		FileCount: n, ByteSize: sz, Status: "ready", Note: note,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.seedCodeAuditHint(t, name, "ZIP")
	writeJSON(w, 200, map[string]any{"ok": true, "id": cid, "file_count": n, "byte_size": sz, "note": note})
}

func (s *Server) codeSourceGithub(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.m.Task(id)
	if !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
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
	if !s.engine.beginTaskOperation(id) {
		writeErr(w, http.StatusConflict, "任务正在删除，无法附加源码")
		return
	}
	defer s.engine.decInflight(id)

	// 仓库名作为展示名。
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(url, "/")), ".git")
	slug := codeSlug(name)
	dest := s.codeDir(id, slug)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		writeErr(w, 500, "建目录失败: "+err.Error())
		return
	}

	// 私有仓库可选 token：注入到 clone URL，绝不写回 origin/落盘。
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
	// 禁交互提示；不执行仓库任何钩子（clone 本身不跑仓库代码，但仍收紧环境）。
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
	// 去掉 .git 元数据目录，减小体积、避免泄漏凭据缓存。
	_ = os.RemoveAll(filepath.Join(dest, ".git"))

	n, sz := dirStats(dest)
	note := ""
	if n > maxCodeFiles || sz > maxCodeTotalSize {
		note = "仓库较大，审计时建议按模块用 grep_source 定位后再精读"
	}
	cid, err := s.m.pg.AddCodeSource(&db.CodeSource{
		TaskID: id, Kind: "github", Name: name, Origin: url, Slug: slug,
		FileCount: n, ByteSize: sz, Status: "ready", Note: note,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.seedCodeAuditHint(t, name, "GitHub")
	writeJSON(w, 200, map[string]any{"ok": true, "id": cid, "file_count": n, "byte_size": sz, "note": note})
}

func (s *Server) codeSourceList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "任务不存在")
		return
	}
	items, err := s.m.pg.ListCodeSources(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) codeSourceDelete(w http.ResponseWriter, r *http.Request) {
	sid, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if err != nil {
		writeErr(w, 400, "无效 id")
		return
	}
	c, err := s.m.pg.GetCodeSource(sid)
	if err != nil || c == nil {
		writeErr(w, 404, "源码不存在")
		return
	}
	if c.TaskID != "" && c.Slug != "" {
		_ = os.RemoveAll(s.codeDir(c.TaskID, c.Slug))
	}
	if err := s.m.pg.DeleteCodeSource(sid); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// unzipSafe 解包 zip 到 dest，严格防 zip-slip（路径穿越），并对单文件/总量设上限。
func unzipSafe(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	var total int64
	for _, zf := range zr.File {
		name := zf.Name
		if strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
			continue // 跳过可疑路径
		}
		target := filepath.Join(destAbs, filepath.FromSlash(name))
		rel, err := filepath.Rel(destAbs, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue // zip-slip 防护
		}
		if zf.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		if zf.UncompressedSize64 > maxCodePerFile {
			continue // 跳过超大单文件
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		written, err := io.CopyN(out, rc, maxCodePerFile)
		out.Close()
		rc.Close()
		if err != nil && err != io.EOF {
			return err
		}
		total += written
		if total > maxCodeTotalSize*2 {
			return fmt.Errorf("解包总量超过硬上限，疑似 zip 炸弹")
		}
	}
	return nil
}

// flattenSingleTop 若 dest 下只有一个顶层目录，则把其内容上移到 dest。
func flattenSingleTop(dest string) {
	ents, err := os.ReadDir(dest)
	if err != nil || len(ents) != 1 || !ents[0].IsDir() {
		return
	}
	top := filepath.Join(dest, ents[0].Name())
	inner, err := os.ReadDir(top)
	if err != nil {
		return
	}
	for _, e := range inner {
		_ = os.Rename(filepath.Join(top, e.Name()), filepath.Join(dest, e.Name()))
	}
	_ = os.Remove(top)
}

// sanitizeGitErr 从 git 报错里抹掉可能出现的 token。
func sanitizeGitErr(msg, token string) string {
	msg = strings.TrimSpace(msg)
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "***")
	}
	msg = regexp.MustCompile(`x-access-token:[^@]+@`).ReplaceAllString(msg, "x-access-token:***@")
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	return msg
}
