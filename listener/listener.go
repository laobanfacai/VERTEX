// Package listener manages bounded TCP callback receivers. It captures a short
// in-memory preview for evidence and never sends commands or exposes an
// interactive shell channel.
package listener

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	MinPort                = 1024
	MaxPort                = 65535
	MaxListeners           = 8
	MaxSessionsPerListener = 64
	MaxCapturePerSession   = 64 << 10
)

type Session struct {
	ID          string    `json:"id"`
	Remote      string    `json:"remote"`
	ConnectedAt time.Time `json:"connected_at"`
	LastActive  time.Time `json:"last_active"`
	BytesIn     int64     `json:"bytes_in"`
	Preview     string    `json:"preview"`
	Open        bool      `json:"open"`
}

type Listener struct {
	Name      string    `json:"name"`
	Port      int       `json:"port"`
	StartedAt time.Time `json:"started_at"`

	mu       sync.Mutex
	ln       net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	sessions []*Session
	conns    map[net.Conn]struct{}
	wg       sync.WaitGroup
	nextID   uint64
}

type Manager struct {
	mu        sync.Mutex
	listeners map[string]*Listener
}

func NewManager() *Manager { return &Manager{listeners: make(map[string]*Listener)} }

func validName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

func (m *Manager) Start(name string, port int) (*Listener, error) {
	if !validName(name) {
		return nil, fmt.Errorf("名称须为 1-64 个字母、数字或 -_.")
	}
	if port < MinPort || port > MaxPort {
		return nil, fmt.Errorf("端口须在 %d-%d", MinPort, MaxPort)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.listeners[name]; ok {
		return nil, fmt.Errorf("监听器 %q 已存在", name)
	}
	if len(m.listeners) >= MaxListeners {
		return nil, fmt.Errorf("最多同时运行 %d 个监听器", MaxListeners)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", fmt.Sprint(port)))
	if err != nil {
		return nil, fmt.Errorf("绑定 TCP/%d 失败: %w", port, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &Listener{Name: name, Port: port, StartedAt: time.Now().UTC(), ln: ln, ctx: ctx, cancel: cancel, conns: make(map[net.Conn]struct{})}
	m.listeners[name] = l
	l.wg.Add(1)
	go l.acceptLoop()
	return l, nil
}

func (l *Listener) acceptLoop() {
	defer l.wg.Done()
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return
		}
		l.mu.Lock()
		if l.ctx.Err() != nil || len(l.sessions) >= MaxSessionsPerListener {
			l.mu.Unlock()
			_ = conn.Close()
			continue
		}
		l.nextID++
		now := time.Now().UTC()
		session := &Session{ID: fmt.Sprintf("%s-%d", l.Name, l.nextID), Remote: conn.RemoteAddr().String(), ConnectedAt: now, LastActive: now, Open: true}
		l.sessions = append(l.sessions, session)
		l.conns[conn] = struct{}{}
		l.wg.Add(1)
		l.mu.Unlock()
		go l.handleConn(conn, session)
	}
}

func (l *Listener) handleConn(conn net.Conn, session *Session) {
	defer l.wg.Done()
	defer conn.Close()
	defer func() {
		l.mu.Lock()
		session.Open = false
		delete(l.conns, conn)
		l.mu.Unlock()
	}()
	buf := make([]byte, 4096)
	captured := 0
	for {
		if l.ctx.Err() != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, err := conn.Read(buf)
		if n > 0 {
			l.mu.Lock()
			session.LastActive = time.Now().UTC()
			session.BytesIn += int64(n)
			if captured < MaxCapturePerSession {
				take := n
				if captured+take > MaxCapturePerSession {
					take = MaxCapturePerSession - captured
				}
				session.Preview += strings.ToValidUTF8(string(buf[:take]), "�")
				captured += take
			}
			l.mu.Unlock()
		}
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
	}
}

func (l *Listener) Snapshot() []Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Session, len(l.sessions))
	for i := range l.sessions {
		out[len(out)-i-1] = *l.sessions[i]
	}
	return out
}

func (m *Manager) Get(name string) ([]Session, bool) {
	m.mu.Lock()
	l, ok := m.listeners[name]
	m.mu.Unlock()
	if !ok {
		return nil, false
	}
	return l.Snapshot(), true
}

func (m *Manager) List() []*Listener {
	m.mu.Lock()
	out := make([]*Listener, 0, len(m.listeners))
	for _, l := range m.listeners {
		out = append(out, l)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *Manager) Stop(name string) ([]Session, error) {
	m.mu.Lock()
	l, ok := m.listeners[name]
	if ok {
		delete(m.listeners, name)
	}
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("监听器 %q 不存在", name)
	}
	l.cancel()
	_ = l.ln.Close()
	l.mu.Lock()
	for conn := range l.conns {
		_ = conn.Close()
	}
	l.mu.Unlock()
	l.wg.Wait()
	return l.Snapshot(), nil
}

func (m *Manager) CloseAll() {
	for _, l := range m.List() {
		_, _ = m.Stop(l.Name)
	}
}
