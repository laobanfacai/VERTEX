package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"wsartex/db"
)

// 配置同步：把平台配置（settings + LLM/Agent/MCP/工具/订阅/通知/拦截/RBAC 等表）
// 整体加密后推送到一个「单文件 PHP」远端（sync.php，直连 .php 无需伪静态），也能从
// 远端拉回导入，方便迁移机子环境而不丢配置。
//
// 传输做了三件事以满足「增量 / 异步 / 友好进度」：
//   - 增量：对明文分片（256KB），每片用「确定性 nonce」AES-256-GCM 封装
//     （nonce = HMAC(key, sha256(明文片))[:12]）。同一片明文恒产出同一密文对象，
//     其 sha256 作为远端内容寻址键；推送前先 have 比对，只上传远端缺失的片。
//   - 异步：推送/拉取都在 goroutine 里跑，前端轮询 /progress 看阶段、字节、速度。
//   - 友好进度：job 里记录 done/total、skipped（增量跳过的片）、bytes、speed_bps。
//
// 密钥：key = PBKDF2-SHA256(passphrase, salt, 200000, 32)。salt 随清单一起存，
// 拉取时用清单里的 salt + 用户口令解密，故换机只需在新机填同一口令即可恢复。

const (
	kCfgEnabled  = "cfgsync_enabled"
	kCfgEndpoint = "cfgsync_endpoint"
	kCfgToken    = "cfgsync_token"
	kCfgPass     = "cfgsync_passphrase"
	kCfgSalt     = "cfgsync_salt"
	kCfgSlot     = "cfgsync_slot"
	kCfgAuto     = "cfgsync_auto"
	kCfgInclKnow = "cfgsync_include_knowledge"
	kCfgInclVuln = "cfgsync_include_vuln"
	kCfgInclRun  = "cfgsync_include_runtime"
	kCfgLastPush = "cfgsync_last_push"
	kCfgLastPull = "cfgsync_last_pull"
	kCfgLastHash = "cfgsync_last_hash"
	kCfgLastSize = "cfgsync_last_size"
)

// cfgLocalTTL 是本机 bundle 大小/哈希缓存的有效期。状态接口（每次打开设置页都会调）
// 若在有效期内直接返回缓存，过期则后台异步重算并先返回上次已知值，避免同步构建
// 千兆级 bundle 把 /status 卡住 20–30s（vuln_cves 很大时）。
const cfgLocalTTL = 90 * time.Second

// cfgLocalSnapshot 返回本机配置 bundle 的明文字节数与哈希，优先用内存缓存，其次用
// 上次持久化的值；任一来源过期都会触发一次后台重算（去重，单飞）。第二个返回值表示
// 这是否为「新鲜」(TTL 内) 的结果。
func (s *Server) cfgLocalSnapshot() (size int, hash string, fresh bool) {
	s.cfgMu.Lock()
	cs, ch, cat, computing := s.cfgLocalSize, s.cfgLocalHash, s.cfgLocalAt, s.cfgLocalComputing
	if ch == "" {
		// 内存无缓存（如重启后首访），回落到持久化的上次推送结果。
		if lh, _, _ := s.m.pg.GetSetting(kCfgLastHash); lh != "" {
			ch = lh
			if ls, _, _ := s.m.pg.GetSetting(kCfgLastSize); ls != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(ls)); err == nil {
					cs = n
				}
			}
		}
	}
	stale := ch == "" || time.Since(cat) > cfgLocalTTL
	if stale && !computing {
		s.cfgLocalComputing = true
		go s.cfgRecomputeLocal()
	}
	s.cfgMu.Unlock()
	return cs, ch, !stale
}

// cfgRecomputeLocal 在后台构建一次 bundle 并刷新缓存与持久化大小/哈希。
func (s *Server) cfgRecomputeLocal() {
	defer func() {
		s.cfgMu.Lock()
		s.cfgLocalComputing = false
		s.cfgMu.Unlock()
	}()
	raw, hash, err := s.cfgBuildBundle()
	if err != nil {
		return
	}
	s.cfgMu.Lock()
	s.cfgLocalSize = len(raw)
	s.cfgLocalHash = hash
	s.cfgLocalAt = time.Now()
	s.cfgMu.Unlock()
	_ = s.m.pg.SetSetting(kCfgLastSize, strconv.Itoa(len(raw)))
}

const cfgChunkSize = 256 * 1024
const cfgPBKDF2Iter = 200000

// ---- 异步任务登记 ---------------------------------------------------------

type cfgSyncJob struct {
	mu         sync.Mutex
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`  // push | pull
	Phase      string    `json:"phase"` // 人类可读的阶段名
	Done       int       `json:"done"`
	Total      int       `json:"total"`
	Skipped    int       `json:"skipped"`
	Bytes      int64     `json:"bytes"`
	BytesTotal int64     `json:"bytes_total"`
	SpeedBps   float64   `json:"speed_bps"`
	StartedAt  time.Time `json:"started_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Finished   bool      `json:"finished"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	Summary    string    `json:"summary,omitempty"`
}

var cfgJobs = struct {
	mu sync.Mutex
	m  map[string]*cfgSyncJob
}{m: map[string]*cfgSyncJob{}}

func cfgNewJob(kind string) *cfgSyncJob {
	var b [8]byte
	_, _ = rand.Read(b[:])
	j := &cfgSyncJob{ID: kind + "-" + hex.EncodeToString(b[:]), Kind: kind, Phase: "准备中", StartedAt: time.Now(), UpdatedAt: time.Now()}
	cfgJobs.mu.Lock()
	// 顺手清理 1 小时前的旧 job，避免内存累积。
	for id, old := range cfgJobs.m {
		if old.Finished && time.Since(old.UpdatedAt) > time.Hour {
			delete(cfgJobs.m, id)
		}
	}
	cfgJobs.m[j.ID] = j
	cfgJobs.mu.Unlock()
	return j
}

func cfgGetJob(id string) *cfgSyncJob {
	cfgJobs.mu.Lock()
	defer cfgJobs.mu.Unlock()
	return cfgJobs.m[id]
}

func (j *cfgSyncJob) set(phase string) {
	j.mu.Lock()
	j.Phase = phase
	j.UpdatedAt = time.Now()
	j.mu.Unlock()
}

func (j *cfgSyncJob) progress(doneDelta int, bytesDelta int64) {
	j.mu.Lock()
	j.Done += doneDelta
	j.Bytes += bytesDelta
	if el := time.Since(j.StartedAt).Seconds(); el > 0.001 {
		j.SpeedBps = float64(j.Bytes) / el
	}
	j.UpdatedAt = time.Now()
	j.mu.Unlock()
}

func (j *cfgSyncJob) fail(err error) {
	j.mu.Lock()
	j.Finished, j.OK, j.Error, j.Phase, j.UpdatedAt = true, false, err.Error(), "失败", time.Now()
	j.mu.Unlock()
}

func (j *cfgSyncJob) done(summary string) {
	j.mu.Lock()
	j.Finished, j.OK, j.Summary, j.Phase, j.UpdatedAt = true, true, summary, "完成", time.Now()
	j.mu.Unlock()
}

func (j *cfgSyncJob) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{
		"id": j.ID, "kind": j.Kind, "phase": j.Phase,
		"done": j.Done, "total": j.Total, "skipped": j.Skipped,
		"bytes": j.Bytes, "bytes_total": j.BytesTotal, "speed_bps": j.SpeedBps,
		"finished": j.Finished, "ok": j.OK, "error": j.Error, "summary": j.Summary,
		"started_at": j.StartedAt.UTC().Format(time.RFC3339),
		"updated_at": j.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// ---- 清单 -----------------------------------------------------------------

type cfgChunkRef struct {
	K string `json:"k"` // 密文对象 sha256（远端寻址键）
	N int    `json:"n"` // 明文长度
}

type cfgManifest struct {
	V           int           `json:"v"`
	Slot        string        `json:"slot"`
	CreatedAt   string        `json:"created_at"`
	Enc         string        `json:"enc"`
	KDF         cfgKDF        `json:"kdf"`
	PlainSize   int           `json:"plain_size"`
	PlainSHA256 string        `json:"plain_sha256"`
	ChunkSize   int           `json:"chunk_size"`
	Chunks      []cfgChunkRef `json:"chunks"`
}

type cfgKDF struct {
	Algo string `json:"algo"`
	Iter int    `json:"iter"`
	Salt string `json:"salt"` // base64
	DK   int    `json:"dk"`
}

// ---- 加解密 ---------------------------------------------------------------

func cfgDeriveKey(pass string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, pass, salt, cfgPBKDF2Iter, 32)
}

// cfgSealChunk：确定性 nonce AES-GCM，对象 = nonce(12) || 密文。
func cfgSealChunk(key, pc []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(pc)
	nonce := mac.Sum(nil)[:gcm.NonceSize()]
	ct := gcm.Seal(nil, nonce, pc, nil)
	return append(append(make([]byte, 0, len(nonce)+len(ct)), nonce...), ct...), nil
}

func cfgOpenChunk(key, object []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(object) < ns {
		return nil, fmt.Errorf("chunk too short")
	}
	return gcm.Open(nil, object[:ns], object[ns:], nil)
}

func sha256hex(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// ---- 配置打包 -------------------------------------------------------------

func (s *Server) cfgSyncTables() []string {
	t := append([]string{}, db.ConfigTablesOrder...)
	if s.m.pg.GetBool(kCfgInclKnow, false) {
		t = append(t, db.ConfigTablesKnowledgeDocs...)
	}
	if s.m.pg.GetBool(kCfgInclVuln, false) {
		t = append(t, db.ConfigTablesVuln...)
	}
	if s.m.pg.GetBool(kCfgInclRun, false) {
		t = append(t, db.ConfigTablesRuntime...)
	}
	return t
}

// cfgBuildBundle 导出当前配置为明文 JSON，返回字节与其 sha256。
func (s *Server) cfgBuildBundle() ([]byte, string, error) {
	tables := s.cfgSyncTables()
	data, err := s.m.pg.ExportConfigTables(tables)
	if err != nil {
		return nil, "", err
	}
	// 刻意不放 created_at / version 这类易变字段：bundle 的 sha256 既用于传输完整性
	// 校验，也用于「是否已同步(in_sync)」比对。若掺入当前时间，每次计算 hash 都变，
	// in_sync 永远为假。清单(manifest)另有自己的 CreatedAt 记录推送时刻。
	b := map[string]any{
		"v":            1,
		"source":       "vertex",
		"tables_order": tables,
		"tables":       data,
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, "", err
	}
	return raw, sha256hex(raw), nil
}

func (s *Server) cfgSalt() ([]byte, error) {
	if v, ok, _ := s.m.pg.GetSetting(kCfgSalt); ok && v != "" {
		if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) >= 16 {
			return b, nil
		}
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	_ = s.m.pg.SetSetting(kCfgSalt, base64.StdEncoding.EncodeToString(salt))
	return salt, nil
}

// ---- 远端客户端（sync.php） ----------------------------------------------

type cfgRemote struct {
	endpoint string
	token    string
	hc       *http.Client
}

func (s *Server) cfgRemote() (*cfgRemote, error) {
	ep, _, _ := s.m.pg.GetSetting(kCfgEndpoint)
	tok, _, _ := s.m.pg.GetSetting(kCfgToken)
	ep = strings.TrimSpace(ep)
	if ep == "" {
		return nil, fmt.Errorf("未配置远端地址")
	}
	if _, err := url.ParseRequestURI(ep); err != nil {
		return nil, fmt.Errorf("远端地址无效: %w", err)
	}
	return &cfgRemote{endpoint: ep, token: tok, hc: &http.Client{Timeout: 60 * time.Second}}, nil
}

func (rm *cfgRemote) req(method, action string, q url.Values, body []byte) (*http.Response, error) {
	u, _ := url.Parse(rm.endpoint)
	if q == nil {
		q = url.Values{}
	}
	q.Set("a", action)
	q.Set("token", rm.token)
	u.RawQuery = q.Encode()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u.String(), rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Sync-Token", rm.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return rm.hc.Do(req)
}

func (rm *cfgRemote) ping() error {
	resp, err := rm.req("GET", "ping", nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("远端返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (rm *cfgRemote) meta(slot string) (*cfgManifest, bool, error) {
	resp, err := rm.req("GET", "meta", url.Values{"slot": {slot}}, nil)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, false, fmt.Errorf("meta %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		OK       bool         `json:"ok"`
		Exists   bool         `json:"exists"`
		Manifest *cfgManifest `json:"manifest"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, false, err
	}
	if !out.Exists || out.Manifest == nil {
		return nil, false, nil
	}
	return out.Manifest, true, nil
}

func (rm *cfgRemote) missing(keys []string) ([]string, error) {
	body, _ := json.Marshal(keys)
	resp, err := rm.req("POST", "have", nil, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("have %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		Missing []string `json:"missing"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Missing, nil
}

func (rm *cfgRemote) put(key string, object []byte) error {
	resp, err := rm.req("POST", "put", url.Values{"k": {key}}, object)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("put %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

func (rm *cfgRemote) commit(m *cfgManifest) error {
	body, _ := json.Marshal(m)
	resp, err := rm.req("POST", "commit", url.Values{"slot": {m.Slot}}, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("commit %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

func (rm *cfgRemote) get(key string) ([]byte, error) {
	resp, err := rm.req("GET", "chunk", url.Values{"k": {key}}, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("chunk %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return io.ReadAll(resp.Body)
}

// ---- 推送 -----------------------------------------------------------------

func (s *Server) cfgRunPush(j *cfgSyncJob) {
	defer func() {
		if r := recover(); r != nil {
			j.fail(fmt.Errorf("内部错误: %v", r))
		}
	}()
	pass, _, _ := s.m.pg.GetSetting(kCfgPass)
	if strings.TrimSpace(pass) == "" {
		j.fail(fmt.Errorf("未设置加密密码"))
		return
	}
	rm, err := s.cfgRemote()
	if err != nil {
		j.fail(err)
		return
	}
	slot := s.cfgSlotName()

	j.set("导出配置")
	raw, plainHash, err := s.cfgBuildBundle()
	if err != nil {
		j.fail(fmt.Errorf("导出失败: %w", err))
		return
	}

	salt, err := s.cfgSalt()
	if err != nil {
		j.fail(err)
		return
	}
	key, err := cfgDeriveKey(pass, salt)
	if err != nil {
		j.fail(err)
		return
	}

	j.set("加密分片")
	type chunk struct {
		key    string
		object []byte
		n      int
	}
	var chunks []chunk
	refs := []cfgChunkRef{}
	for off := 0; off < len(raw); off += cfgChunkSize {
		end := off + cfgChunkSize
		if end > len(raw) {
			end = len(raw)
		}
		pc := raw[off:end]
		obj, err := cfgSealChunk(key, pc)
		if err != nil {
			j.fail(err)
			return
		}
		k := sha256hex(obj)
		chunks = append(chunks, chunk{key: k, object: obj, n: len(pc)})
		refs = append(refs, cfgChunkRef{K: k, N: len(pc)})
	}
	if len(raw) == 0 {
		refs = []cfgChunkRef{}
	}

	j.set("比对远端（增量）")
	keys := make([]string, len(chunks))
	for i, c := range chunks {
		keys[i] = c.key
	}
	miss, err := rm.missing(keys)
	if err != nil {
		j.fail(fmt.Errorf("增量比对失败: %w", err))
		return
	}
	missSet := map[string]bool{}
	var bytesTotal int64
	for _, k := range miss {
		missSet[k] = true
	}
	for _, c := range chunks {
		if missSet[c.key] {
			bytesTotal += int64(len(c.object))
		}
	}
	j.mu.Lock()
	j.Total = len(chunks)
	j.Skipped = len(chunks) - len(miss)
	j.Done = j.Skipped
	j.BytesTotal = bytesTotal
	j.mu.Unlock()

	j.set("上传分片")
	for _, c := range chunks {
		if !missSet[c.key] {
			continue
		}
		if err := rm.put(c.key, c.object); err != nil {
			j.fail(fmt.Errorf("上传分片失败: %w", err))
			return
		}
		j.progress(1, int64(len(c.object)))
	}

	j.set("提交清单")
	man := &cfgManifest{
		V: 1, Slot: slot, CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Enc:       "aesgcm-detnonce-v1",
		KDF:       cfgKDF{Algo: "pbkdf2-sha256", Iter: cfgPBKDF2Iter, Salt: base64.StdEncoding.EncodeToString(salt), DK: 32},
		PlainSize: len(raw), PlainSHA256: plainHash, ChunkSize: cfgChunkSize, Chunks: refs,
	}
	if err := rm.commit(man); err != nil {
		j.fail(fmt.Errorf("提交失败: %w", err))
		return
	}

	_ = s.m.pg.SetSetting(kCfgLastPush, time.Now().UTC().Format(time.RFC3339))
	_ = s.m.pg.SetSetting(kCfgLastHash, plainHash)
	_ = s.m.pg.SetSetting(kCfgLastSize, strconv.Itoa(len(raw)))
	// 推送时刚算过完整 bundle，顺手刷新状态页缓存，避免下次状态再同步重算。
	s.cfgMu.Lock()
	s.cfgLocalSize, s.cfgLocalHash, s.cfgLocalAt = len(raw), plainHash, time.Now()
	s.cfgMu.Unlock()
	j.done(fmt.Sprintf("已同步 %d 个分片（跳过未变化 %d 个），配置约 %s", len(chunks), j.Skipped, humanBytes(int64(len(raw)))))
}

// ---- 拉取 -----------------------------------------------------------------

func (s *Server) cfgRunPull(j *cfgSyncJob) {
	defer func() {
		if r := recover(); r != nil {
			j.fail(fmt.Errorf("内部错误: %v", r))
		}
	}()
	pass, _, _ := s.m.pg.GetSetting(kCfgPass)
	if strings.TrimSpace(pass) == "" {
		j.fail(fmt.Errorf("未设置加密密码"))
		return
	}
	rm, err := s.cfgRemote()
	if err != nil {
		j.fail(err)
		return
	}
	slot := s.cfgSlotName()

	j.set("拉取清单")
	man, ok, err := rm.meta(slot)
	if err != nil {
		j.fail(err)
		return
	}
	if !ok {
		j.fail(fmt.Errorf("远端没有可用的配置备份"))
		return
	}
	salt, err := base64.StdEncoding.DecodeString(man.KDF.Salt)
	if err != nil {
		j.fail(fmt.Errorf("清单 salt 无效: %w", err))
		return
	}
	key, err := cfgDeriveKey(pass, salt)
	if err != nil {
		j.fail(err)
		return
	}

	j.mu.Lock()
	j.Total = len(man.Chunks)
	j.BytesTotal = int64(man.PlainSize)
	j.mu.Unlock()

	j.set("下载分片")
	buf := make([]byte, 0, man.PlainSize)
	for _, ref := range man.Chunks {
		obj, err := rm.get(ref.K)
		if err != nil {
			j.fail(fmt.Errorf("下载分片失败: %w", err))
			return
		}
		if sha256hex(obj) != ref.K {
			j.fail(fmt.Errorf("分片校验失败（内容被篡改或损坏）"))
			return
		}
		pc, err := cfgOpenChunk(key, obj)
		if err != nil {
			j.fail(fmt.Errorf("解密失败（密码不正确？）"))
			return
		}
		buf = append(buf, pc...)
		j.progress(1, int64(len(pc)))
	}
	if sha256hex(buf) != man.PlainSHA256 {
		j.fail(fmt.Errorf("整体校验失败（密码不正确或数据损坏）"))
		return
	}

	j.set("解析配置")
	var bundle struct {
		TablesOrder []string                   `json:"tables_order"`
		Tables      map[string]json.RawMessage `json:"tables"`
	}
	if err := json.Unmarshal(buf, &bundle); err != nil {
		j.fail(fmt.Errorf("配置解析失败: %w", err))
		return
	}
	if len(bundle.TablesOrder) == 0 {
		j.fail(fmt.Errorf("配置为空"))
		return
	}

	// 把运行数据表与其余（config/knowledge/vuln）表分开：其余走整体覆盖导入，
	// 运行数据走并集位移导入（不删目标机既有行）。
	runtimeSet := make(map[string]bool, len(db.ConfigTablesRuntime))
	for _, t := range db.ConfigTablesRuntime {
		runtimeSet[t] = true
	}
	var cfgOrder []string
	hasRuntime := false
	for _, t := range bundle.TablesOrder {
		if runtimeSet[t] {
			hasRuntime = true
			continue
		}
		cfgOrder = append(cfgOrder, t)
	}

	j.set("导入配置（事务）")
	counts, err := s.m.pg.ImportConfigTables(cfgOrder, bundle.Tables)
	if err != nil {
		j.fail(fmt.Errorf("导入失败（已回滚，本机配置未变）: %w", err))
		return
	}
	total := 0
	for _, n := range counts {
		total += n
	}

	var runOff int64
	runTotal := 0
	if hasRuntime {
		j.set("并入运行数据（并集）")
		rc, off, re := s.m.pg.ImportRuntimeUnion(bundle.Tables)
		if re != nil {
			j.fail(fmt.Errorf("运行数据并入失败（配置已导入、运行数据已回滚）: %w", re))
			return
		}
		runOff = off
		for _, n := range rc {
			runTotal += n
		}
	}

	j.set("热重载")
	s.cfgReloadAfterImport()

	_ = s.m.pg.SetSetting(kCfgLastPull, time.Now().UTC().Format(time.RFC3339))
	if hasRuntime {
		j.done(fmt.Sprintf("已导入 %d 张配置表、%d 行配置；并入运行数据 %d 行（id 位移 +%d，目标机原有数据保留）。部分改动需重启服务完全生效。", len(counts), total, runTotal, runOff))
	} else {
		j.done(fmt.Sprintf("已导入 %d 张表、%d 行配置。部分改动需重启服务完全生效。", len(counts), total))
	}
}

// cfgReloadAfterImport 尽力热重载依赖配置的运行态（LLM、代理池）。其余（拦截规则、
// Agent 提示词等）多在下次用到时读库，建议导入后重启服务以完全生效。
func (s *Server) cfgReloadAfterImport() {
	defer func() { _ = recover() }()
	if cfg, ok := s.loadLLMConfig(); ok {
		if err := s.applyLLM(cfg); err != nil {
			log.Printf("[cfgsync] 重载 LLM 失败: %v", err)
		}
	}
	if err := s.m.ProxyPoolReloadSubs(); err != nil {
		log.Printf("[cfgsync] 重载代理池失败: %v", err)
	}
}

// ---- 自动同步（可选） -----------------------------------------------------

func (s *Server) runConfigSyncAuto(ctx interface{ Done() <-chan struct{} }) {
	defer func() { _ = recover() }()
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !s.m.pg.GetBool(kCfgEnabled, false) || !s.m.pg.GetBool(kCfgAuto, false) {
				continue
			}
			_, hash, err := s.cfgBuildBundle()
			if err != nil {
				continue
			}
			if last, _, _ := s.m.pg.GetSetting(kCfgLastHash); last == hash {
				continue // 配置未变，跳过
			}
			if _, err := s.cfgRemote(); err != nil {
				continue
			}
			j := cfgNewJob("push")
			s.cfgRunPush(j) // 自动同步同步执行（后台 goroutine 内），不占前端
		}
	}
}

func (s *Server) cfgSlotName() string {
	if v, ok, _ := s.m.pg.GetSetting(kCfgSlot); ok && strings.TrimSpace(v) != "" {
		return cfgSanitizeSlot(v)
	}
	return "default"
}

func cfgSanitizeSlot(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "default"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// ---- HTTP 处理器 ----------------------------------------------------------

func (s *Server) cfgSyncStatus(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	endpoint, _, _ := s.m.pg.GetSetting(kCfgEndpoint)
	tok, _, _ := s.m.pg.GetSetting(kCfgToken)
	pass, _, _ := s.m.pg.GetSetting(kCfgPass)
	lastPush, _, _ := s.m.pg.GetSetting(kCfgLastPush)
	lastPull, _, _ := s.m.pg.GetSetting(kCfgLastPull)

	out := map[string]any{
		"enabled":           s.m.pg.GetBool(kCfgEnabled, false),
		"endpoint":          endpoint,
		"has_token":         strings.TrimSpace(tok) != "",
		"has_passphrase":    strings.TrimSpace(pass) != "",
		"slot":              s.cfgSlotName(),
		"auto":              s.m.pg.GetBool(kCfgAuto, false),
		"include_knowledge": s.m.pg.GetBool(kCfgInclKnow, false),
		"include_vuln":      s.m.pg.GetBool(kCfgInclVuln, false),
		"include_runtime":   s.m.pg.GetBool(kCfgInclRun, false),
		"last_push":         lastPush,
		"last_pull":         lastPull,
		"tables":            len(s.cfgSyncTables()),
	}
	// 本机 bundle 大小/哈希走缓存，避免每次打开设置页都同步构建千兆级 bundle。
	if size, hash, fresh := s.cfgLocalSnapshot(); hash != "" {
		out["local_size"] = size
		out["local_hash"] = hash
		out["local_fresh"] = fresh
	}
	// 远端清单（带短超时，失败不影响其余状态）。
	if rm, err := s.cfgRemote(); err == nil {
		rm.hc.Timeout = 8 * time.Second
		if man, ok, err := rm.meta(s.cfgSlotName()); err == nil && ok {
			out["remote_size"] = man.PlainSize
			out["remote_hash"] = man.PlainSHA256
			out["remote_updated"] = man.CreatedAt
			out["remote_chunks"] = len(man.Chunks)
			if lh, _ := out["local_hash"].(string); lh != "" {
				out["in_sync"] = lh == man.PlainSHA256
			}
			out["remote_reachable"] = true
		} else if err != nil {
			out["remote_reachable"] = false
			out["remote_error"] = err.Error()
		} else {
			out["remote_reachable"] = true
			out["remote_empty"] = true
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) cfgSyncSaveSettings(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var in struct {
		Enabled          *bool   `json:"enabled"`
		Endpoint         *string `json:"endpoint"`
		Token            *string `json:"token"`
		Passphrase       *string `json:"passphrase"`
		Slot             *string `json:"slot"`
		Auto             *bool   `json:"auto"`
		IncludeKnowledge *bool   `json:"include_knowledge"`
		IncludeVuln      *bool   `json:"include_vuln"`
		IncludeRuntime   *bool   `json:"include_runtime"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	if in.Endpoint != nil {
		ep := strings.TrimSpace(*in.Endpoint)
		if ep != "" {
			if _, err := url.ParseRequestURI(ep); err != nil {
				writeErr(w, 400, "远端地址无效")
				return
			}
		}
		_ = s.m.pg.SetSetting(kCfgEndpoint, ep)
	}
	// token/passphrase 仅在非空时更新，留空表示沿用旧值。
	if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
		_ = s.m.pg.SetSetting(kCfgToken, strings.TrimSpace(*in.Token))
	}
	if in.Passphrase != nil && strings.TrimSpace(*in.Passphrase) != "" {
		_ = s.m.pg.SetSetting(kCfgPass, *in.Passphrase)
	}
	if in.Slot != nil {
		_ = s.m.pg.SetSetting(kCfgSlot, cfgSanitizeSlot(*in.Slot))
	}
	if in.Enabled != nil {
		_ = s.m.pg.SetBool(kCfgEnabled, *in.Enabled)
	}
	if in.Auto != nil {
		_ = s.m.pg.SetBool(kCfgAuto, *in.Auto)
	}
	if in.IncludeKnowledge != nil {
		_ = s.m.pg.SetBool(kCfgInclKnow, *in.IncludeKnowledge)
	}
	if in.IncludeVuln != nil {
		_ = s.m.pg.SetBool(kCfgInclVuln, *in.IncludeVuln)
	}
	if in.IncludeRuntime != nil {
		_ = s.m.pg.SetBool(kCfgInclRun, *in.IncludeRuntime)
	}
	s.cfgSyncStatus(w, r)
}

func (s *Server) cfgSyncTest(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	rm, err := s.cfgRemote()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	rm.hc.Timeout = 10 * time.Second
	if err := rm.ping(); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) cfgSyncPush(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	if !s.m.pg.GetBool(kCfgEnabled, false) {
		writeErr(w, 400, "配置同步未启用")
		return
	}
	j := cfgNewJob("push")
	go s.cfgRunPush(j)
	writeJSON(w, 200, map[string]any{"job": j.ID})
}

func (s *Server) cfgSyncPull(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	if !s.m.pg.GetBool(kCfgEnabled, false) {
		writeErr(w, 400, "配置同步未启用")
		return
	}
	j := cfgNewJob("pull")
	go s.cfgRunPull(j)
	writeJSON(w, 200, map[string]any{"job": j.ID})
}

func (s *Server) cfgSyncProgress(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	id := r.URL.Query().Get("job")
	j := cfgGetJob(id)
	if j == nil {
		writeErr(w, 404, "job not found")
		return
	}
	writeJSON(w, 200, j.snapshot())
}

// 常量时间比较的便捷封装（PHP 侧 token 校验同样用恒定时间，见 sync.php）。
func cfgTokenEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

var _ = cfgTokenEqual
