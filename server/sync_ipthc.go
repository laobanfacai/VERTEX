package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wsartex/db"
)

const (
	ipThcBaseURL = "https://ip.thc.org"
	ipThcLimit   = 100
)

type ipThcQuery struct {
	Type  string `json:"type"` // subdomain | rdns
	Value string `json:"value"`
	Limit int    `json:"limit"`
}

func (s *Server) ipThcLookup(ctx context.Context, input ipThcQuery) ([]string, error) {
	value := strings.TrimSpace(input.Value)
	if value == "" {
		return nil, fmt.Errorf("请输入域名或 IP")
	}
	limit := input.Limit
	if limit < 1 || limit > ipThcLimit {
		limit = ipThcLimit
	}
	var endpoint string
	switch input.Type {
	case "subdomain":
		value = strings.TrimSuffix(strings.ToLower(value), ".")
		if net.ParseIP(value) != nil || !validLookupDomain(value) {
			return nil, fmt.Errorf("请输入有效的根域名")
		}
		endpoint = "/sb/" + url.PathEscape(value)
	case "rdns":
		if net.ParseIP(value) == nil {
			return nil, fmt.Errorf("IP 反查需要有效的 IPv4 或 IPv6 地址")
		}
		endpoint = "/" + url.PathEscape(value)
	default:
		return nil, fmt.Errorf("不支持的查询类型")
	}
	u, _ := url.Parse(ipThcBaseURL + endpoint)
	q := u.Query()
	q.Set("nocolor", "1")
	q.Set("noheader", "1")
	q.Set("l", fmt.Sprint(limit))
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	client := s.fofaClient(20 * time.Second) // same outbound proxy policy as other asset sources
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 ip.thc.org 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ip.thc.org 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	results := make([]string, 0, limit)
	for _, line := range strings.Split(string(body), "\n") {
		candidate := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if candidate == "" || strings.HasPrefix(candidate, ";") || strings.HasPrefix(candidate, "#") {
			continue
		}
		candidate = strings.TrimSuffix(strings.ToLower(candidate), ".")
		if !validLookupDomain(candidate) {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		results = append(results, candidate)
		if len(results) >= limit {
			break
		}
	}
	return results, nil
}

func validLookupDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || !strings.Contains(domain, ".") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (s *Server) syncIPThcQuery(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var input ipThcQuery
	if err := decode(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	rows, err := s.ipThcLookup(ctx, input)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "total": len(rows)})
}

func (s *Server) syncIPThcRun(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var req struct {
		ipThcQuery
		CollectionName string `json:"collection_name"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rows, err := s.ipThcLookup(ctx, req.ipThcQuery)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	value := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Value)), ".")
	name := strings.TrimSpace(req.CollectionName)
	if name == "" {
		name = "ip.thc.org · " + value
	}
	synced := map[string]int{"domain": 0, "subdomain": 0, "ip": 0}
	errs := make([]string, 0)
	memberSet := map[int64]struct{}{}
	if req.Type == "subdomain" {
		if id, e := as.UpsertRootDomain(db.UpsertRootDomainReq{Domain: value}); e == nil && id > 0 {
			synced["domain"]++
			memberSet[id] = struct{}{}
		} else if e != nil {
			errs = append(errs, "根域名入库失败: "+e.Error())
		}
	}
	for _, domain := range rows {
		if req.Type == "subdomain" && domain == value {
			continue
		}
		id, e := as.UpsertSubdomain(db.UpsertSubdomainReq{Domain: domain})
		if e != nil {
			errs = append(errs, domain+" 入库失败: "+e.Error())
			continue
		}
		synced["subdomain"]++
		if id > 0 {
			memberSet[id] = struct{}{}
		}
	}
	if req.Type == "rdns" {
		if id, e := as.UpsertIP(db.UpsertIPReq{IP: value, BoundDomains: rows}); e == nil && id > 0 {
			synced["ip"]++
			memberSet[id] = struct{}{}
		} else if e != nil {
			errs = append(errs, "IP 入库失败: "+e.Error())
		}
	}
	memberIDs := make([]int64, 0, len(memberSet))
	for id := range memberSet {
		memberIDs = append(memberIDs, id)
	}
	collection, err := s.m.pg.UpsertCollection(name, value, "ipthc")
	var collectionResult map[string]any
	if err != nil {
		errs = append(errs, "创建合集失败: "+err.Error())
	} else {
		if err := s.m.pg.AddCollectionMembers(collection, memberIDs); err != nil {
			errs = append(errs, "合集写入成员失败: "+err.Error())
		}
		collectionResult = map[string]any{"id": collection, "name": name, "members": len(memberIDs)}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"synced": synced, "imported": len(rows), "collection": collectionResult, "errors": errs,
		"note": "发现结果已入资产库并归入合集；选择为任务范围前请先确认目标授权。",
	})
}
