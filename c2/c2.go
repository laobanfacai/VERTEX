// Package c2 是 C2 子系统(监听 + 植入回传 + 指令队列 + 结果回传)。
//
// 与既有 listener 的区别(不要混淆):
//   - listener  = 只收 TCP 连接、留一段预览当证据,不下发命令、不给交互通道。
//   - c2        = 有状态的指挥通道:被控端定期回连取指令、传结果,平台侧维护
//     指令队列、任务状态、结果回传与心跳。
//
// 与 session 的区别:
//   - session  = 立足点会话抽象(WebShell / SSH / reverse),命令出口是 Exec/ReadFile/
//     WriteFile,一次调用一次往返,不排队。
//   - c2       = 异步任务制:平台把指令入队,被控端下一次轮询时取走、执行、回传结果,
//     平台端不阻塞等待。
//
// 安全边界(与平台既有约定一致):
//   - 每个被控端(C2 client)必须带一个 32 字节随机 key 首次注册;之后所有请求都要带
//     key 校验。key 不匹配返回 401,不泄露该 client 是否存在。
//   - 只在授权测试场景使用:平台不负责分发植入体,只提供通道与台账。植入体本身由
//     操作者自行投放(与 stage 受管投递一致)。
//   - 所有指令执行结果都落台账,不静默丢弃。
//   - C2 通道不经 HITL 审批(它本身就是「已经在目标上的立足点」的延伸),但落地的
//     文件、新的横向动作仍受平台拦截规则与范围控制约束——C2 不扩授权边界。
package c2

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// MaxClients 是单个 C2 实例可登记的被控端上限。
	MaxClients = 64
	// MaxQueuePerClient 是单个被控端的待执行指令队列上限(防止无限堆积)。
	MaxQueuePerClient = 32
	// MaxResultBytes 是单条结果回传的大小上限。
	MaxResultBytes = 256 << 10
	// DefaultPollSeconds 是建议的轮询间隔(被控端自己决定实际值)。
	DefaultPollSeconds = 5
	// clientKeyBytes 是客户端 key 的随机字节数。
	clientKeyBytes = 32
)

// ErrClientNotFound 是查无此被控端的错误。
var ErrClientNotFound = errors.New("c2 client 不存在")

// ErrQueueFull 是队列已满的错误。
var ErrQueueFull = errors.New("c2 指令队列已满")

// ClientState 是被控端状态。
type ClientState string

const (
	ClientActive ClientState = "active"
	ClientStale  ClientState = "stale"
	ClientDead   ClientState = "dead"
)

// Client 是一个已登记的被控端。
type Client struct {
	ID         string      `json:"id"`
	OS         string      `json:"os"`
	Arch       string      `json:"arch"`
	Host       string      `json:"host"`
	User       string      `json:"user"`
	State      ClientState `json:"state"`
	Registered time.Time   `json:"registered"`
	LastSeen   time.Time   `json:"last_seen"`
	TasksTotal int         `json:"tasks_total"`
	TasksDone  int         `json:"tasks_done"`
	// key 是客户端注册时下发的 key(校验用,不外发)。
	key string
}

// TaskState 是单条指令的生命周期状态。
type TaskState string

const (
	TaskQueued    TaskState = "queued"
	TaskRunning   TaskState = "running"
	TaskSucceeded TaskState = "succeeded"
	TaskFailed    TaskState = "failed"
	TaskExpired   TaskState = "expired"
)

// Task 是队列里的一条指令。
type Task struct {
	ID        string    `json:"id"`
	ClientID  string    `json:"client_id"`
	Command   string    `json:"command"`
	Args      []string  `json:"args,omitempty"`
	State     TaskState `json:"state"`
	QueuedAt  time.Time `json:"queued_at"`
	StartedAt time.Time `json:"started_at,omitempty"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
	// Result 是被控端回传的执行结果(截断到 MaxResultBytes)。
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	// ExitCode 是被控端回传的执行返回码(-1 = 未回传)。
	ExitCode int `json:"exit_code"`
	// TimeoutSec 是被控端执行该指令的超时(0 = 用被控端默认)。
	TimeoutSec int `json:"timeout_sec,omitempty"`
}

// Options 是登记一个被控端时的元数据(都来自被控端自报,不可信)。
type Options struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	Host string `json:"host"`
	User string `json:"user"`
}

// Manager 是 C2 子系统的内存管理器。
//
// 台账只在本进程内:重启后被控端需要重新登记(与 stage 暂存同一套「不跨进程续命」
// 纪律)。需要长期台账的部分由调用方(evidence store)负责。
type Manager struct {
	mu      sync.Mutex
	clients map[string]*Client
	queues  map[string][]*Task
	tasks   map[string]*Task
	seq     uint64
	now     func() time.Time
}

// New 创建管理器。
func New() *Manager {
	return &Manager{
		clients: map[string]*Client{},
		queues:  map[string][]*Task{},
		tasks:   map[string]*Task{},
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// Register 登记一个被控端并返回它的 key。
//
// key 是 32 字节 crypto/rand 随机数(hex 编码),只在注册响应里返回一次。被控端之后
// 的每次请求都要带这个 key;平台用常量时间比较校验。
func (m *Manager) Register(opts Options) (*Client, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.clients) >= MaxClients {
		return nil, "", fmt.Errorf("被控端数量已达上限 %d", MaxClients)
	}
	buf := make([]byte, clientKeyBytes)
	if _, err := rand.Read(buf); err != nil {
		return nil, "", fmt.Errorf("生成 client key: %w", err)
	}
	key := hex.EncodeToString(buf)
	id := fmt.Sprintf("c2-%d-%s", m.seq+1, key[:8])
	m.seq++
	now := m.now()
	c := &Client{
		ID:         id,
		OS:         sanitizeField(opts.OS, 64),
		Arch:       sanitizeField(opts.Arch, 32),
		Host:       sanitizeField(opts.Host, 128),
		User:       sanitizeField(opts.User, 64),
		State:      ClientActive,
		Registered: now,
		LastSeen:   now,
		key:        key,
	}
	m.clients[id] = c
	m.queues[id] = nil
	return c, key, nil
}

// Authenticate 校验被控端 id + key。key 不匹配返回 false(不区分「不存在」与
// 「key 错」——不泄露端点是否存在)。
func (m *Manager) Authenticate(clientID, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clients[clientID]
	if c == nil {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(c.key), []byte(key)) != 1 {
		return false
	}
	c.LastSeen = m.now()
	if c.State == ClientDead {
		c.State = ClientActive
	}
	return true
}

// Enqueue 把一条指令放进被控端的队列。
func (m *Manager) Enqueue(clientID, command string, args []string, timeoutSec int) (*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clients[clientID]
	if c == nil {
		return nil, ErrClientNotFound
	}
	if len(m.queues[clientID]) >= MaxQueuePerClient {
		return nil, ErrQueueFull
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, errors.New("指令不能为空")
	}
	m.seq++
	t := &Task{
		ID:         fmt.Sprintf("t-%d", m.seq),
		ClientID:   clientID,
		Command:    sanitizeField(command, 256),
		Args:       sanitizeArgs(args),
		State:      TaskQueued,
		QueuedAt:   m.now(),
		TimeoutSec: timeoutSec,
	}
	m.tasks[t.ID] = t
	m.queues[clientID] = append(m.queues[clientID], t)
	c.TasksTotal++
	return t, nil
}

// Poll 被控端轮询取指令:返回该客户端队列里的待执行指令(最多 max 条),
// 并把它们标成 running。没有待执行指令时返回空切片(不是 nil,nil —— 免得 JSON 编成 null)。
func (m *Manager) Poll(clientID string, max int) []*Task {
	if max <= 0 || max > MaxQueuePerClient {
		max = 4
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queues[clientID]
	if len(q) == 0 {
		return []*Task{}
	}
	n := len(q)
	if n > max {
		n = max
	}
	out := make([]*Task, 0, n)
	now := m.now()
	for i := 0; i < n; i++ {
		t := q[i]
		t.State = TaskRunning
		t.StartedAt = now
		out = append(out, t)
	}
	m.queues[clientID] = q[n:]
	return out
}

// Complete 被控端回传执行结果。
func (m *Manager) Complete(taskID, result string, exitCode int, errMsg string) (*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tasks[taskID]
	if t == nil {
		return nil, fmt.Errorf("c2 task %s 不存在", taskID)
	}
	if t.State == TaskSucceeded || t.State == TaskFailed {
		return t, nil // 幂等:重复回传不覆盖已完成的结果
	}
	t.EndedAt = m.now()
	t.Result = truncate(result, MaxResultBytes)
	t.Error = sanitizeField(errMsg, 4096)
	t.ExitCode = exitCode
	if errMsg != "" {
		t.State = TaskFailed
	} else {
		t.State = TaskSucceeded
	}
	if c := m.clients[t.ClientID]; c != nil {
		c.TasksDone++
	}
	return t, nil
}

// Clients 返回全部被控端(按登记时间正序)。
func (m *Manager) Clients() []*Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Client, 0, len(m.clients))
	for _, c := range m.clients {
		cp := *c
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Registered.Before(out[j].Registered) })
	return out
}

// Client 返回一个被控端的快照。
func (m *Manager) Client(clientID string) (*Client, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clients[clientID]
	if c == nil {
		return nil, false
	}
	cp := *c
	return &cp, true
}

// Tasks 返回某被控端的全部指令(按入队时间正序);clientID 空则返回全部。
func (m *Manager) Tasks(clientID string) []*Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []*Task{}
	for _, t := range m.tasks {
		if clientID == "" || t.ClientID == clientID {
			cp := *t
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].QueuedAt.Equal(out[j].QueuedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].QueuedAt.Before(out[j].QueuedAt)
	})
	return out
}

// Task 返回单条指令的快照。
func (m *Manager) Task(taskID string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tasks[taskID]
	if t == nil {
		return nil, false
	}
	cp := *t
	return &cp, true
}

// MarkStale 把超过 staleAfter 未心跳的客户端标为 stale,超过 deadAfter 标为 dead。
// dead 的客户端不再投递指令(被控端可能已下线,投了也没人取)。
func (m *Manager) MarkStale(staleAfter, deadAfter time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	n := 0
	for _, c := range m.clients {
		if c.State == ClientDead {
			continue
		}
		switch {
		case now.Sub(c.LastSeen) > deadAfter:
			c.State = ClientDead
			n++
		case now.Sub(c.LastSeen) > staleAfter:
			c.State = ClientStale
			n++
		}
	}
	return n
}

// Remove 移除一个被控端(连同它的队列与任务台账)。
func (m *Manager) Remove(clientID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.clients[clientID]; !ok {
		return false
	}
	delete(m.clients, clientID)
	delete(m.queues, clientID)
	for id, t := range m.tasks {
		if t.ClientID == clientID {
			delete(m.tasks, id)
		}
	}
	return true
}

// ---- helpers ----

// sanitizeField 去掉控制字符并截断长度(被控端自报字段都不可信)。
func sanitizeField(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// sanitizeArgs 清洗参数列表:逐项去控制字符并限制总数与单项长度。
func sanitizeArgs(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	if len(args) > 16 {
		args = args[:16]
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, sanitizeField(a, 512))
	}
	return out
}

// truncate 截断到 max 字节(按 rune 边界回退,避免切坏 UTF-8)。
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut]
}

// utf8Start 报告该字节是否是一个 UTF-8 序列的首字节。
func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
