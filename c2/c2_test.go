package c2

import (
	"strings"
	"testing"
	"time"
)

// TestRegisterAuth 钉住注册 → 认证链路:key 一次性下发、错 key 不通过、
// 未知 client 与错 key 的表现一致(不泄露端点是否存在)。
func TestRegisterAuth(t *testing.T) {
	m := New()
	c, key, err := m.Register(Options{OS: "linux", Arch: "amd64", Host: "web01", User: "www-data"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if c.ID == "" || len(key) != clientKeyBytes*2 {
		t.Fatalf("register returned bad id/key: %q %q", c.ID, key)
	}
	if !m.Authenticate(c.ID, key) {
		t.Fatalf("Authenticate with the issued key failed")
	}
	if m.Authenticate(c.ID, "deadbeef") {
		t.Fatalf("Authenticate accepted a wrong key")
	}
	if m.Authenticate("c2-nonexistent", key) {
		t.Fatalf("Authenticate accepted an unknown client")
	}
}

// TestQueueLifecycle 钉住指令队列生命周期:入队 → 轮询取走(标 running)
// → 回传结果(标 succeeded)→ 重复回传幂等。
func TestQueueLifecycle(t *testing.T) {
	m := New()
	c, _, _ := m.Register(Options{OS: "linux"})

	task, err := m.Enqueue(c.ID, "id", nil, 0)
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if task.State != TaskQueued {
		t.Fatalf("task state = %q want queued", task.State)
	}

	poll := m.Poll(c.ID, 4)
	if len(poll) != 1 {
		t.Fatalf("Poll returned %d tasks, want 1", len(poll))
	}
	if poll[0].State != TaskRunning {
		t.Fatalf("polled task state = %q want running", poll[0].State)
	}
	// 队列已空,再轮一次拿不到。
	if got := m.Poll(c.ID, 4); len(got) != 0 {
		t.Fatalf("second Poll returned %d tasks, want 0", len(got))
	}

	done, err := m.Complete(task.ID, "uid=0(root) gid=0(root)", 0, "")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if done.State != TaskSucceeded {
		t.Fatalf("completed task state = %q want succeeded", done.State)
	}
	if done.ExitCode != 0 || done.Result == "" {
		t.Fatalf("completed task lost result: %+v", done)
	}

	// 幂等:重复回传不覆盖已完成结果,也不重复计完成数。
	again, err := m.Complete(task.ID, "tampered", 1, "")
	if err != nil {
		t.Fatalf("Complete(2): %v", err)
	}
	if again.Result != "uid=0(root) gid=0(root)" || again.ExitCode != 0 {
		t.Fatalf("repeat Complete overwrote the result: %+v", again)
	}
	snap, _ := m.Client(c.ID)
	if snap.TasksDone != 1 {
		t.Fatalf("tasks_done = %d want 1", snap.TasksDone)
	}
}

// TestEnqueueUnknownClient 钉住「向不存在的被控端下发」要报错而不是静默成功。
func TestEnqueueUnknownClient(t *testing.T) {
	m := New()
	if _, err := m.Enqueue("c2-nope", "id", nil, 0); err != ErrClientNotFound {
		t.Fatalf("Enqueue(unknown) err = %v want ErrClientNotFound", err)
	}
}

// TestQueueFull 钉住队列上限:超过 MaxQueuePerClient 报错,不无限堆积。
func TestQueueFull(t *testing.T) {
	m := New()
	c, _, _ := m.Register(Options{OS: "linux"})
	for i := 0; i < MaxQueuePerClient; i++ {
		if _, err := m.Enqueue(c.ID, "id", nil, 0); err != nil {
			t.Fatalf("Enqueue %d: %v", i, err)
		}
	}
	if _, err := m.Enqueue(c.ID, "id", nil, 0); err != ErrQueueFull {
		t.Fatalf("Enqueue past the cap err = %v want ErrQueueFull", err)
	}
}

// TestMarkStale 钉住心跳巡检:超时未心跳 → stale,更久 → dead。
func TestMarkStale(t *testing.T) {
	m := New()
	now := time.Now().UTC()
	m.now = func() time.Time { return now }
	c, _, _ := m.Register(Options{OS: "linux"})

	// 刚注册 → active
	if snap, _ := m.Client(c.ID); snap.State != ClientActive {
		t.Fatalf("fresh client state = %q want active", snap.State)
	}

	// 超过 staleAfter → stale
	now = now.Add(3 * time.Minute)
	m.MarkStale(2*time.Minute, 10*time.Minute)
	if snap, _ := m.Client(c.ID); snap.State != ClientStale {
		t.Fatalf("client state = %q want stale", snap.State)
	}

	// 超过 deadAfter → dead
	now = now.Add(20 * time.Minute)
	m.MarkStale(2*time.Minute, 10*time.Minute)
	if snap, _ := m.Client(c.ID); snap.State != ClientDead {
		t.Fatalf("client state = %q want dead", snap.State)
	}

	// dead 的客户端重新认证后恢复 active(被控端回来了)。
	m.Authenticate(c.ID, mustKey(t, m, c.ID))
}

// TestSanitizeFields 钉住「被控端自报字段不可信」:控制字符被去掉、长度被截断。
func TestSanitizeFields(t *testing.T) {
	m := New()
	c, _, err := m.Register(Options{OS: "linux\x00\x07", Host: strings.Repeat("h", 400)})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if c.OS != "linux" {
		t.Fatalf("OS not sanitized: %q", c.OS)
	}
	if len(c.Host) != 128 {
		t.Fatalf("Host length = %d want 128", len(c.Host))
	}
}

// TestTruncateUTF8 钉住结果截断不切坏 UTF-8。
func TestTruncateUTF8(t *testing.T) {
	s := "中文中文中文"
	out := truncate(s, 7)
	for _, r := range out {
		if r == '�' {
			t.Fatalf("truncate produced a broken rune: %q", out)
		}
	}
}

// mustKey 取回某客户端的 key(测试内部用)。
func mustKey(t *testing.T, m *Manager, id string) string {
	t.Helper()
	c, ok := m.clients[id]
	if !ok {
		t.Fatalf("client %s not found", id)
	}
	return c.key
}
