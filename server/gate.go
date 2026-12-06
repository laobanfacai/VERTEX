// 反测绘伪装门控(F14):未通过门控的请求拿不到任何 WSARTEX 特征——静态 SPA、
// /api/*、SSE、favicon、错误页一律返回逐字节固定的假 nginx 默认欢迎页。
// 门控是隐匿层,包在 Handler() 最外层(requireAuth 之前);过了门控一切照旧,
// JWT 仍是认证层,两道互不替代。隐匿 ≠ 认证:入口 URL 泄漏即失效,只挡自动化
// 指纹匹配(fofa/shodan/quake),不挡定向攻击。
package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	gatePathFilename = "gate.path"  // dataDir 下,0600,记录当前入口路径
	gateEpochFile    = "gate.epoch" // dataDir 下,0600,记录 cookie 世代号(跨重启保持)
	gateKeyFilename  = "gate.key"   // keyDir 下(与 jwt.key 同处,工作区外),0600
	gateCookieName   = "wsartex_gate"
	defaultGateTTL   = 7 * 24 * time.Hour
	gateRateLimit    = 10 // 每 IP 每分钟口令尝试上限
	gateRateWindow   = time.Minute
)

// decoyPage 是逐字节固定的伪装响应体,与真实 nginx 默认欢迎页一致。伪装响应
// 必须固定——不固定的伪装本身就成了新指纹。所有未过门控的请求(含错误口令、
// 错误路径、/api/*)都返回这一份,逐字节一致,防枚举。
var decoyPage = []byte(`<!DOCTYPE html>
<html>
<head>
<title>Welcome to nginx!</title>
<style>
html { color-scheme: light dark; }
body { width: 35em; margin: 0 auto;
font-family: Tahoma, Verdana, Arial, sans-serif; }
</style>
</head>
<body>
<h1>Welcome to nginx!</h1>
<p>If you see this page, the nginx web server is successfully installed and
working. Further configuration is required.</p>

<p>For online documentation and support please refer to
<a href="http://nginx.org/">nginx.org</a>.<br/>
Commercial support is available at
<a href="http://nginx.com/">nginx.com</a>.</p>

<p><em>Thank you for using nginx.</em></p>
</body>
</html>
`)

// gateLoginPage 是门禁页:极简纯 HTML、无外链资源、title 不含 artex。
// action="" 提交回当前 URL,页面字节与入口路径解耦。
var gateLoginPage = []byte(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Access</title>
<style>
body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center; background: #f5f5f5; font-family: Tahoma, Verdana, Arial, sans-serif; }
form { background: #fff; padding: 2em; border: 1px solid #ddd; border-radius: 4px; }
input { padding: .5em; width: 16em; border: 1px solid #ccc; border-radius: 3px; }
button { padding: .5em 1em; margin-left: .5em; border: 1px solid #ccc; border-radius: 3px; background: #fff; cursor: pointer; }
</style>
</head>
<body>
<form method="post" action="">
<input type="password" name="password" autocomplete="off" autofocus>
<button type="submit">Enter</button>
</form>
</body>
</html>
`)

// Gate 是伪装门控。path 为随机入口(默认 /g-<token>),token 为握手口令,
// key 为 cookie 的 HMAC-SHA256 签名密钥。
type Gate struct {
	path    string
	token   string
	key     []byte
	ttl     time.Duration
	limiter *ipRateLimiter

	// mu 保护 path/token/epoch 的运行时替换(入口轮换)。wrap 的读路径每请求一次,
	// 所以用 RWMutex 而不是每请求独占写锁。
	mu sync.RWMutex

	// dataDir/keyDir 记录入口路径与签名密钥的落盘位置,供状态面板展示与入口
	// 轮换时复用同一套落盘逻辑(不另起一套写盘代码)。
	dataDir string
	keyDir  string

	// epoch 是 cookie 签名的"世代"号。入口轮换时自增:旧世代签发的 cookie
	// 立刻失效。为什么要这个:cookie 签名里只有过期时间+HMAC,不含入口路径,
	// 所以只换了入口路径的话,已经拿到 cookie 的人照样畅通——入口泄漏想"换门"
	// 时这等于没换。带上世代号后,轮换 = 换门 + 旧凭证全部失效。
	epoch uint64
}

// NewGate 按环境变量与监听地址解析门控配置;返回 (nil, nil) 表示门控关闭。
//
//	WSARTEX_GATE        off/0/false 关闭,on/1/true 强制开启;未设置时按监听地址
//	                  自动判定:loopback → 关,非 loopback → 开并打日志提示。
//	WSARTEX_GATE_PATH   显式指定入口路径;未设置时生成 /g-<16 字节随机 token>。
//	WSARTEX_GATE_TOKEN  握手口令;未设置时 = 入口路径的随机 token 本身
//	                  ("知道入口即能进")。
//	WSARTEX_GATE_TTL_HOURS  cookie 有效期(小时),默认 168(7 天)。
//
// 启用时入口路径写入 dataDir/gate.path(0600)并在启动日志打印一次。
func NewGate(addr, dataDir, keyDir string) (*Gate, error) {
	enabled, explicit := gateEnabled(addr)
	if !enabled {
		if explicit {
			log.Printf("[gate] WSARTEX_GATE=off — 伪装门控已关闭")
		}
		return nil, nil
	}
	if !explicit {
		log.Printf("[gate] 监听地址 %s 非 loopback,伪装门控默认开启(WSARTEX_GATE=off 可关闭)", addr)
	}

	path := strings.TrimSpace(os.Getenv("WSARTEX_GATE_PATH"))
	if path == "" {
		// 入口路径持久化:优先复用 gate.path 里已存的(重启不换地址,书签不失效);
		// 仅首次或文件缺失时生成新随机路径(UX 欠账修复——原来每次重启都重随机)。
		if prev, err := os.ReadFile(filepath.Join(dataDir, gatePathFilename)); err == nil {
			if p := strings.TrimSpace(string(prev)); strings.HasPrefix(p, "/g-") {
				path = p
			}
		}
	}
	if path == "" {
		tok, err := randomGateToken(16) // 16 字节 → 22 个 URL-safe 字符
		if err != nil {
			return nil, fmt.Errorf("generate gate path: %w", err)
		}
		path = "/g-" + tok
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	token := strings.TrimSpace(os.Getenv("WSARTEX_GATE_TOKEN"))
	if token == "" {
		token = strings.TrimPrefix(strings.TrimPrefix(path, "/"), "g-")
	}

	ttl := defaultGateTTL
	if v := strings.TrimSpace(os.Getenv("WSARTEX_GATE_TTL_HOURS")); v != "" {
		if h, err := strconv.Atoi(v); err == nil && h > 0 {
			ttl = time.Duration(h) * time.Hour
		}
	}

	key, err := loadOrCreateGateKey(keyDir)
	if err != nil {
		return nil, err
	}
	g := newGate(path, token, key, ttl)
	g.dataDir = dataDir
	g.keyDir = keyDir
	// 世代号必须跨重启保持:否则"轮换过入口"这件事在重启后就忘了,旧格式
	// 两段式 cookie 会被重新接受(epoch 归 0 → 走 legacy 兼容分支),
	// 入口泄漏后"换门 + 旧凭证全废"的保证就破了个洞。
	g.epoch = loadGateEpoch(dataDir)

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("data dir: %w", err)
	}
	pf := filepath.Join(dataDir, gatePathFilename)
	if err := os.WriteFile(pf, []byte(path+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write gate path file: %w", err)
	}
	log.Printf("[gate] 伪装门控已启用,入口路径: %s (已写入 %s,cookie 有效期 %s)", path, pf, ttl)
	return g, nil
}

// loadGateEpoch 读取落盘的 cookie 世代号;没有或损坏时从 1 起步
// (而不是 0 —— 0 是"从未轮换"的语义,只有全新安装才该是 0)。
func loadGateEpoch(dataDir string) uint64 {
	b, err := os.ReadFile(filepath.Join(dataDir, gateEpochFile))
	if err != nil {
		return 0
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		log.Printf("[gate] gate.epoch 解析失败,按未轮换处理: %v", err)
		return 0
	}
	return n
}

// saveGateEpoch 把当前世代号落盘。
func saveGateEpoch(dataDir string, epoch uint64) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	p := filepath.Join(dataDir, gateEpochFile)
	return os.WriteFile(p, []byte(strconv.FormatUint(epoch, 10)+"\n"), 0o600)
}

// newGate 直接构造一个 Gate(配置解析见 NewGate);测试也用它。
func newGate(path, token string, key []byte, ttl time.Duration) *Gate {
	return &Gate{
		path:    path,
		token:   token,
		key:     key,
		ttl:     ttl,
		limiter: &ipRateLimiter{hits: map[string][]time.Time{}, limit: gateRateLimit, window: gateRateWindow},
	}
}

// gateEnabled 解析 WSARTEX_GATE;未设置时按监听地址自动判定。explicit 表示开关
// 来自显式配置而非自动判定。
func gateEnabled(addr string) (enabled, explicit bool) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WSARTEX_GATE"))) {
	case "off", "0", "false":
		return false, true
	case "on", "1", "true":
		return true, true
	}
	return !isLoopbackAddr(addr), false
}

// isLoopbackAddr 判定监听地址是否只绑回环。空 host(:8787)= 全网卡,不算回环。
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// randomGateToken 生成 n 字节 crypto/rand 随机数的 URL-safe base64(无填充)。
func randomGateToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// loadOrCreateGateKey 读取 keyDir/gate.key(与 jwt.key 同处,不放进可浏览的
// dataDir 工作区);首次运行生成 32 字符随机密钥并以 0600 持久化。
func loadOrCreateGateKey(keyDir string) ([]byte, error) {
	path := filepath.Join(keyDir, gateKeyFilename)
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return []byte(strings.TrimSpace(string(data))), nil
	}
	buf := make([]byte, 32)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(keyChars))))
		if err != nil {
			return nil, fmt.Errorf("generate gate key: %w", err)
		}
		buf[i] = keyChars[n.Int64()]
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		return nil, fmt.Errorf("write gate key: %w", err)
	}
	log.Printf("[gate] 新 gate key 已写入 %s", path)
	return buf, nil
}

// wrap 把门控包到 next 最外层。nil Gate(门控关闭)时直通。
func (g *Gate) wrap(next http.Handler) http.Handler {
	if g == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.RLock()
		gatePath := g.path
		g.mu.RUnlock()
		// /s/ 是受管暂存下载面(F13):目标机器用 curl/wget 拉文件,既没有门控
		// cookie 也没有 JWT——安全靠 24 字节随机 token 路径 + 每 token 限速 +
		// 一致性 404(stage.Manager.Download)。必须在门控【之前】豁免。
		if strings.HasPrefix(r.URL.Path, "/s/") {
			next.ServeHTTP(w, r)
			return
		}
		// /c2/ 是 C2 被控端回连面:植入体既没有门控 cookie 也没有 JWT——安全靠
		// client_id + 32 字节随机 key 的常量时间校验(c2.Manager.Authenticate)。
		// 与 /s/ 同理,必须在门控【之前】豁免,否则被控端永远拿不到指令。
		if strings.HasPrefix(r.URL.Path, "/c2/") {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == gatePath {
			switch r.Method {
			case http.MethodGet:
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(gateLoginPage)
			case http.MethodPost:
				g.handleLogin(w, r)
			default:
				writeDecoy(w)
			}
			return
		}
		if c, err := r.Cookie(gateCookieName); err == nil && g.validCookie(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		writeDecoy(w)
	})
}

// handleLogin 校验口令并下发签名 cookie。口令错误、限流命中与错误路径的响应
// 逐字节一致(都是伪装页),不给出任何枚举信号。
func (g *Gate) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || ip == "" {
		ip = r.RemoteAddr
	}
	if !g.limiter.allow(ip) {
		writeDecoy(w)
		return
	}
	if err := r.ParseForm(); err != nil ||
		subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(g.currentToken())) != 1 {
		writeDecoy(w)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     gateCookieName,
		Value:    g.signCookie(),
		Path:     "/",
		MaxAge:   int(g.ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS(r),
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// isHTTPS 判定当前请求是否经 TLS 到达(含前置反代终止 TLS 的场景),
// Secure 属性仅在 https 时设置。
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// GateStatus 是门控的只读状态投影(供管理端展示)。
//
// 安全约束:**绝不包含握手口令(token)明文**。默认配置下口令就等于入口路径去掉
// "g-" 前缀,所以把 path 原样下发等于把口令交出去——那会让"知道入口即可进门"
// 的隐匿前提退化成"任何拿到管理页的人都能进门"。因此:
//   - Path 只在带 path 的管理请求里下发,且该 API 限 admin;
//   - Token 字段恒为 false,响应体里根本没有口令字段;
//   - 口令与入口相同时用 token_equals_path 提示"该配独立口令了"。
type GateStatus struct {
	Enabled         bool     `json:"enabled"`
	Path            string   `json:"path"`              // 入口路径(仅 admin 可见)
	TokenExposed    bool     `json:"token_exposed"`     // 恒为 false——口令永不下发
	TokenEqualsPath bool     `json:"token_equals_path"` // 口令是否与入口路径同源
	HasCustomToken  bool     `json:"has_custom_token"`  // 是否配了独立口令(WSARTEX_GATE_TOKEN)
	TTLHours        int      `json:"ttl_hours"`         // cookie 有效期(小时)
	CookieName      string   `json:"cookie_name"`
	RateLimit       int      `json:"rate_limit"`      // 每 IP 每分钟口令尝试上限
	RateWindowSec   int      `json:"rate_window_sec"` // 限速窗口(秒)
	PathFile        string   `json:"path_file"`       // 入口路径落盘位置
	ExemptPaths     []string `json:"exempt_paths"`    // 门控豁免前缀(下载面/回连面)
}

// status 返回门控状态快照。includePath=false 时不返回入口路径
// (非 admin 调用路径)。
func (g *Gate) status(includePath bool) GateStatus {
	if g == nil {
		return GateStatus{
			Enabled:       false,
			CookieName:    gateCookieName,
			RateLimit:     gateRateLimit,
			RateWindowSec: int(gateRateWindow / time.Second),
			ExemptPaths:   []string{"/s/", "/c2/"},
		}
	}
	g.mu.RLock()
	path, token, ttl := g.path, g.token, g.ttl
	g.mu.RUnlock()
	// 路径里的 token 段 = 去掉前导 "/" 和 "g-" 前缀。与 NewGate 里
	// TrimPrefix(TrimPrefix(path, "/"), "g-") 的推导保持一致。
	pathToken := strings.TrimPrefix(strings.TrimPrefix(path, "/"), "g-")
	st := GateStatus{
		Enabled:         true,
		TokenExposed:    false, // 恒 false:口令永不下发
		TokenEqualsPath: token == pathToken,
		HasCustomToken:  token != pathToken,
		TTLHours:        int(ttl / time.Hour),
		CookieName:      gateCookieName,
		RateLimit:       gateRateLimit,
		RateWindowSec:   int(gateRateWindow / time.Second),
		ExemptPaths:     []string{"/s/", "/c2/"},
	}
	if includePath {
		st.Path = path
	}
	if g.dataDir != "" {
		st.PathFile = filepath.Join(g.dataDir, gatePathFilename)
	}
	return st
}

// rotate 生成新的入口路径与握手口令并落盘,并让所有旧 cookie 失效。
//
// 轮换只动隐匿层(入口 URL 与口令),不放宽任何安全闸门:JWT 认证、拦截规则、
// 审批、范围控制一律不变。审计留痕由调用方(API handler)负责。
func (g *Gate) rotate() (string, error) {
	if g == nil {
		return "", fmt.Errorf("门控未启用,无法轮换入口")
	}
	tok, err := randomGateToken(16)
	if err != nil {
		return "", fmt.Errorf("generate gate token: %w", err)
	}
	newPath := "/g-" + tok
	g.mu.Lock()
	g.path = newPath
	g.token = tok
	g.epoch++ // 旧世代 cookie 全部作废
	epoch := g.epoch
	g.mu.Unlock()
	if g.dataDir != "" {
		pf := filepath.Join(g.dataDir, gatePathFilename)
		if err := os.WriteFile(pf, []byte(newPath+"\n"), 0o600); err != nil {
			return newPath, fmt.Errorf("write gate path file: %w", err)
		}
		// 世代号落盘:重启后不能忘了"已经轮换过",否则旧格式 cookie 会被复活。
		if err := saveGateEpoch(g.dataDir, epoch); err != nil {
			return newPath, fmt.Errorf("write gate epoch file: %w", err)
		}
	}
	log.Printf("[gate] 入口已轮换: %s (旧入口与全部旧 cookie 立即失效)", newPath)
	return newPath, nil
}

// signCookie 签发 "exp.epoch.hmac" 形式的签名 cookie 值。
func (g *Gate) signCookie() string {
	exp := time.Now().Add(g.ttl).Unix()
	epoch := g.currentEpoch()
	mac := hmac.New(sha256.New, g.key)
	fmt.Fprintf(mac, "gate|%d|%d", exp, epoch)
	return fmt.Sprintf("%d.%d.%s", exp, epoch, hex.EncodeToString(mac.Sum(nil)))
}

// validCookie 校验签名、有效期与世代(常量时间比较)。
//
// cookie 形如 "exp.epoch.hmac"。旧版本签发的是 "exp.hmac" 两段式,这里按旧
// 签名算法("gate|<exp>")兼容解析——升级不能把所有人踢下线。但兼容只到"没
// 轮换过"为止:一旦轮换过(epoch>=1),两段式 cookie 一律作废(它没有世代号,
// 无法证明自己是当前这一代的凭证)。
func (g *Gate) validCookie(v string) bool {
	parts := strings.Split(v, ".")
	switch len(parts) {
	case 3:
	case 2:
		// 旧格式:只在从未轮换时有效。
		if g.currentEpoch() != 0 {
			return false
		}
	default:
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	mac := hmac.New(sha256.New, g.key)
	if len(parts) == 2 {
		// 旧签名算法:HMAC(key, "gate|<exp>")。
		fmt.Fprintf(mac, "gate|%d", exp)
		want, derr := hex.DecodeString(parts[1])
		if derr != nil {
			return false
		}
		return hmac.Equal(want, mac.Sum(nil))
	}
	var epoch uint64
	e, perr := strconv.ParseUint(parts[1], 10, 64)
	if perr != nil {
		return false
	}
	epoch = e
	if epoch != g.currentEpoch() {
		return false // 旧世代 cookie:入口轮换后作废
	}
	fmt.Fprintf(mac, "gate|%d|%d", exp, epoch)
	want, err := hex.DecodeString(parts[len(parts)-1])
	if err != nil {
		return false
	}
	return hmac.Equal(want, mac.Sum(nil))
}

// currentEpoch 读取当前 cookie 世代号。
func (g *Gate) currentEpoch() uint64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.epoch
}

// currentToken 读取当前握手口令。
func (g *Gate) currentToken() string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.token
}

// writeDecoy 写伪装响应:固定 nginx 欢迎页 + nginx 典型头(Go 默认不吐
// Server 头,这里主动补上)。所有未过门控的响应都必须走这里,保证逐字节一致。
func writeDecoy(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Server", "nginx")
	h.Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(decoyPage)
}

// ipRateLimiter 是内存版每 IP 固定窗口计数器(口令尝试限速用)。
type ipRateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
}

// allow 记录一次尝试并报告是否仍在限额内。
func (l *ipRateLimiter) allow(ip string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	// 防内存膨胀:IP 数异常多时整体清一次(限速语义不受影响,只影响极端攻击面)。
	if len(l.hits) > 100000 {
		l.hits = map[string][]time.Time{}
	}
	cutoff := now.Add(-l.window)
	kept := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.hits[ip] = kept
		return false
	}
	l.hits[ip] = append(kept, now)
	return true
}
