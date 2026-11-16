package server

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wsartex/db"
)

// HTTP 层：订阅代理池。所有写操作都会在改动订阅集后触发核重载，开关切换后重建 agent 出口。

func (s *Server) proxyPoolStatus(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	subs, _ := s.m.pg.ListProxySubs()
	nodeCount := 0
	for _, su := range subs {
		if su.Enabled {
			nodeCount += su.NodeCount
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":     s.m.ProxyPoolEnabled(),
		"waf_switch":  s.m.ProxyWAFSwitchEnabled(),
		"running":     s.m.proxyCore.Running(),
		"local_proxy": s.m.proxyCore.LocalProxyURL(),
		"sub_count":   len(subs),
		"node_count":  nodeCount,
	})
}

func (s *Server) proxyPoolListSubs(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	subs, err := s.m.pg.ListProxySubs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": subs})
}

func (s *Server) proxyPoolAddSub(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var in struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Enabled *bool  `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	url := strings.TrimSpace(in.URL)
	if url == "" || !(strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")) {
		writeErr(w, http.StatusBadRequest, "请填写有效的订阅链接(http/https)")
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	sub := &db.ProxySub{Name: strings.TrimSpace(in.Name), URL: url, Enabled: enabled}
	id, err := s.m.pg.AddProxySub(sub)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Best-effort node count so the card shows how many nodes the link carries.
	if n, err := previewSubscriptionNodeCount(r.Context(), url); err == nil {
		_ = s.m.pg.UpdateProxySubFetch(id, n)
	}
	if err := s.m.ProxyPoolReloadSubs(); err != nil {
		// Reload failure is non-fatal: the subscription is saved; report it so the
		// UI can surface why the pool didn't pick it up.
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "reload_error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) proxyPoolSetSubEnabled(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的订阅 ID")
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := s.m.pg.SetProxySubEnabled(id, in.Enabled); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.m.ProxyPoolReloadSubs(); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "reload_error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) proxyPoolDeleteSub(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的订阅 ID")
		return
	}
	if err := s.m.pg.DeleteProxySub(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.m.ProxyPoolReloadSubs(); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"deleted": 1, "reload_error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": 1})
}

func (s *Server) proxyPoolEnable(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := s.m.SetProxyPoolEnabled(in.Enabled); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Capture-off egress is baked into agents at build time → rebuild so the new
	// (or cleared) global proxy takes hold everywhere.
	s.reapplyActiveProfile()
	writeJSON(w, http.StatusOK, map[string]any{"enabled": in.Enabled, "running": s.m.proxyCore.Running()})
}

func (s *Server) proxyPoolSetWAFSwitch(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := s.m.SetProxyWAFSwitch(in.Enabled); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"waf_switch": in.Enabled})
}

func (s *Server) proxyPoolNodes(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	nodes, current, err := s.m.ProxyPoolNodes(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "nodes": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nodes": nodes, "current": current})
}

func (s *Server) proxyPoolTraffic(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	stats := s.m.ProxyPoolTrafficStats()
	var up, down int64
	for _, n := range stats {
		up += n.Up
		down += n.Down
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "nodes": stats, "total_up": up, "total_down": down,
	})
}

func (s *Server) proxyPoolTrafficReset(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	if err := s.m.ProxyPoolTrafficReset(); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) proxyPoolGetSettings(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	health, pull := s.m.ProxyPoolIntervals()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"health_interval_s": health,
		"pull_interval_s":   pull,
	})
}

func (s *Server) proxyPoolSaveSettings(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var in struct {
		HealthIntervalS int `json:"health_interval_s"`
		PullIntervalS   int `json:"pull_interval_s"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := s.m.SetProxyPoolIntervals(in.HealthIntervalS, in.PullIntervalS); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	health, pull := s.m.ProxyPoolIntervals()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"health_interval_s": health,
		"pull_interval_s":   pull,
	})
}

func (s *Server) proxyPoolTest(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.m.ProxyPoolTestNow(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) proxyPoolRefresh(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if err := s.m.ProxyPoolRefreshNow(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	// Re-count nodes per subscription after a refresh so the cards stay accurate.
	if subs, err := s.m.pg.ListProxySubs(); err == nil {
		for _, su := range subs {
			if !su.Enabled {
				continue
			}
			if n, err := previewSubscriptionNodeCount(ctx, su.URL); err == nil {
				_ = s.m.pg.UpdateProxySubFetch(su.ID, n)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// previewSubscriptionNodeCount fetches a subscription link and counts the share
// links it carries (handling the common base64-wrapped body). Best-effort: a
// fetch/decode failure returns an error the caller ignores.
func previewSubscriptionNodeCount(parent context.Context, url string) (int, error) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "clash-verge/mihomo")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return 0, err
	}
	text := string(raw)
	// Clash YAML subscriptions aren't base64; count proxy entries loosely.
	if strings.Contains(text, "proxies:") && !isLikelyBase64(text) {
		return strings.Count(text, "- {") + strings.Count(text, "- name:"), nil
	}
	if dec, ok := tryBase64(strings.TrimSpace(text)); ok {
		text = dec
	}
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "://") {
			n++
		}
	}
	return n, nil
}

func isLikelyBase64(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 16 || strings.Contains(s, "://") {
		return false
	}
	_, ok := tryBase64(s)
	return ok
}

func tryBase64(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && strings.Contains(string(b), "://") {
			return string(b), true
		}
	}
	return "", false
}
