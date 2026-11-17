package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"wsartex/db"
)

const maxTaskArtifactFileBytes = int64(50 << 20)

var taskArtifactHostPattern = regexp.MustCompile(`(?i)(?:https?://)?([a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+)(?::\d+)?`)

func safeArtifactKind(kind, name string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" || kind == "auto" {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp":
			return "image", nil
		case ".html", ".htm":
			return "html", nil
		case ".log", ".txt", ".out":
			return "log", nil
		default:
			return "data", nil
		}
	}
	switch kind {
	case "image", "data", "log", "html":
		return kind, nil
	default:
		return "", errors.New("kind 仅支持 image/data/log/html/auto")
	}
}

func cleanArtifactName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	if name == "" || name == "." || name == string(filepath.Separator) || len(name) > 240 {
		return "", errors.New("附件名称无效或超过 240 字节")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("附件名称不能包含控制字符")
		}
	}
	return name, nil
}

func resolveRunArtifact(runDir, relPath string) (string, error) {
	if strings.TrimSpace(runDir) == "" || strings.TrimSpace(relPath) == "" {
		return "", errors.New("run_dir 与 path 必填")
	}
	if filepath.IsAbs(relPath) || strings.ContainsRune(relPath, 0) {
		return "", errors.New("path 必须是工作目录内的相对路径")
	}
	clean := filepath.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path 不能离开工作目录")
	}
	root, err := filepath.EvalSymlinks(runDir)
	if err != nil {
		return "", fmt.Errorf("工作目录不可用: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(root, clean)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("附件文件不可用: %w", err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path 不能通过符号链接离开工作目录")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("只允许登记普通文件")
	}
	if info.Size() > maxTaskArtifactFileBytes {
		return "", errors.New("单个附件不能超过 50 MiB")
	}
	return resolved, nil
}

// RecordArtifact copies a regular file from the current run directory into the
// durable task store, hashes it, checks task/finding ownership, and enforces quotas.
func (s *Store) RecordArtifact(ctx context.Context, taskID, findingID int64, runDir, relPath, name, kind, sourceURL, note string) (*db.TaskArtifact, error) {
	if s == nil || s.DB == nil || strings.TrimSpace(s.Dir) == "" {
		return nil, errors.New("任务附件存储不可用")
	}
	if taskID <= 0 {
		return nil, errors.New("任务上下文缺失")
	}
	source, err := resolveRunArtifact(runDir, relPath)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = filepath.Base(relPath)
	}
	name, err = cleanArtifactName(name)
	if err != nil {
		return nil, err
	}
	kind, err = safeArtifactKind(kind, name)
	if err != nil {
		return nil, err
	}
	if len(sourceURL) > 2048 || len(note) > 8000 {
		return nil, errors.New("source_url 最长 2048 字符，note 最长 8000 字符")
	}
	var finding *int64
	if findingID > 0 {
		finding = &findingID
	}
	in, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxTaskArtifactFileBytes {
		return nil, errors.New("附件类型或大小不符合限制")
	}
	taskDir := filepath.Join(s.Dir, "task-artifacts", fmt.Sprint(taskID))
	if err := os.MkdirAll(taskDir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(taskDir, "artifact-")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	persisted := false
	defer func() {
		if !persisted {
			_ = os.Remove(tmpName)
		}
	}()
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(in, maxTaskArtifactFileBytes+1))
	if copyErr != nil {
		tmp.Close()
		return nil, copyErr
	}
	if n != info.Size() || n > maxTaskArtifactFileBytes {
		tmp.Close()
		return nil, errors.New("附件读取不完整或超过 50 MiB")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	mediaType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if mediaType == "" {
		f, err := os.Open(tmpName)
		if err == nil {
			sample := make([]byte, 512)
			n, _ := f.Read(sample)
			f.Close()
			mediaType = http.DetectContentType(sample[:n])
		}
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	storageName := filepath.Base(tmpName)
	item := db.TaskArtifact{TaskID: taskID, FindingID: finding, Name: name, Kind: kind, MediaType: mediaType, SizeBytes: n, SHA256: sum, SourceURL: strings.TrimSpace(sourceURL), Note: strings.TrimSpace(note)}
	key := filepath.ToSlash(filepath.Join(fmt.Sprint(taskID), storageName))
	rec, evicted, err := s.DB.CreateTaskArtifact(ctx, item, key)
	if err != nil {
		return nil, err
	}
	persisted = true
	// Remove the backing files of any artifacts evicted to make room. The DB rows
	// are already gone; a leftover file here only wastes disk, so best-effort
	// cleanup is enough and a stray error must not fail the successful insert.
	for _, evKey := range evicted {
		s.removeArtifactFile(evKey)
	}
	// A unique exact-host match can attach data/log artifacts as soon as they are
	// recorded. Ambiguous or missing matches stay task-scoped for manual review.
	_, _ = s.AutoBindTaskArtifacts(ctx, taskID)
	return rec, nil
}

func (s *Store) AutoBindTaskArtifacts(ctx context.Context, taskID int64) (int, error) {
	artifacts, err := s.ListTaskArtifacts(ctx, taskID, 0)
	if err != nil {
		return 0, err
	}
	findings, err := s.DB.ListFindingsForExport(db.FindingFilter{TaskID: fmt.Sprint(taskID)}, nil)
	if err != nil {
		return 0, err
	}
	findingHosts := make(map[int64]map[string]bool, len(findings))
	for _, finding := range findings {
		if finding != nil {
			findingHosts[finding.ID] = artifactHostSet(finding.Name + "\n" + finding.Summary + "\n" + finding.Evidence)
		}
	}
	bound := 0
	for _, artifact := range artifacts {
		if artifact.FindingID != nil || (artifact.Kind != "data" && artifact.Kind != "log") {
			continue
		}
		hosts := artifactHostSet(artifact.Name + "\n" + artifact.Note + "\n" + artifact.SourceURL)
		var match int64
		matches := 0
		for findingID, knownHosts := range findingHosts {
			for host := range hosts {
				if knownHosts[host] {
					match = findingID
					matches++
					break
				}
			}
		}
		if matches != 1 {
			continue
		}
		updated, err := s.DB.BindTaskArtifactFinding(ctx, taskID, artifact.ID, match)
		if err != nil {
			return bound, err
		}
		if updated {
			bound++
		}
	}
	return bound, nil
}

func artifactHostSet(text string) map[string]bool {
	hosts := make(map[string]bool)
	for _, match := range taskArtifactHostPattern.FindAllStringSubmatch(text, 24) {
		if len(match) > 1 {
			host := strings.ToLower(strings.TrimSuffix(match[1], "."))
			if strings.Contains(host, ".") {
				hosts[host] = true
			}
		}
	}
	return hosts
}

func (s *Store) ListTaskArtifacts(ctx context.Context, taskID, findingID int64) ([]db.TaskArtifact, error) {
	if s == nil || s.DB == nil {
		return nil, errors.New("任务附件存储不可用")
	}
	return s.DB.ListTaskArtifacts(ctx, taskID, findingID)
}

func (s *Store) OpenTaskArtifact(ctx context.Context, id int64) (*os.File, *db.TaskArtifact, error) {
	if s == nil || s.DB == nil {
		return nil, nil, errors.New("任务附件存储不可用")
	}
	item, key, err := s.DB.GetTaskArtifact(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if filepath.IsAbs(key) || strings.ContainsRune(key, 0) {
		return nil, nil, errors.New("附件路径记录无效")
	}
	clean := filepath.Clean(filepath.FromSlash(key))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, nil, errors.New("附件路径记录无效")
	}
	parts := strings.Split(clean, string(filepath.Separator))
	if len(parts) != 2 || parts[0] != fmt.Sprint(item.TaskID) {
		return nil, nil, errors.New("附件路径与任务记录不一致")
	}
	root := filepath.Join(s.Dir, "task-artifacts")
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	path, err := filepath.Abs(filepath.Join(rootAbs, clean))
	if err != nil {
		return nil, nil, err
	}
	rel, err := filepath.Rel(rootAbs, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, nil, errors.New("附件路径记录越界")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, nil, err
	}
	resolvedAbs, err := filepath.Abs(resolved)
	if err != nil {
		return nil, nil, err
	}
	rel, err = filepath.Rel(rootAbs, resolvedAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, nil, errors.New("附件符号链接越界")
	}
	f, err := os.Open(resolvedAbs)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != item.SizeBytes {
		f.Close()
		return nil, nil, errors.New("附件文件校验失败")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		f.Close()
		return nil, nil, err
	}
	if hex.EncodeToString(h.Sum(nil)) != item.SHA256 {
		f.Close()
		return nil, nil, errors.New("附件哈希校验失败")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, item, nil
}

// removeArtifactFile deletes the backing file for a storage key (the
// "<taskID>/<name>" form stored on each row), best-effort. It re-validates
// containment under the task-artifacts root so a malformed key can never remove
// a file outside the store. Used when CreateTaskArtifact evicts oldest rows to
// make room: the DB row is already gone, so a failure here only leaves an
// orphan file and must not propagate.
func (s *Store) removeArtifactFile(storageKey string) {
	if s == nil || strings.TrimSpace(s.Dir) == "" || strings.TrimSpace(storageKey) == "" {
		return
	}
	if filepath.IsAbs(storageKey) || strings.ContainsRune(storageKey, 0) {
		return
	}
	clean := filepath.Clean(filepath.FromSlash(storageKey))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return
	}
	if len(strings.Split(clean, string(filepath.Separator))) != 2 {
		return
	}
	root := filepath.Join(s.Dir, "task-artifacts")
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return
	}
	path, err := filepath.Abs(filepath.Join(rootAbs, clean))
	if err != nil {
		return
	}
	rel, err := filepath.Rel(rootAbs, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		// Leave a diagnosable trail but never fail the insert that triggered it.
		fmt.Printf("[evidence] 淘汰旧证据附件文件失败 key=%s: %v\n", storageKey, err)
	}
}

func (s *Store) DeleteTaskArtifact(ctx context.Context, id int64) error {
	f, item, err := s.OpenTaskArtifact(ctx, id)
	if err != nil {
		return err
	}
	path := f.Name() // OpenTaskArtifact already checked symlink containment and the stored hash.
	_ = f.Close()
	taskID, key, err := s.DB.DeleteTaskArtifact(ctx, id)
	if err != nil {
		return err
	}
	if taskID != item.TaskID || !strings.HasPrefix(filepath.ToSlash(key), fmt.Sprintf("%d/", item.TaskID)) {
		return errors.New("附件记录在删除期间发生变化")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
