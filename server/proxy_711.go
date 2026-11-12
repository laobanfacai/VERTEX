package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wsartex/traffic"
)

const setting711ProxyURL = "proxy.711.url"

func (s *Server) proxy711Status(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	proxyURL, _, _ := s.m.pg.GetSetting(setting711ProxyURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": strings.TrimSpace(proxyURL) != "",
		"active":     strings.TrimSpace(proxyURL) != "" && strings.TrimSpace(proxyURL) == strings.TrimSpace(s.m.GlobalProxy()),
	})
}

func (s *Server) proxy711Config(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var input struct {
		ProxyURL string `json:"proxy_url"`
	}
	if err := decode(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	proxyURL := strings.TrimSpace(input.ProxyURL)
	if proxyURL == "" {
		writeErr(w, http.StatusBadRequest, "请输入 711 提供的代理连接地址")
		return
	}
	if _, err := traffic.ValidateProxyURL(proxyURL); err != nil {
		writeErr(w, http.StatusBadRequest, "代理连接地址无效："+err.Error())
		return
	}
	if err := s.m.pg.SetSetting(setting711ProxyURL, proxyURL); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configured": true})
}

func (s *Server) proxy711Test(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	proxyURL, _, _ := s.m.pg.GetSetting(setting711ProxyURL)
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		writeErr(w, http.StatusBadRequest, "请先保存 711 代理接入配置")
		return
	}
	ip, err := probeProxyEgress(r.Context(), proxyURL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "711 代理连通性检查失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "exit_ip": ip})
}

func (s *Server) proxy711Activate(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	proxyURL, _, _ := s.m.pg.GetSetting(setting711ProxyURL)
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		writeErr(w, http.StatusBadRequest, "请先保存 711 代理接入配置")
		return
	}
	if err := s.m.SetGlobalProxy(proxyURL); err != nil {
		writeErr(w, http.StatusBadRequest, "应用 711 代理失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": true})
}

func (s *Server) proxy711Deactivate(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	proxyURL, _, _ := s.m.pg.GetSetting(setting711ProxyURL)
	if strings.TrimSpace(proxyURL) != "" && strings.TrimSpace(s.m.GlobalProxy()) == strings.TrimSpace(proxyURL) {
		if err := s.m.SetGlobalProxy(""); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": false})
}

func probeProxyEgress(parent context.Context, proxyURL string) (string, error) {
	proxy, err := url.Parse(proxyURL)
	if err != nil {
		return "", fmt.Errorf("代理 URL 无效")
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyURL(proxy),
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		DisableKeepAlives:     true,
	}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org?format=json", nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("出口检测服务返回 HTTP %d", resp.StatusCode)
	}
	var result struct {
		IP string `json:"ip"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	if net.ParseIP(result.IP) == nil {
		return "", fmt.Errorf("出口检测未返回有效 IP")
	}
	return result.IP, nil
}
