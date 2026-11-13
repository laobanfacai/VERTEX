package server

import (
	"context"
	"fmt"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"wsartex/db"
)

const settingAutoAssetDiscovery = "asset_auto_discovery_enabled"

type discoveryJob struct {
	taskID int64
	target string
	kind   string // root_domain | subdomain | ip
	anchor string // only this host and its descendants may be added to task scope
	query  string
}

// autoDiscoverySeen prevents duplicate provider requests for the same task target
// while also allowing a later retry after a failed call.
var autoDiscoverySeen sync.Map

func (s *Server) autoDiscoverTask(t *Task, targetText string) {
	if t == nil || s.m == nil || s.m.pg == nil {
		return
	}
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || taskID <= 0 {
		return
	}
	_, host, _, ok := parseTarget(targetText)
	hosts := s.taskDiscoveryHosts(taskID)
	if ok && host != "" {
		hosts = append([]string{host}, hosts...)
	}
	uniqueHosts := make([]string, 0, len(hosts))
	seenHosts := make(map[string]struct{}, len(hosts))
	for _, candidate := range hosts {
		candidate = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(candidate)), ".")
		if candidate == "" {
			continue
		}
		if _, exists := seenHosts[candidate]; exists {
			continue
		}
		seenHosts[candidate] = struct{}{}
		uniqueHosts = append(uniqueHosts, candidate)
	}
	hosts = uniqueHosts
	// Bound passive provider usage even when a task contains many scope rows.
	if len(hosts) > 3 {
		hosts = hosts[:3]
	}
	for _, target := range hosts {
		job, ok := makeDiscoveryJob(taskID, target, targetText)
		if !ok {
			continue
		}
		// The task's declared anchor is always recorded as scope. The setting only
		// controls external lookups and discovered-scope expansion.
		addDiscoveryAnchor(s.m.Assets(), job)
		if !s.m.pg.GetBool(settingAutoAssetDiscovery, true) {
			continue
		}
		key := fmt.Sprintf("%d|%s|%s", taskID, job.kind, job.target)
		if _, loaded := autoDiscoverySeen.LoadOrStore(key, struct{}{}); loaded {
			continue
		}
		go s.runAutoDiscovery(t, job, key)
	}
}

func addDiscoveryAnchor(as *db.AssetStore, job discoveryJob) {
	if as == nil {
		return
	}
	switch job.kind {
	case "root_domain":
		_, _ = as.AddAgentScope(job.taskID, "root_domain", job.anchor, "任务目标根域", "auto")
	case "subdomain":
		_, _ = as.AddAgentScope(job.taskID, "subdomain", job.anchor, "任务目标域", "auto")
	case "ip":
		_, _ = as.AddAgentScope(job.taskID, "ip", job.target, "任务目标 IP", "auto")
	}
}

func makeDiscoveryJob(taskID int64, rawHost, targetText string) (discoveryJob, bool) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawHost)), ".")
	job := discoveryJob{taskID: taskID, target: host}
	if ip := net.ParseIP(host); ip != nil {
		job.kind = "ip"
		job.query = `ip="` + ip.String() + `"`
	} else {
		if !validLookupDomain(host) {
			return discoveryJob{}, false
		}
		root, apex := db.RootDomain(host)
		if root == "" {
			return discoveryJob{}, false
		}
		job.kind = "subdomain"
		job.anchor = host
		job.query = `domain="` + host + `"`
		lowerTarget := strings.ToLower(targetText)
		broadIntent := strings.Contains(lowerTarget, "*."+root) || strings.Contains(lowerTarget, "子域名") ||
			strings.Contains(lowerTarget, "子域") || strings.Contains(lowerTarget, "全域") ||
			strings.Contains(lowerTarget, "全站") || strings.Contains(lowerTarget, "攻击面")
		if apex || broadIntent {
			job.kind = "root_domain"
			job.anchor = root
			job.query = `domain="` + root + `"`
		}
	}
	return job, true
}

func (s *Server) taskDiscoveryHosts(taskID int64) []string {
	as := s.m.Assets()
	if as == nil {
		return nil
	}
	scopes, err := as.ListTaskScope(taskID)
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	add := func(value string) {
		value = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(value), "."))
		if value == "" || len(seen) >= 5 {
			return
		}
		if _, ok := seen[value]; !ok {
			seen[value] = struct{}{}
		}
	}
	for _, scope := range scopes {
		switch scope.Kind {
		case "root_domain", "subdomain":
			add(scope.Domain)
		case "ip":
			if scope.Net != "" {
				if ip, ipNet, parseErr := net.ParseCIDR(scope.Net); parseErr == nil {
					mask, bits := ipNet.Mask.Size()
					if mask == bits {
						add(ip.String())
					}
				}
			}
		case "company":
			if scope.CompanyID == nil {
				continue
			}
			rules, scopeErr := s.m.pg.Companies().GetScope(*scope.CompanyID)
			if scopeErr == nil {
				for _, rule := range rules {
					if rule.Kind == "domain" {
						add(rule.Domain)
					}
				}
			}
		}
	}
	// Collections are explicit task scope too; query only their domain assets to
	// seed discovery. IP-only collections are handled by their IP scope rows.
	rows, err := s.m.pg.Query(`
SELECT DISTINCT COALESCE(NULLIF(a.domain,''), NULLIF(a.root_domain,''))
FROM task_scope ts
JOIN asset_collection_members m ON m.collection_id=ts.collection_id
JOIN assets a ON a.id=m.asset_id
WHERE ts.task_id=$1 AND ts.kind='collection' AND a.type IN ('root_domain','subdomain')
ORDER BY 1 LIMIT 5`, taskID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var domain string
			if rows.Scan(&domain) == nil {
				add(domain)
			}
		}
	}
	result := make([]string, 0, len(seen))
	for host := range seen {
		result = append(result, host)
	}
	sort.Strings(result)
	return result
}

func (s *Server) runAutoDiscovery(t *Task, job discoveryJob, dedupeKey string) {
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	as := s.m.Assets()
	if as == nil {
		autoDiscoverySeen.Delete(dedupeKey)
		return
	}
	var (
		thcImported, fofaImported, scopeAdded int
		warnings                              []string
	)
	if job.kind == "root_domain" || job.kind == "subdomain" {
		rows, err := s.ipThcLookup(ctx, ipThcQuery{Type: "subdomain", Value: job.anchor, Limit: ipThcLimit})
		if err != nil {
			warnings = append(warnings, "IP.THC: "+err.Error())
		} else {
			for _, domain := range rows {
				if !domainWithin(domain, job.anchor) {
					continue
				}
				if domain == job.anchor && job.kind == "root_domain" {
					continue // root was already written as the task's initial scope
				}
				id, err := as.UpsertSubdomain(db.UpsertSubdomainReq{Domain: domain, TaskID: job.taskID})
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("IP.THC 资产 %s 入库失败: %v", domain, err))
					continue
				}
				thcImported++
				if id > 0 {
					_ = as.SetTaskAssetSource(job.taskID, id, "auto", "IP.THC 自动发现："+job.anchor, nil)
					s.m.QueueVulnIntelAssetLink(job.taskID, id)
				}
				if domain == job.anchor && job.kind == "root_domain" {
					continue
				}
				if _, err := as.AddAgentScope(job.taskID, "subdomain", domain, "IP.THC 自动发现，属于已授权域名 "+job.anchor, "auto"); err == nil {
					scopeAdded++
				} else {
					warnings = append(warnings, fmt.Sprintf("IP.THC 范围 %s 写入失败: %v", domain, err))
				}
			}
		}
	} else if job.kind == "ip" {
		rows, err := s.ipThcLookup(ctx, ipThcQuery{Type: "rdns", Value: job.target, Limit: ipThcLimit})
		if err != nil {
			warnings = append(warnings, "IP.THC: "+err.Error())
		} else {
			for _, domain := range rows {
				// Reverse-DNS names are imported as candidates. Shared hosting does
				// not prove that a domain is authorized by an IP-only scope.
				if _, err := as.UpsertSubdomain(db.UpsertSubdomainReq{Domain: domain}); err != nil {
					warnings = append(warnings, fmt.Sprintf("IP.THC 候选 %s 入库失败: %v", domain, err))
					continue
				}
				thcImported++
			}
		}
	}

	email, key := s.fofaCreds()
	if key != "" {
		resp, err := s.fofaSearch(ctx, email, key, job.query, 100, 1)
		if err != nil {
			warnings = append(warnings, "FOFA: "+err.Error())
		} else {
			synced := map[string]int{"service": 0, "ip": 0, "subdomain": 0, "domain": 0}
			for _, row := range resp.Results {
				parsed := rowToFofaRow(row)
				host := strings.TrimSpace(parsed.Host)
				if host == "" {
					host = strings.TrimSpace(parsed.Domain)
				}
				_, hostname, _ := splitFofaHost(host)
				inScope := (job.kind == "root_domain" || job.kind == "subdomain") &&
					(domainWithin(hostname, job.anchor) || domainWithin(parsed.Domain, job.anchor))
				if job.kind == "ip" {
					targetIP := net.ParseIP(job.target)
					rowIP := net.ParseIP(strings.TrimSpace(parsed.IP))
					inScope = targetIP != nil && rowIP != nil && targetIP.Equal(rowIP)
				}
				assetTaskID := int64(0)
				if inScope {
					assetTaskID = job.taskID
				}
				ids, ingestErr := fofaIngest(as, row, synced, assetTaskID)
				if ingestErr != "" {
					warnings = append(warnings, ingestErr)
				}
				if inScope {
					for _, id := range ids {
						_ = as.SetTaskAssetSource(job.taskID, id, "auto", "FOFA 自动发现："+job.anchor, nil)
						s.m.QueueVulnIntelAssetLink(job.taskID, id)
					}
					if (job.kind == "root_domain" || job.kind == "subdomain") &&
						hostname != job.anchor && domainWithin(hostname, job.anchor) {
						if _, err := as.AddAgentScope(job.taskID, "subdomain", hostname, "FOFA 自动发现，属于已授权域名 "+job.anchor, "auto"); err == nil {
							scopeAdded++
						} else {
							warnings = append(warnings, fmt.Sprintf("FOFA 范围 %s 写入失败: %v", hostname, err))
						}
					}
				}
				fofaImported++
			}
		}
	} else {
		warnings = append(warnings, "FOFA 未配置 API Key，已跳过自动查询")
	}

	if thcImported == 0 && fofaImported == 0 && len(warnings) == 0 {
		// FOFA is optional: keep the job eligible for a later retry if its key is
		// configured after task creation.
		if key == "" {
			autoDiscoverySeen.Delete(dedupeKey)
		}
		return
	}
	log.Printf("[auto-discovery] task %s target=%s THC=%d FOFA=%d scope_added=%d warnings=%d", t.ID, job.target, thcImported, fofaImported, scopeAdded, len(warnings))
	s.engine.emitActivity(t, db.Activity{Worker: "system", Kind: "text", Summary: fmt.Sprintf(
		"自动资产发现完成：IP.THC %d 条、FOFA %d 条；新增任务范围 %d 条。同 IP 跨根域资产仅作为候选，不自动授权。",
		thcImported, fofaImported, scopeAdded)})
	for _, warning := range warnings {
		log.Printf("[auto-discovery] task %s: %s", t.ID, warning)
	}
}

func domainWithin(domain, anchor string) bool {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	anchor = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(anchor)), ".")
	return domain != "" && anchor != "" && (domain == anchor || strings.HasSuffix(domain, "."+anchor))
}
