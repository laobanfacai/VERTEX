package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"wsartex/stage"
)

// newStageTestServer 构造一个带真实 stage 管理器的 Server(不连数据库)。
func newStageTestServer(t *testing.T) *Server {
	t.Helper()
	m, err := stage.New(t.Context(), filepath.Join(t.TempDir(), "stage"))
	if err != nil {
		t.Fatalf("stage.New: %v", err)
	}
	t.Cleanup(m.Close)
	s := &Server{}
	s.stage = m
	return s
}

// TestStageBaseURLHostAlwaysPresent 锁住一个真实踩过的坑:监听地址常写成
// ":8787"(省略主机)。旧实现直接拼 "http://" + addr,产出 "http://:8787/..." ——
// 主机名为空,目标机拿到的 URL 根本不可解析。修复后必须带一个主机。
func TestStageBaseURLHostAlwaysPresent(t *testing.T) {
	cases := []struct {
		addr string
		want string
	}{
		{":8787", "http://127.0.0.1:8787"},
		{"0.0.0.0:8787", "http://127.0.0.1:8787"},
		{"[::]:8787", "http://127.0.0.1:8787"},
		{"127.0.0.1:8787", "http://127.0.0.1:8787"},
		{"10.0.0.5:9000", "http://10.0.0.5:9000"},
	}
	for _, c := range cases {
		s := newStageTestServer(t)
		s.SetStageBaseURL(c.addr)
		e, err := s.stage.PutContent("x.txt", []byte("x"), stage.PutOpts{})
		if err != nil {
			t.Fatalf("PutContent: %v", err)
		}
		if !strings.HasPrefix(e.URL, c.want+"/s/") {
			t.Errorf("addr %q → url %q, want prefix %q", c.addr, e.URL, c.want+"/s/")
		}
	}
}

// TestStageListShapeAndTaskFilter 锁住管理 API 的响应形态:必须是
// {"entries":[...]} 而不是裸数组(裸数组以后加字段就得破坏兼容),并支持
// 按 task_id 过滤。
func TestStageListShapeAndTaskFilter(t *testing.T) {
	s := newStageTestServer(t)
	mustPut := func(name, taskID string) string {
		e, err := s.stage.PutContent(name, []byte("data"), stage.PutOpts{TaskID: taskID})
		if err != nil {
			t.Fatalf("PutContent: %v", err)
		}
		return e.Token
	}
	mustPut("a.txt", "7")
	mustPut("b.txt", "8")
	mustPut("c.txt", "")

	rec := httptest.NewRecorder()
	s.stageList(rec, httptest.NewRequest(http.MethodGet, "/api/stage", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Entries []stage.Entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v (body=%s)", err, rec.Body.String())
	}
	if len(body.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(body.Entries))
	}

	rec = httptest.NewRecorder()
	s.stageList(rec, httptest.NewRequest(http.MethodGet, "/api/stage?task_id=7", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(body.Entries) != 1 {
		t.Fatalf("filtered entries = %d, want 1", len(body.Entries))
	}
	if body.Entries[0].TaskID != "7" {
		t.Fatalf("filtered task_id = %q, want 7", body.Entries[0].TaskID)
	}
}

// TestStageStatsCountsLiveEntries 锁住概览统计的口径:只数存活条目。
func TestStageStatsCountsLiveEntries(t *testing.T) {
	s := newStageTestServer(t)
	if _, err := s.stage.PutContent("a.txt", []byte("12345"), stage.PutOpts{OneShot: true}); err != nil {
		t.Fatalf("PutContent: %v", err)
	}
	rec := httptest.NewRecorder()
	s.stageStats(rec, httptest.NewRequest(http.MethodGet, "/api/stage/stats", nil))
	var st struct {
		Entries    int   `json:"entries"`
		Bytes      int64 `json:"bytes"`
		OneShot    int   `json:"one_shot"`
		Expired    int64 `json:"expired"`
		Downloaded int   `json:"downloaded"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if st.Entries != 1 {
		t.Errorf("entries = %d, want 1", st.Entries)
	}
	if st.Bytes != 5 {
		t.Errorf("bytes = %d, want 5", st.Bytes)
	}
	if st.OneShot != 1 {
		t.Errorf("one_shot = %d, want 1", st.OneShot)
	}
	if st.Expired != 0 {
		t.Errorf("expired = %d, want 0", st.Expired)
	}
}

// TestStageCreateRejectsBothPathAndContent 锁住入参校验:path 与 content_base64
// 都不给时报错,而不是静默产生空条目。
func TestStageCreateRejectsBothPathAndContent(t *testing.T) {
	s := newStageTestServer(t)
	rec := httptest.NewRecorder()
	s.stageCreate(rec, httptest.NewRequest(http.MethodPost, "/api/stage",
		strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// TestStageDeleteUnknownToken404 锁住删除不存在条目返回 404。
func TestStageDeleteUnknownToken404(t *testing.T) {
	s := newStageTestServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/stage/nonexistent", nil)
	req.SetPathValue("token", "nonexistent")
	s.stageDelete(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
