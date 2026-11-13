package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// persistentCookieJar stores cookies by explicitly selected session name. The
// file is private to one task and is never exposed through tool output.
type persistentCookieJar struct {
	mu      sync.Mutex
	path    string
	cookies []storedCookie
	lastErr error
}

type storedCookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain"`
	Path     string    `json:"path"`
	HostOnly bool      `json:"host_only"`
	Secure   bool      `json:"secure,omitempty"`
	HTTPOnly bool      `json:"http_only,omitempty"`
	Expires  time.Time `json:"expires,omitempty"`
}

func (t *ToolSet) cookieJarFor(name, originHost string) (http.CookieJar, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	originHost = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(originHost)), ".")
	if originHost == "" {
		return nil, fmt.Errorf("session 需要有效的目标主机")
	}
	if len(name) > 48 {
		return nil, fmt.Errorf("session 名称最长 48 个字符")
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return nil, fmt.Errorf("session 名称仅允许字母、数字、-、_")
		}
	}
	t.httpJarsMu.Lock()
	defer t.httpJarsMu.Unlock()
	if t.httpJars == nil {
		t.httpJars = make(map[string]*persistentCookieJar)
	}
	key := name + "\x00" + originHost
	if jar := t.httpJars[key]; jar != nil {
		return jar, nil
	}
	dir := filepath.Join(t.workRoot, "tasks", fmt.Sprint(t.taskID), "shared", "http-sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建 HTTP session 目录失败: %w", err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, fmt.Errorf("保护 HTTP session 目录失败: %w", err)
	}
	hostHash := sha256.Sum256([]byte(originHost))
	path := filepath.Join(dir, name+"-"+hex.EncodeToString(hostHash[:8])+".json")
	jar := &persistentCookieJar{path: path}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &jar.cookies); err != nil {
			return nil, fmt.Errorf("读取 HTTP session 失败: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("读取 HTTP session 失败: %w", err)
	}
	// Existing files may have been created under a looser umask.
	if err := os.Chmod(path, 0600); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("保护 HTTP session 文件失败: %w", err)
	}
	t.httpJars[key] = jar
	return jar, nil
}

func (j *persistentCookieJar) Cookies(u *url.URL) []*http.Cookie {
	if u == nil {
		return nil
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	result := make([]*http.Cookie, 0, len(j.cookies))
	kept := j.cookies[:0]
	changed := false
	for _, c := range j.cookies {
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			changed = true
			continue
		}
		kept = append(kept, c)
		if c.Secure && !strings.EqualFold(u.Scheme, "https") {
			continue
		}
		if c.HostOnly && host != c.Domain || !c.HostOnly && !cookieDomainMatch(host, c.Domain) || !cookiePathMatch(path, c.Path) {
			continue
		}
		result = append(result, &http.Cookie{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, Secure: c.Secure, HttpOnly: c.HTTPOnly})
	}
	if changed {
		j.cookies = kept
		j.lastErr = j.saveLocked()
	}
	return result
}

func (j *persistentCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u == nil {
		return
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	changed := false
	for _, c := range cookies {
		if c == nil || c.Name == "" {
			continue
		}
		domain := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(c.Domain), "."), ".")
		hostOnly := domain == ""
		if hostOnly {
			domain = host
		} else if !cookieDomainMatch(host, domain) || net.ParseIP(domain) != nil && domain != host {
			continue
		}
		path := c.Path
		if path == "" || path[0] != '/' {
			path = defaultCookiePath(u.Path)
		}
		idx := -1
		for i := range j.cookies {
			old := &j.cookies[i]
			if old.Name == c.Name && old.Domain == domain && old.Path == path {
				idx = i
				break
			}
		}
		remove := c.MaxAge < 0 || !c.Expires.IsZero() && !c.Expires.After(time.Now())
		if remove {
			if idx >= 0 {
				j.cookies = append(j.cookies[:idx], j.cookies[idx+1:]...)
				changed = true
			}
			continue
		}
		expires := c.Expires
		if c.MaxAge > 0 {
			expires = time.Now().Add(time.Duration(c.MaxAge) * time.Second)
		}
		item := storedCookie{Name: c.Name, Value: c.Value, Domain: domain, Path: path, HostOnly: hostOnly, Secure: c.Secure, HTTPOnly: c.HttpOnly, Expires: expires}
		if idx >= 0 {
			j.cookies[idx] = item
		} else {
			j.cookies = append(j.cookies, item)
		}
		changed = true
	}
	if changed {
		j.lastErr = j.saveLocked()
	}
}

func (j *persistentCookieJar) persistenceError() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.lastErr
}

func (j *persistentCookieJar) saveLocked() error {
	b, err := json.Marshal(j.cookies)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(j.path), ".session-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, j.path)
}

func cookieDomainMatch(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func cookiePathMatch(requestPath, cookiePath string) bool {
	if requestPath == cookiePath {
		return true
	}
	if !strings.HasPrefix(requestPath, cookiePath) {
		return false
	}
	return strings.HasSuffix(cookiePath, "/") || len(requestPath) > len(cookiePath) && requestPath[len(cookiePath)] == '/'
}

func defaultCookiePath(requestPath string) string {
	if requestPath == "" || requestPath[0] != '/' {
		return "/"
	}
	if i := strings.LastIndex(requestPath, "/"); i > 0 {
		return requestPath[:i]
	}
	return "/"
}
