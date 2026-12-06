package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestGate 构造一个固定参数的门控(不经过环境变量解析)。
func newTestGate() *Gate {
	return newGate("/g-testtoken1234567890ab", "testtoken1234567890ab",
		[]byte("0123456789abcdef0123456789abcdef"), time.Hour)
}

// innerReached 是被门控保护的内层 handler;响应体用于区分"放行"与"伪装"。
func innerReached() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("INNER-REACHED"))
	})
}

// TestGateDecoyWithoutCookie 无 cookie 时各路径(SPA 根、/api/*、health、
// favicon、错误路径)一律返回逐字节一致的伪装页。
func TestGateDecoyWithoutCookie(t *testing.T) {
	h := newTestGate().wrap(innerReached())
	var ref []byte
	for _, p := range []string{"/", "/api/health", "/api/tasks", "/favicon.ico", "/login", "/g-wrongpath"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", p, rec.Code)
		}
		if got := rec.Header().Get("Server"); got != "nginx" {
			t.Fatalf("%s: Server = %q, want nginx", p, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), decoyPage) {
			t.Fatalf("%s: body != decoy page", p)
		}
		if ref == nil {
			ref = rec.Body.Bytes()
		} else if !bytes.Equal(rec.Body.Bytes(), ref) {
			t.Fatalf("%s: body differs across paths", p)
		}
	}
}

// TestGateLoginPage GET 入口路径显示门禁页:无外链资源、title 不含 artex。
func TestGateLoginPage(t *testing.T) {
	g := newTestGate()
	rec := httptest.NewRecorder()
	g.wrap(innerReached()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, g.path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<title>Access</title>") {
		t.Fatalf("login page title leaked or missing: %s", body)
	}
	if strings.Contains(strings.ToLower(body), "artex") {
		t.Fatalf("login page contains artex fingerprint")
	}
}

// TestGateHandshakeAndCookiePassthrough 正确口令握手 → 签名 cookie → 放行。
func TestGateHandshakeAndCookiePassthrough(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())

	form := url.Values{"password": {"testtoken1234567890ab"}}
	req := httptest.NewRequest(http.MethodPost, g.path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == gateCookieName {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("no gate cookie issued")
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie attrs: HttpOnly=%v SameSite=%v", cookie.HttpOnly, cookie.SameSite)
	}
	if cookie.Secure {
		t.Fatal("Secure must not be set on plain http")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.AddCookie(cookie)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Body.String() != "INNER-REACHED" {
		t.Fatalf("valid cookie not passed through: %q", rec2.Body.String())
	}
}

// TestGateWrongPasswordIdenticalToWrongPath 错误口令与错误路径的响应逐字节一致。
func TestGateWrongPasswordIdenticalToWrongPath(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())

	form := url.Values{"password": {"wrong-password"}}
	req := httptest.NewRequest(http.MethodPost, g.path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, req)

	recWrongPath := httptest.NewRecorder()
	h.ServeHTTP(recWrongPath, httptest.NewRequest(http.MethodGet, "/no-such-path", nil))

	if recBad.Code != recWrongPath.Code {
		t.Fatalf("status mismatch: %d vs %d", recBad.Code, recWrongPath.Code)
	}
	if !bytes.Equal(recBad.Body.Bytes(), recWrongPath.Body.Bytes()) {
		t.Fatal("wrong-password body != wrong-path body")
	}
	if !bytes.Equal(recBad.Body.Bytes(), decoyPage) {
		t.Fatal("wrong-password body != decoy page")
	}
	if recBad.Header().Get("Server") != recWrongPath.Header().Get("Server") {
		t.Fatal("Server header mismatch")
	}
	if len(recBad.Result().Cookies()) != 0 {
		t.Fatal("wrong password must not issue a cookie")
	}
}

// TestGateTamperedCookie 篡改签名的 cookie 被拒绝(回伪装页)。
func TestGateTamperedCookie(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())

	good := g.signCookie()
	// 翻转签名段的最后一个十六进制字符。
	last := good[len(good)-1]
	flip := byte('0')
	if last == '0' {
		flip = '1'
	}
	tampered := good[:len(good)-1] + string(flip)

	for name, v := range map[string]string{
		"tampered-sig": tampered,
		"garbage":      "not-a-cookie",
		"forged-exp":   "9999999999.deadbeef",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: gateCookieName, Value: v})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if !bytes.Equal(rec.Body.Bytes(), decoyPage) {
			t.Fatalf("%s: tampered cookie passed through", name)
		}
	}
}

// TestGateExpiredCookie 过期 cookie 被拒绝(用 ttl<0 直接签出已过期值)。
func TestGateExpiredCookie(t *testing.T) {
	g := newTestGate()
	g.ttl = -time.Hour
	expired := g.signCookie()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: gateCookieName, Value: expired})
	rec := httptest.NewRecorder()
	g.wrap(innerReached()).ServeHTTP(rec, req)
	if !bytes.Equal(rec.Body.Bytes(), decoyPage) {
		t.Fatal("expired cookie passed through")
	}
}

// TestGateRateLimit 口令尝试超过每 IP 每分钟上限后,连正确口令也拿到伪装页。
func TestGateRateLimit(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())
	post := func(password string) *httptest.ResponseRecorder {
		form := url.Values{"password": {password}}
		req := httptest.NewRequest(http.MethodPost, g.path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < gateRateLimit; i++ {
		post("wrong")
	}
	if rec := post("testtoken1234567890ab"); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), decoyPage) {
		t.Fatalf("rate limiter did not kick in: code=%d", rec.Code)
	}
}

// TestGateRotateInvalidatesOldPathAndCookies 入口轮换后:旧入口路径不再被识别
// (落回伪装页)、旧 cookie 全部失效(世代号不符)、新入口 + 新口令可正常握手。
//
// 这是入口泄漏时的应急动作,所以必须保证"换了门 = 旧凭证全废",而不是只换了
// URL 外观、让已泄露的 cookie 继续畅通。
func TestGateRotateInvalidatesOldPathAndCookies(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())

	// 旧入口握手,拿到 cookie。
	form := url.Values{"password": {"testtoken1234567890ab"}}
	req := httptest.NewRequest(http.MethodPost, g.path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var oldCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == gateCookieName {
			oldCookie = c
		}
	}
	if oldCookie == nil {
		t.Fatal("no gate cookie issued before rotation")
	}
	oldPath := g.path

	// 轮换。
	newPath, err := g.rotate()
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if newPath == oldPath {
		t.Fatal("rotation did not change the entrance path")
	}
	if !strings.HasPrefix(newPath, "/g-") {
		t.Fatalf("unexpected rotated path %q", newPath)
	}

	// 旧 cookie 失效 → 落回伪装页。
	reqOld := httptest.NewRequest(http.MethodGet, "/", nil)
	reqOld.AddCookie(oldCookie)
	recOld := httptest.NewRecorder()
	h.ServeHTTP(recOld, reqOld)
	if !bytes.Equal(recOld.Body.Bytes(), decoyPage) {
		t.Fatal("old cookie still valid after rotation")
	}

	// 旧入口路径不再是入口(落回伪装页)。
	recOldPath := httptest.NewRecorder()
	h.ServeHTTP(recOldPath, httptest.NewRequest(http.MethodGet, oldPath, nil))
	if !bytes.Equal(recOldPath.Body.Bytes(), decoyPage) {
		t.Fatal("old entrance path still served after rotation")
	}

	// 旧口令失效。
	formOld := url.Values{"password": {"testtoken1234567890ab"}}
	reqOldPwd := httptest.NewRequest(http.MethodPost, newPath, strings.NewReader(formOld.Encode()))
	reqOldPwd.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOldPwd := httptest.NewRecorder()
	h.ServeHTTP(recOldPwd, reqOldPwd)
	if !bytes.Equal(recOldPwd.Body.Bytes(), decoyPage) {
		t.Fatal("old password still accepted after rotation")
	}

	// 新口令可用,并签出新世代 cookie。
	newToken := strings.TrimPrefix(strings.TrimPrefix(newPath, "/"), "g-")
	formNew := url.Values{"password": {newToken}}
	reqNew := httptest.NewRequest(http.MethodPost, newPath, strings.NewReader(formNew.Encode()))
	reqNew.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recNew := httptest.NewRecorder()
	h.ServeHTTP(recNew, reqNew)
	if recNew.Code != http.StatusSeeOther {
		t.Fatalf("new password rejected: code=%d", recNew.Code)
	}
	var newCookie *http.Cookie
	for _, c := range recNew.Result().Cookies() {
		if c.Name == gateCookieName {
			newCookie = c
		}
	}
	if newCookie == nil {
		t.Fatal("no cookie issued for the rotated entrance")
	}
	reqPass := httptest.NewRequest(http.MethodGet, "/", nil)
	reqPass.AddCookie(newCookie)
	recPass := httptest.NewRecorder()
	h.ServeHTTP(recPass, reqPass)
	if recPass.Body.String() != "INNER-REACHED" {
		t.Fatalf("new cookie not accepted: %q", recPass.Body.String())
	}
}

// TestGateStatusNeverExposesToken 状态投影里绝不能出现口令明文。
//
// 默认配置下口令 = 路径去掉 "g-" 前缀,所以只要响应体里出现 path,就等于
// 交出了口令——这就是"路径只对 admin 下发、口令字段恒为空"这条规则的原因。
func TestGateStatusNeverExposesToken(t *testing.T) {
	g := newTestGate()
	g.dataDir = t.TempDir()

	st := g.status(true)
	if !st.Enabled {
		t.Fatal("status should report enabled")
	}
	if st.TokenExposed {
		t.Fatal("token_exposed must always be false")
	}
	if !st.TokenEqualsPath {
		t.Fatal("default gate: token should equal the path token")
	}
	if st.HasCustomToken {
		t.Fatal("default gate has no separate token")
	}
	// 序列化后不得出现 token 字段名,也不得出现口令明文。
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if strings.Contains(body, `"token"`) {
		t.Fatalf("status payload contains a token field: %s", body)
	}
	if !strings.Contains(body, "/g-testtoken1234567890ab") {
		t.Fatalf("admin status should include the path: %s", body)
	}

	// 非 admin 视角:不含路径。
	stAnon := g.status(false)
	if stAnon.Path != "" {
		t.Fatalf("non-admin status leaked the path: %q", stAnon.Path)
	}
	b2, _ := json.Marshal(stAnon)
	if strings.Contains(string(b2), "testtoken1234567890ab") {
		t.Fatalf("non-admin status leaks the token: %s", string(b2))
	}
}

// TestGateStatusHidesSeparateCustomToken 配置了【独立口令】(WSARTEX_GATE_TOKEN,
// 与入口路径不同)时,连 admin 的状态响应里也不能出现口令明文。
//
// 这是 token_equals_path 那个场景的对照:当口令就是路径 token 时,admin 看到
// 路径=看到口令,这是设计内的(admin 本来就是操作者);但独立口令的场景下,
// 路径与口令毫无关系,响应里绝不能顺带把口令捎出来。
func TestGateStatusHidesSeparateCustomToken(t *testing.T) {
	g := newGate("/g-customentrance123", "super-secret-passphrase", []byte("0123456789abcdef0123456789abcdef"), time.Hour)
	st := g.status(true)
	if st.HasCustomToken != true {
		t.Fatal("expected has_custom_token to be true")
	}
	if st.TokenEqualsPath {
		t.Fatal("token should not equal the path token")
	}
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), "super-secret-passphrase") {
		t.Fatalf("status payload leaks the custom token plaintext: %s", string(b))
	}
	if !strings.Contains(string(b), "/g-customentrance123") {
		t.Fatalf("admin status should include the path: %s", string(b))
	}
}

// TestGateEpochPersistsAcrossRestart 轮换过的世代号必须跨重启保持。
//
// 漏洞场景:世代号只存在内存里,重启归 0 → 走"从未轮换"的 legacy 兼容分支
// → 旧格式的两段式 cookie 被重新接受 → "入口泄漏后换门 + 旧凭证全废"的
// 保证在重启后破掉。所以 epoch 要落盘。
func TestGateEpochPersistsAcrossRestart(t *testing.T) {
	dataDir := t.TempDir()
	keyDir := t.TempDir()

	// 第一次启动:门控开启,epoch=0。
	t.Setenv("WSARTEX_GATE", "on")
	t.Setenv("WSARTEX_GATE_PATH", "/g-persisttest")
	t.Setenv("WSARTEX_GATE_TOKEN", "")
	g, err := NewGate("0.0.0.0:8787", dataDir, keyDir)
	if err != nil || g == nil {
		t.Fatalf("NewGate: gate=%v err=%v", g, err)
	}
	if g.currentEpoch() != 0 {
		t.Fatalf("fresh gate epoch = %d, want 0", g.currentEpoch())
	}

	// 轮换一次 → epoch=1,并落盘。
	if _, err := g.rotate(); err != nil {
		t.Fatal(err)
	}
	if g.currentEpoch() != 1 {
		t.Fatalf("epoch after rotate = %d, want 1", g.currentEpoch())
	}
	ep, err := os.ReadFile(filepath.Join(dataDir, gateEpochFile))
	if err != nil {
		t.Fatalf("epoch file not written: %v", err)
	}
	if strings.TrimSpace(string(ep)) != "1" {
		t.Fatalf("epoch file content = %q, want 1", strings.TrimSpace(string(ep)))
	}

	// 重启:重新 NewGate,epoch 必须仍是 1(不能归 0)。
	g2, err := NewGate("0.0.0.0:8787", dataDir, keyDir)
	if err != nil || g2 == nil {
		t.Fatalf("restart NewGate: gate=%v err=%v", g2, err)
	}
	if g2.currentEpoch() != 1 {
		t.Fatalf("epoch after restart = %d, want 1 (rotation must be remembered)", g2.currentEpoch())
	}

	// 重启后旧格式两段式 cookie 仍应作废。
	exp := time.Now().Add(time.Hour).Unix()
	mac := hmac.New(sha256.New, g2.key)
	fmt.Fprintf(mac, "gate|%d", exp)
	legacy := fmt.Sprintf("%d.%s", exp, hex.EncodeToString(mac.Sum(nil)))
	if g2.validCookie(legacy) {
		t.Fatal("legacy cookie revived after restart — rotation was forgotten")
	}
}

// TestGateCookieLegacyFormatStillValid 老版本的两段式 cookie(exp.hmac)在未
// 轮换(epoch=0)时仍然有效——升级不能把所有人踢下线。
func TestGateCookieLegacyFormatStillValid(t *testing.T) {
	g := newTestGate()
	exp := time.Now().Add(time.Hour).Unix()
	mac := hmac.New(sha256.New, g.key)
	fmt.Fprintf(mac, "gate|%d", exp)
	legacy := fmt.Sprintf("%d.%s", exp, hex.EncodeToString(mac.Sum(nil)))
	if !g.validCookie(legacy) {
		t.Fatal("legacy two-part cookie rejected before any rotation")
	}
	// 轮换后世代号变为 1,两段式 cookie 作废。
	if _, err := g.rotate(); err != nil {
		t.Fatal(err)
	}
	if g.validCookie(legacy) {
		t.Fatal("legacy cookie must be rejected after rotation")
	}
}

// TestGateC2ExemptFromGate /c2/ 回连面必须在门控之前豁免——被控端没有门控
// cookie,否则永远拿不到指令(这是回归防线)。
func TestGateC2ExemptFromGate(t *testing.T) {
	g := newTestGate()
	h := g.wrap(innerReached())
	for _, p := range []string{"/c2/clients", "/c2/tasks"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Body.String() != "INNER-REACHED" {
			t.Fatalf("%s: c2 face must bypass the gate", p)
		}
	}
}

// TestGateOffPassthrough 门控关闭(nil Gate)时一切直通。
func TestGateOffPassthrough(t *testing.T) {
	var g *Gate
	h := g.wrap(innerReached())
	for _, p := range []string{"/", "/api/health", "/anything"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Body.String() != "INNER-REACHED" {
			t.Fatalf("%s: gate=off did not pass through", p)
		}
	}
}

// TestNewGateResolution 环境变量与监听地址的开关解析 + 入口文件落盘。
func TestNewGateResolution(t *testing.T) {
	dataDir := t.TempDir()
	keyDir := t.TempDir()

	// 显式关闭优先于非 loopback 默认开启。
	t.Setenv("WSARTEX_GATE", "off")
	g, err := NewGate("0.0.0.0:8787", dataDir, keyDir)
	if err != nil || g != nil {
		t.Fatalf("WSARTEX_GATE=off: gate=%v err=%v", g, err)
	}

	// loopback 默认关闭。
	t.Setenv("WSARTEX_GATE", "")
	g, err = NewGate("127.0.0.1:8787", dataDir, keyDir)
	if err != nil || g != nil {
		t.Fatalf("loopback default: gate=%v err=%v", g, err)
	}

	// 非 loopback 默认开启,随机 /g- 入口,落盘 gate.path 与 gate.key。
	g, err = NewGate("0.0.0.0:8787", dataDir, keyDir)
	if err != nil || g == nil {
		t.Fatalf("non-loopback default: gate=%v err=%v", g, err)
	}
	if !strings.HasPrefix(g.path, "/g-") || len(g.path) < 3+16 {
		t.Fatalf("unexpected gate path %q", g.path)
	}
	if g.token != strings.TrimPrefix(g.path, "/g-") {
		t.Fatalf("default token should equal the path token: %q vs %q", g.token, g.path)
	}
	pf, err := os.ReadFile(filepath.Join(dataDir, gatePathFilename))
	if err != nil || strings.TrimSpace(string(pf)) != g.path {
		t.Fatalf("gate.path file: %q err=%v", pf, err)
	}
	kf, err := os.ReadFile(filepath.Join(keyDir, gateKeyFilename))
	if err != nil || len(strings.TrimSpace(string(kf))) < 32 {
		t.Fatalf("gate.key file: len=%d err=%v", len(kf), err)
	}

	// 显式入口路径与口令。
	t.Setenv("WSARTEX_GATE_PATH", "/custom-entrance")
	t.Setenv("WSARTEX_GATE_TOKEN", "s3cret")
	g, err = NewGate("127.0.0.1:8787", dataDir, keyDir) // WSARTEX_GATE 未设 → loopback 默认关?显式 PATH 不算开关
	if err != nil {
		t.Fatal(err)
	}
	if g != nil {
		t.Fatal("explicit path alone must not force-enable the gate on loopback")
	}
	t.Setenv("WSARTEX_GATE", "on")
	g, err = NewGate("127.0.0.1:8787", dataDir, keyDir)
	if err != nil || g == nil {
		t.Fatalf("WSARTEX_GATE=on: gate=%v err=%v", g, err)
	}
	if g.path != "/custom-entrance" || g.token != "s3cret" {
		t.Fatalf("explicit path/token not honored: %q %q", g.path, g.token)
	}
	// 密钥复用:两次 NewGate 用同一 keyDir,cookie 可互相验证。
	g2, err := NewGate("127.0.0.1:8787", dataDir, keyDir)
	if err != nil || g2 == nil {
		t.Fatalf("second NewGate: %v", err)
	}
	if !g2.validCookie(g.signCookie()) {
		t.Fatal("gate key not reused across NewGate calls")
	}
}
