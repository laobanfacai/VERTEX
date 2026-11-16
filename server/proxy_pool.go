package server

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"wsartex/server/proxycore"
)

// 订阅代理池（§proxycore）的 Manager 侧编排。
//
// 一条订阅 = 一个分享链接。节点解析/测活/自动拉取/多节点选路全部交给内置 mihomo 核；本层
// 只负责：把启用的订阅喂给核、把全局出口指向核的本地入口、在 WAF 命中时让核切换节点。

// Interval bounds (seconds). Keep health-checks from hammering the controller and
// keep provider pulls from spamming the subscription host, while still allowing
// a snappy cadence for small pools.
const (
	minHealthIntervalS = 30
	maxHealthIntervalS = 3600
	minPullIntervalS   = 300
	maxPullIntervalS   = 86400
)

// proxyPoolIntervalS reads a persisted interval (seconds) for key, returning 0
// when unset or unparyable so the core's withDefaults() can fill it in.
func (m *Manager) proxyPoolIntervalS(key string) int {
	if m.pg == nil {
		return 0
	}
	raw, ok, err := m.pg.GetSetting(key)
	if err != nil || !ok {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// proxyPoolSettings reads the tunables from settings. Ports stay internal so
// they never collide with anything the user runs; the two intervals are
// user-configurable (0 → core default via withDefaults()).
func (m *Manager) proxyPoolSettings() proxycore.Settings {
	return proxycore.Settings{
		HealthIntervalS: m.proxyPoolIntervalS(settingProxyHealthInterval),
		PullIntervalS:   m.proxyPoolIntervalS(settingProxyPullInterval),
	}
}

// ProxyPoolIntervals returns the effective (post-default) health-check and
// subscription-pull intervals in seconds, for the settings UI.
func (m *Manager) ProxyPoolIntervals() (healthS, pullS int) {
	eff := m.proxyPoolSettings().EffectiveIntervals()
	return eff.HealthIntervalS, eff.PullIntervalS
}

// SetProxyPoolIntervals persists the two intervals (seconds, clamped to sane
// bounds) and live-reloads the running core so the new cadence takes effect
// without a restart. A 0 argument means "leave this one unchanged".
func (m *Manager) SetProxyPoolIntervals(healthS, pullS int) error {
	if healthS > 0 {
		if healthS < minHealthIntervalS {
			healthS = minHealthIntervalS
		} else if healthS > maxHealthIntervalS {
			healthS = maxHealthIntervalS
		}
		if err := m.pg.SetSetting(settingProxyHealthInterval, strconv.Itoa(healthS)); err != nil {
			return err
		}
	}
	if pullS > 0 {
		if pullS < minPullIntervalS {
			pullS = minPullIntervalS
		} else if pullS > maxPullIntervalS {
			pullS = maxPullIntervalS
		}
		if err := m.pg.SetSetting(settingProxyPullInterval, strconv.Itoa(pullS)); err != nil {
			return err
		}
	}
	// Apply live when the pool is running; harmless no-op when it is off.
	return m.ProxyPoolReloadSubs()
}

func (m *Manager) loadProxySubs() ([]proxycore.Subscription, error) {
	rows, err := m.pg.ListProxySubs()
	if err != nil {
		return nil, err
	}
	out := make([]proxycore.Subscription, 0, len(rows))
	for _, r := range rows {
		out = append(out, proxycore.Subscription{ID: r.ID, Name: r.Name, URL: r.URL, Enabled: r.Enabled})
	}
	return out, nil
}

// ProxyPoolEnabled reports whether the subscription proxy pool is the active
// egress (settings.proxy_pool_enabled).
func (m *Manager) ProxyPoolEnabled() bool {
	if m.pg == nil {
		return false
	}
	return m.pg.GetBool(settingProxyPoolOn, false)
}

// ProxyWAFSwitchEnabled reports whether auto node-switching on a WAF block is on.
func (m *Manager) ProxyWAFSwitchEnabled() bool {
	if m.pg == nil {
		return false
	}
	return m.pg.GetBool(settingProxyWAFSwitch, false)
}

// startProxyPool launches the core (if it has enabled subscriptions), points the
// global egress at its local inbound, and wires the WAF block hook. Idempotent.
func (m *Manager) startProxyPool() error {
	subs, err := m.loadProxySubs()
	if err != nil {
		return err
	}
	if err := m.proxyCore.Start(subs, m.proxyPoolSettings()); err != nil {
		return err
	}
	// Point the global egress at the core's local mixed inbound.
	if err := m.SetGlobalProxy(m.proxyCore.LocalProxyURL()); err != nil {
		m.proxyCore.Stop()
		return err
	}
	m.applyProxyWAFHook()
	log.Printf("[proxypool] 已启用，全局出口 → %s", m.proxyCore.LocalProxyURL())
	return nil
}

// stopProxyPool tears the core down and restores direct egress.
func (m *Manager) stopProxyPool() {
	if m.traffic != nil {
		m.traffic.SetBlockHook(nil)
	}
	m.proxyCore.Stop()
	// Only clear the global proxy if it still points at our local inbound; the
	// user may have set an unrelated proxy in the meantime.
	if strings.TrimSpace(m.GlobalProxy()) == m.proxyCore.LocalProxyURL() {
		_ = m.SetGlobalProxy("")
	}
}

// SetProxyPoolEnabled persists the toggle and starts/stops the core. Callers
// rebuild agents afterwards (reapplyActiveProfile) so the capture-off egress is
// rebaked.
func (m *Manager) SetProxyPoolEnabled(on bool) error {
	if err := m.pg.SetBool(settingProxyPoolOn, on); err != nil {
		return err
	}
	if on {
		return m.startProxyPool()
	}
	m.stopProxyPool()
	return nil
}

// SetProxyWAFSwitch persists the auto-switch toggle and (de)installs the hook.
func (m *Manager) SetProxyWAFSwitch(on bool) error {
	if err := m.pg.SetBool(settingProxyWAFSwitch, on); err != nil {
		return err
	}
	m.applyProxyWAFHook()
	return nil
}

// applyProxyWAFHook installs the block hook when both the pool and the auto-switch
// are on, and clears it otherwise.
func (m *Manager) applyProxyWAFHook() {
	if m.traffic == nil {
		return
	}
	if m.ProxyPoolEnabled() && m.ProxyWAFSwitchEnabled() && m.proxyCore.Running() {
		m.traffic.SetBlockHook(m.onBlockedResponse)
	} else {
		m.traffic.SetBlockHook(nil)
	}
}

// onBlockedResponse rotates to a fresh exit node when a WAF block is seen. A
// 20-second cooldown keeps a burst of blocks from thrashing the pool.
func (m *Manager) onBlockedResponse(host string, status int) {
	now := time.Now().UnixNano()
	prev := m.proxyWAFCooldown.Load()
	if now < prev {
		return
	}
	if !m.proxyWAFCooldown.CompareAndSwap(prev, now+int64(20*time.Second)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	node, err := m.proxyCore.Rotate(ctx)
	if err != nil {
		log.Printf("[proxypool] WAF 命中(%s HTTP %d)，切换节点失败: %v", host, status, err)
		return
	}
	log.Printf("[proxypool] WAF 命中(%s HTTP %d)，已切换到节点 %s", host, status, node)
}

// ProxyPoolNodes returns the live node view (测活结果) from the core. Empty when
// the pool is off.
func (m *Manager) ProxyPoolNodes(ctx context.Context) ([]proxycore.NodeStatus, string, error) {
	if !m.proxyCore.Running() {
		return nil, "", fmt.Errorf("代理池未启用")
	}
	return m.proxyCore.Nodes(ctx)
}

// ProxyPoolTestNow forces an immediate health-check of every node.
func (m *Manager) ProxyPoolTestNow(ctx context.Context) error {
	if !m.proxyCore.Running() {
		return fmt.Errorf("代理池未启用")
	}
	subs, _ := m.loadProxySubs()
	return m.proxyCore.HealthCheckAll(ctx, len(subs))
}

// ProxyPoolRefreshNow forces every subscription provider to re-fetch.
func (m *Manager) ProxyPoolRefreshNow(ctx context.Context) error {
	if !m.proxyCore.Running() {
		return fmt.Errorf("代理池未启用")
	}
	subs, err := m.loadProxySubs()
	if err != nil {
		return err
	}
	return m.proxyCore.RefreshProviders(ctx, subs)
}

// ProxyPoolTrafficStats returns per-node traffic counters. Empty when the pool
// is off.
func (m *Manager) ProxyPoolTrafficStats() []proxycore.NodeTraffic {
	if !m.proxyCore.Running() {
		return nil
	}
	return m.proxyCore.TrafficStats()
}

// ProxyPoolTrafficReset zeroes every per-node traffic counter (一键清零).
func (m *Manager) ProxyPoolTrafficReset() error {
	if !m.proxyCore.Running() {
		return fmt.Errorf("代理池未启用")
	}
	m.proxyCore.ResetTraffic()
	return nil
}

// ProxyPoolReloadSubs regenerates the core config after the subscription set
// changed (add / remove / enable / disable). No-op when the pool is off.
func (m *Manager) ProxyPoolReloadSubs() error {
	if !m.ProxyPoolEnabled() {
		return nil
	}
	subs, err := m.loadProxySubs()
	if err != nil {
		return err
	}
	if err := m.proxyCore.Reload(subs, m.proxyPoolSettings()); err != nil {
		return err
	}
	// A reload may have stopped the core (no enabled subs) or (re)started it.
	if m.proxyCore.Running() {
		if strings.TrimSpace(m.GlobalProxy()) != m.proxyCore.LocalProxyURL() {
			_ = m.SetGlobalProxy(m.proxyCore.LocalProxyURL())
		}
		m.applyProxyWAFHook()
	}
	return nil
}
