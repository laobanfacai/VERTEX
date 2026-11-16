// Package proxycore embeds and supervises a mihomo (clash.meta) proxy core.
//
// VERTEX's own egress is net/http based and can only speak http/https/socks5
// upstream (see traffic.ValidateProxyURL). A share-link subscription, however,
// carries nodes in protocols Go cannot dial directly (vless/ss/vmess/trojan/
// hysteria2/wireguard/…). mihomo parses the whole subscription, health-checks
// every node, auto-refreshes on an interval, and exposes a single local mixed
// (socks5+http) inbound. VERTEX then points its global egress proxy at that
// local inbound and lets mihomo own node selection and failover.
//
// The amd64 core binary is embedded (gzipped) and extracted on first start, so a
// deploy ships the core with the main binary — no separate install on the VPS.
package proxycore

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed mihomo-linux-amd64.gz
var mihomoGz []byte

// coreVersion marks the embedded binary; a mismatch re-extracts on start so an
// upgraded release replaces a stale on-disk copy.
const coreVersion = "mihomo-1.19.34"

// Subscription is one share-link subscription URL mihomo ingests as a provider.
type Subscription struct {
	ID      int64
	Name    string
	URL     string
	Enabled bool
}

// Settings tune the generated mihomo config.
type Settings struct {
	MixedPort       int    // local mixed (socks5+http) inbound
	CtlPort         int    // external-controller port (127.0.0.1 only)
	PullIntervalS   int    // provider auto-refresh seconds (subscription auto-pull)
	HealthIntervalS int    // url-test health-check seconds
	TestURL         string // health-check / url-test probe URL
}

func (s Settings) withDefaults() Settings {
	if s.MixedPort == 0 {
		s.MixedPort = 7899
	}
	if s.CtlPort == 0 {
		s.CtlPort = 9099
	}
	if s.PullIntervalS == 0 {
		s.PullIntervalS = 1800 // 30 min
	}
	if s.HealthIntervalS == 0 {
		s.HealthIntervalS = 300 // 5 min
	}
	if strings.TrimSpace(s.TestURL) == "" {
		s.TestURL = "http://www.gstatic.com/generate_204"
	}
	return s
}

// EffectiveIntervals returns the settings with defaults applied, so callers in
// other packages can read the real health-check / pull cadence that a Start or
// Reload would use.
func (s Settings) EffectiveIntervals() Settings { return s.withDefaults() }

// Core supervises one mihomo process and talks to its RESTful controller.
type Core struct {
	mu      sync.Mutex
	dir     string // <dataDir>/proxycore
	binPath string
	cmd     *exec.Cmd
	set     Settings
	running bool
	secret  string

	// watchdog state: when the process dies while `desired` is still true
	// (i.e. not via Stop), relaunch it from the last-known subs/settings.
	desired  bool
	lastSubs []Subscription
	restarts int

	// per-node traffic accounting (see traffic.go)
	trafMu      sync.Mutex
	nodeUp      map[string]int64
	nodeDown    map[string]int64
	connUp      map[string]int64
	connDown    map[string]int64
	samplerStop chan struct{}
}

// New builds a Core rooted at <dataDir>/proxycore. Nothing is extracted or
// started until Start.
func New(dataDir string) *Core {
	dir := filepath.Join(dataDir, "proxycore")
	return &Core{dir: dir, binPath: filepath.Join(dir, "mihomo")}
}

// LocalProxyURL is the upstream VERTEX points its global egress at while the
// core runs. The mixed inbound serves both socks5 and http.
func (c *Core) LocalProxyURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	port := c.set.MixedPort
	if port == 0 {
		port = 7899
	}
	return fmt.Sprintf("socks5://127.0.0.1:%d", port)
}

// Running reports whether the supervised process is up.
func (c *Core) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

func (c *Core) ensureBinary() error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	verFile := filepath.Join(c.dir, ".coreversion")
	if cur, err := os.ReadFile(verFile); err == nil && strings.TrimSpace(string(cur)) == coreVersion {
		if st, err := os.Stat(c.binPath); err == nil && st.Size() > 0 {
			return nil
		}
	}
	zr, err := gzip.NewReader(bytes.NewReader(mihomoGz))
	if err != nil {
		return fmt.Errorf("解压代理核失败: %w", err)
	}
	defer zr.Close()
	tmp := c.binPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, zr); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, c.binPath); err != nil {
		return err
	}
	_ = os.Chmod(c.binPath, 0o755)
	_ = os.WriteFile(verFile, []byte(coreVersion), 0o644)
	return nil
}

// Start extracts the binary (if needed), writes the config from the given
// subscriptions and settings, and launches the process. With no enabled
// subscription it is a no-op: there is nothing to proxy through.
func (c *Core) Start(subs []Subscription, set Settings) error {
	enabled := enabledSubs(subs)
	if len(enabled) == 0 {
		return fmt.Errorf("没有已启用的订阅，代理核无需启动")
	}
	if err := c.ensureBinary(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.secret == "" {
		c.secret = randSecret()
	}
	set = set.withDefaults()
	c.set = set
	c.desired = true
	c.lastSubs = append(c.lastSubs[:0], enabled...)
	if err := c.writeConfigLocked(enabled, set); err != nil {
		return err
	}
	if c.running && c.cmd != nil {
		// Already up: hot-reload the config instead of restarting.
		c.mu.Unlock()
		err := c.reloadConfig()
		c.mu.Lock()
		return err
	}
	cmd := exec.Command(c.binPath, "-d", c.dir, "-f", filepath.Join(c.dir, "config.yaml"))
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动代理核失败: %w", err)
	}
	c.cmd = cmd
	c.running = true
	c.startSampler()
	go func() { _ = cmd.Wait(); c.markStopped(cmd) }()
	return nil
}

func (c *Core) markStopped(cmd *exec.Cmd) {
	c.mu.Lock()
	if c.cmd != cmd {
		c.mu.Unlock()
		return
	}
	c.running = false
	c.cmd = nil
	// Unexpected exit while still desired up → supervise a restart.
	relaunch := c.desired
	subs := append([]Subscription(nil), c.lastSubs...)
	set := c.set
	if relaunch {
		c.restarts++
	}
	n := c.restarts
	c.mu.Unlock()
	if !relaunch || len(subs) == 0 {
		return
	}
	go func() {
		// Exponential-ish backoff capped at 30s so a crash-loop does not spin.
		d := time.Duration(n) * 2 * time.Second
		if d > 30*time.Second {
			d = 30 * time.Second
		}
		time.Sleep(d)
		c.mu.Lock()
		stillDesired := c.desired && !c.running
		c.mu.Unlock()
		if !stillDesired {
			return
		}
		if err := c.Start(subs, set); err != nil {
			log.Printf("[proxycore] 守护重启失败(第%d次): %v", n, err)
			return
		}
		log.Printf("[proxycore] 进程异常退出，已守护重启(第%d次)", n)
	}()
}

// Stop terminates the process if running.
func (c *Core) Stop() {
	c.mu.Lock()
	cmd := c.cmd
	c.cmd = nil
	c.running = false
	c.desired = false // deliberate stop: suppress watchdog relaunch
	c.stopSampler()
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
}

// Reload rewrites the config from the current subscriptions and applies it
// without dropping the process (when running) or starts it (when not).
func (c *Core) Reload(subs []Subscription, set Settings) error {
	c.mu.Lock()
	running := c.running
	c.mu.Unlock()
	if !running {
		return c.Start(subs, set)
	}
	enabled := enabledSubs(subs)
	if len(enabled) == 0 {
		c.Stop()
		return nil
	}
	c.mu.Lock()
	set = set.withDefaults()
	c.set = set
	err := c.writeConfigLocked(enabled, set)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	return c.reloadConfig()
}

func (c *Core) writeConfigLocked(subs []Subscription, set Settings) error {
	yaml := renderConfig(subs, set, c.secret)
	if err := os.MkdirAll(filepath.Join(c.dir, "providers"), 0o755); err != nil {
		return err
	}
	// config.yaml embeds subscription URLs (which carry tokens); keep it owner-only.
	return os.WriteFile(filepath.Join(c.dir, "config.yaml"), []byte(yaml), 0o600)
}

// ---- controller client ----------------------------------------------------

func (c *Core) ctlBase() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d", c.set.CtlPort)
}

func (c *Core) ctlDo(ctx context.Context, method, path string, body any) (*http.Response, error) {
	c.mu.Lock()
	secret := c.secret
	port := c.set.CtlPort
	c.mu.Unlock()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	cl := &http.Client{Timeout: 20 * time.Second}
	return cl.Do(req)
}

func (c *Core) reloadConfig() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Wait briefly for the controller to accept connections on a fresh start.
	if err := c.waitController(ctx); err != nil {
		return err
	}
	resp, err := c.ctlDo(ctx, http.MethodPut, "/configs?force=true",
		map[string]any{"path": filepath.Join(c.dir, "config.yaml")})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("代理核重载配置失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Core) waitController(ctx context.Context) error {
	c.mu.Lock()
	port := c.set.CtlPort
	c.mu.Unlock()
	addr := net.JoinHostPort("127.0.0.1", fmt.Sprintf("%d", port))
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("代理核控制端口未就绪")
}

// NodeStatus is one node's liveness as mihomo reports it.
type NodeStatus struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	DelayMS int    `json:"delay_ms"` // latest health-check latency; 0 = failed/untested
	Alive   bool   `json:"alive"`
	Current bool   `json:"current"` // the node AUTO is currently using
}

type ctlProxy struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	Alive   bool     `json:"alive"`
	History []struct {
		Time  string `json:"time"`
		Delay int    `json:"delay"`
	} `json:"history"`
}

type ctlProxies struct {
	Proxies map[string]ctlProxy `json:"proxies"`
}

// ctlProviders mirrors GET /providers/proxies. Unlike the flat /proxies view,
// provider entries here carry each node's live alive flag and delay history —
// /proxies lists the group members by name but without their health state.
type ctlProviders struct {
	Providers map[string]struct {
		VehicleType string     `json:"vehicleType"`
		Proxies     []ctlProxy `json:"proxies"`
	} `json:"providers"`
}

func lastDelay(p ctlProxy) int {
	if n := len(p.History); n > 0 {
		return p.History[n-1].Delay
	}
	return 0
}

// Nodes returns the AUTO group's members with their latest health-check latency,
// sorted alive-first by latency. This is the "测活" view.
func (c *Core) Nodes(ctx context.Context) ([]NodeStatus, string, error) {
	// The node liveness (alive flag + delay history) lives under the provider
	// view; the flat /proxies view only lists group members by name without
	// health state. So read health from /providers/proxies and the currently
	// selected node from the AUTO group in /proxies.
	current := ""
	if resp, err := c.ctlDo(ctx, http.MethodGet, "/proxies", nil); err == nil {
		func() {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var data ctlProxies
				if json.NewDecoder(resp.Body).Decode(&data) == nil {
					if auto, ok := data.Proxies["AUTO"]; ok {
						current = auto.Now
					}
				}
			}
		}()
	}

	resp, err := c.ctlDo(ctx, http.MethodGet, "/providers/proxies", nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("读取节点失败 HTTP %d", resp.StatusCode)
	}
	var data ctlProviders
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, "", err
	}
	var out []NodeStatus
	seen := map[string]bool{}
	for _, prov := range data.Providers {
		if prov.VehicleType != "HTTP" { // only subscription providers, not built-in groups
			continue
		}
		for _, p := range prov.Proxies {
			if p.Name == "" || seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			delay := lastDelay(p)
			out = append(out, NodeStatus{
				Name:    p.Name,
				Type:    p.Type,
				DelayMS: delay,
				Alive:   p.Alive,
				Current: p.Name == current,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Alive != out[j].Alive {
			return out[i].Alive
		}
		if out[i].Alive {
			return out[i].DelayMS < out[j].DelayMS
		}
		return out[i].Name < out[j].Name
	})
	return out, current, nil
}

// HealthCheckAll triggers an immediate health-check of every provider's nodes
// (force "测活" now, independent of the periodic interval).
func (c *Core) HealthCheckAll(ctx context.Context, subCount int) error {
	// mihomo exposes a group-level delay test that re-probes the url-test members.
	c.mu.Lock()
	test := c.set.TestURL
	c.mu.Unlock()
	if test == "" {
		test = "http://www.gstatic.com/generate_204"
	}
	path := "/group/AUTO/delay?url=" + test + "&timeout=5000"
	resp, err := c.ctlDo(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("测活失败 HTTP %d", resp.StatusCode)
	}
	return nil
}

// RefreshProviders forces every subscription provider to re-fetch now
// (manual "拉取最新").
func (c *Core) RefreshProviders(ctx context.Context, subs []Subscription) error {
	var firstErr error
	for i := range enabledSubs(subs) {
		name := fmt.Sprintf("sub%d", i)
		resp, err := c.ctlDo(ctx, http.MethodPut, "/providers/proxies/"+name, nil)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		resp.Body.Close()
	}
	return firstErr
}

// Rotate moves AUTO off its current node after a block is detected: it picks the
// fastest alive node other than the current one and pins SELECT to it. Returns
// the node now in use. When only one node is alive it just re-tests.
func (c *Core) Rotate(ctx context.Context) (string, error) {
	nodes, current, err := c.Nodes(ctx)
	if err != nil {
		return "", err
	}
	var next string
	for _, n := range nodes {
		if n.Alive && n.Name != current {
			next = n.Name
			break
		}
	}
	if next == "" {
		// Nothing better to switch to; force a re-test so dead nodes drop out.
		_ = c.HealthCheckAll(ctx, 0)
		return current, nil
	}
	// Pin SELECT to the chosen node so the very next request leaves the blocked one.
	resp, err := c.ctlDo(ctx, http.MethodPut, "/proxies/SELECT", map[string]any{"name": next})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("切换节点失败 HTTP %d", resp.StatusCode)
	}
	return next, nil
}

// SelectAuto restores SELECT to the AUTO url-test group (fastest-wins).
func (c *Core) SelectAuto(ctx context.Context) error {
	resp, err := c.ctlDo(ctx, http.MethodPut, "/proxies/SELECT", map[string]any{"name": "AUTO"})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func enabledSubs(subs []Subscription) []Subscription {
	var out []Subscription
	for _, s := range subs {
		if s.Enabled && strings.TrimSpace(s.URL) != "" {
			out = append(out, s)
		}
	}
	return out
}

func randSecret() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "wsartex-core"
	}
	return hex.EncodeToString(b)
}
