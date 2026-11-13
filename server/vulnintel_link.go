package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wsartex/db"
	"wsartex/vulnintel"
)

const vulnIntelHintPrefix = "[情报联动]"
const vulnIntelVerifyPrefix = "[自动校验]"
const vulnIntelVerifyAssetLimit = 12

// QueueVulnIntelAssetLink coalesces insert_assets bursts, then immediately
// correlates the newly discovered service with already-synced intelligence.
// The full asset link pass is intentionally coalesced because insert_assets is
// commonly called once per discovery batch.
func (m *Manager) QueueVulnIntelAssetLink(taskID, assetID int64) {
	if m == nil || taskID <= 0 || assetID <= 0 || m.vulnIntel == nil || m.pg == nil {
		return
	}
	m.vulnLinkMu.Lock()
	if m.vulnLinkQueued {
		m.vulnLinkAgain = true
		m.vulnLinkMu.Unlock()
		return
	}
	m.vulnLinkQueued = true
	m.vulnLinkMu.Unlock()
	go func() {
		for {
			timer := time.NewTimer(300 * time.Millisecond)
			<-timer.C
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			m.linkVulnIntelAssets(ctx)
			cancel()
			m.vulnLinkMu.Lock()
			if !m.vulnLinkAgain {
				m.vulnLinkQueued = false
				m.vulnLinkMu.Unlock()
				return
			}
			m.vulnLinkAgain = false
			m.vulnLinkMu.Unlock()
		}
	}()
}

// linkVulnIntelAssets attaches component matches from the synced intelligence
// store to task graphs, then runs a bounded read-only check for high-severity/KEV
// candidates. Hints never create findings or prove impact.
func (m *Manager) linkVulnIntelAssets(ctx context.Context) {
	if m == nil || m.vulnIntel == nil || m.pg == nil {
		return
	}
	result, err := m.vulnIntel.LinkAssetsToVulns(ctx, time.Time{})
	if err != nil {
		log.Printf("[vulnintel] 资产联动查询失败: %v", err)
		return
	}
	if len(result.Matches) == 0 {
		return
	}
	byTaskAsset := map[int64]map[int64][]vulnintel.AssetVulnMatch{}
	taskSet := map[int64]struct{}{}
	for _, match := range result.Matches {
		if match.TaskID <= 0 {
			continue
		}
		if byTaskAsset[match.TaskID] == nil {
			byTaskAsset[match.TaskID] = map[int64][]vulnintel.AssetVulnMatch{}
		}
		byTaskAsset[match.TaskID][match.AssetID] = append(byTaskAsset[match.TaskID][match.AssetID], match)
		taskSet[match.TaskID] = struct{}{}
	}
	if len(taskSet) == 0 {
		return
	}
	taskIDs := make([]int64, 0, len(taskSet))
	for taskID := range taskSet {
		taskIDs = append(taskIDs, taskID)
	}
	rows, err := m.pg.QueryContext(ctx, `SELECT id, exploration_id FROM tasks WHERE id=ANY($1) AND deleted_at IS NULL`, taskIDs)
	if err != nil {
		log.Printf("[vulnintel] 资产联动读取任务失败: %v", err)
		return
	}
	type taskRef struct{ id, explorationID int64 }
	var tasks []taskRef
	for rows.Next() {
		var task taskRef
		if err := rows.Scan(&task.id, &task.explorationID); err != nil {
			log.Printf("[vulnintel] 资产联动读取任务行失败: %v", err)
			continue
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		log.Printf("[vulnintel] 资产联动遍历任务失败: %v", err)
		return
	}
	_ = rows.Close()

	added := 0
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return
		}
		if task.explorationID <= 0 {
			continue
		}
		store := m.pg.Exploration(task.explorationID)
		recent, err := store.ListByKind(db.KindHint, 1000)
		if err != nil {
			log.Printf("[vulnintel] 任务 %d 读取情报 hint 失败: %v", task.id, err)
			continue
		}
		seen := map[int64]bool{}
		cutoff := time.Now().Add(-24 * time.Hour)
		for _, node := range recent {
			if node.CreatedAt.Before(cutoff) {
				continue
			}
			var payload struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(node.Payload, &payload) != nil || !strings.HasPrefix(payload.Text, vulnIntelHintPrefix) {
				continue
			}
			for assetID := range byTaskAsset[task.id] {
				if strings.Contains(payload.Text, intelAssetTag(assetID)) {
					seen[assetID] = true
				}
			}
		}
		for assetID, matches := range byTaskAsset[task.id] {
			if seen[assetID] {
				continue
			}
			text := vulnintel.FormatHint(matches, assetID)
			if _, err := store.AddNode(db.KindHint, map[string]any{"text": text}, 0, "active", "human", []int64{assetID}); err != nil {
				log.Printf("[vulnintel] 任务 %d 添加资产 %d 情报 hint 失败: %v", task.id, assetID, err)
				continue
			}
			added++
		}
		verified := 0
		for assetID, matches := range byTaskAsset[task.id] {
			if verified >= vulnIntelVerifyAssetLimit || ctx.Err() != nil {
				break
			}
			if !hasAutoVerifyCandidate(matches) || m.autoVerifyRecentlyQueued(task.id, assetID) {
				continue
			}
			if m.autoVerifyIntelAsset(ctx, store, task.id, assetID, matches) {
				verified++
			}
		}
	}
	log.Printf("[vulnintel] 资产联动: 命中资产 %d，新增任务提示 %d 条", result.MatchedAssets, added)
}

func hasAutoVerifyCandidate(matches []vulnintel.AssetVulnMatch) bool {
	for _, match := range matches {
		if match.KEV || strings.EqualFold(match.Severity, "CRITICAL") || strings.EqualFold(match.Severity, "HIGH") {
			return true
		}
	}
	return false
}

func (m *Manager) autoVerifyRecentlyQueued(taskID, assetID int64) bool {
	key := fmt.Sprintf("%d:%d", taskID, assetID)
	now := time.Now()
	m.vulnVerifyMu.Lock()
	defer m.vulnVerifyMu.Unlock()
	if m.vulnVerifySeen == nil {
		m.vulnVerifySeen = map[string]time.Time{}
	}
	for k, at := range m.vulnVerifySeen {
		if now.Sub(at) > 24*time.Hour {
			delete(m.vulnVerifySeen, k)
		}
	}
	if at, ok := m.vulnVerifySeen[key]; ok && now.Sub(at) < 24*time.Hour {
		return true
	}
	m.vulnVerifySeen[key] = now
	return false
}

// autoVerifyIntelAsset performs a bounded, read-only validation pass. It checks
// recorded component versions against the structured affected ranges and sends
// one HEAD request to the in-scope service origin for current response metadata.
// These checks are evidence for triage only; they never create a finding or run a PoC.
func (m *Manager) autoVerifyIntelAsset(ctx context.Context, store *db.ExplorationStore, taskID, assetID int64, matches []vulnintel.AssetVulnMatch) bool {
	task, ok := m.Task(fmt.Sprintf("%d", taskID))
	if !ok {
		return false
	}
	lifecycle := task.lifecycleSnapshot()
	if lifecycle.Paused || lifecycle.Queued || lifecycle.CompletedAt > 0 || isTerminalStatus(lifecycle.Status) {
		return false
	}
	assets, err := m.assets.GetByIDs([]int64{assetID})
	if err != nil || len(assets) == 0 {
		return false
	}
	asset := assets[0]
	if asset.Type != "service" || asset.ServiceType != "http" || strings.TrimSpace(asset.URL) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(asset.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	inScope, err := m.assets.TaskHostInScope(taskID, u.Hostname())
	if err != nil || !inScope {
		return false
	}
	if alreadyHasRecentAutoVerifyHint(store, assetID) {
		return false
	}

	client := &http.Client{
		Timeout: 6 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	proxy := strings.TrimSpace(m.ProxyAddr())
	proxyErr := false
	if proxy != "" {
		proxyURL, parseErr := url.Parse(proxy)
		if parseErr != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
			proxyErr = true
		} else {
			client.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		}
	}
	origin := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, origin.String(), nil)
	if err != nil {
		return false
	}
	request.Header.Set("User-Agent", "WSARTEX-VulnIntel-Check/1.0")
	status, serverHeader, poweredBy := "not attempted", "", ""
	if proxyErr {
		status = "not attempted: configured proxy is invalid"
	} else {
		response, requestErr := client.Do(request)
		if requestErr == nil {
			defer response.Body.Close()
			status = fmt.Sprintf("%d", response.StatusCode)
			serverHeader = strings.TrimSpace(response.Header.Get("Server"))
			poweredBy = strings.TrimSpace(response.Header.Get("X-Powered-By"))
		} else {
			status = "request failed: " + requestErr.Error()
		}
	}
	if len(serverHeader) > 120 {
		serverHeader = serverHeader[:120]
	}
	if len(poweredBy) > 120 {
		poweredBy = poweredBy[:120]
	}

	parts := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		if !match.KEV && !strings.EqualFold(match.Severity, "CRITICAL") && !strings.EqualFold(match.Severity, "HIGH") {
			continue
		}
		if seen[match.CVEID] {
			continue
		}
		seen[match.CVEID] = true
		state := "资产指纹未提取到可比版本，影响范围未确认"
		if match.Version != "" {
			if affected, comparable := m.vulnIntel.VersionInRange(ctx, match.CVEID, match.Product, match.Version); comparable {
				if affected {
					state = fmt.Sprintf("指纹版本 %s 落入情报影响区间（仍不能证明漏洞可利用）", match.Version)
				} else {
					state = fmt.Sprintf("指纹版本 %s 不在已知影响区间内", match.Version)
				}
			} else {
				state = fmt.Sprintf("指纹版本 %s 存在，但情报未提供可比较区间", match.Version)
			}
		}
		parts = append(parts, fmt.Sprintf("%s: %s", match.CVEID, state))
	}
	if len(parts) == 0 {
		return false
	}
	text := fmt.Sprintf("%s 资产(id=%d) %s 的只读自动校验：HTTP HEAD=%s", vulnIntelVerifyPrefix, assetID, origin.Host, status)
	if serverHeader != "" {
		text += "; Server=" + serverHeader
	}
	if poweredBy != "" {
		text += "; X-Powered-By=" + poweredBy
	}
	text += "; " + strings.Join(parts, "；") + "。仅用于候选分流，未执行利用/PoC，不能作为漏洞确认或报告依据。"
	if _, err := store.AddNode(db.KindHint, map[string]any{"text": text}, 0, "active", "human", []int64{assetID}); err != nil {
		log.Printf("[vulnintel] 任务 %d 资产 %d 自动校验提示写入失败: %v", taskID, assetID, err)
		return false
	}
	task.Notify()
	log.Printf("[vulnintel] 自动校验完成: task=%d asset=%d cves=%d", taskID, assetID, len(parts))
	return true
}

func alreadyHasRecentAutoVerifyHint(store *db.ExplorationStore, assetID int64) bool {
	if store == nil {
		return false
	}
	nodes, err := store.ListByKind(db.KindHint, 1000)
	if err != nil {
		return false
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	tag := fmt.Sprintf("%s 资产(id=%d)", vulnIntelVerifyPrefix, assetID)
	for _, node := range nodes {
		if node.CreatedAt.Before(cutoff) {
			continue
		}
		var payload struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(node.Payload, &payload) == nil && strings.Contains(payload.Text, tag) {
			return true
		}
	}
	return false
}

func intelAssetTag(id int64) string { return fmt.Sprintf("资产(id=%d)", id) }
