package server

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"wsartex/vulnintel"
)

const vulnIntelSyncInterval = 6 * time.Hour
const vulnIntelFastLaneInterval = 30 * time.Minute
const vulnIntelFastLaneInitialDelay = 7 * time.Minute
const vulnIntelFastLaneMaxRuntime = 5 * time.Minute

func (m *Manager) startVulnIntelSync() {
	if m == nil || m.vulnIntel == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.vulnCancel = cancel
	m.vulnWG.Add(1)
	go func() {
		defer m.vulnWG.Done()
		ticker := time.NewTicker(vulnIntelSyncInterval)
		defer ticker.Stop()
		for {
			err := m.runVulnIntelPass(ctx, 30*time.Minute)
			if err != nil && ctx.Err() == nil {
				log.Printf("[vulnintel] 定期同步未完整完成: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	m.vulnWG.Add(1)
	go func() {
		defer m.vulnWG.Done()
		timer := time.NewTimer(vulnIntelFastLaneInitialDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		ticker := time.NewTicker(vulnIntelFastLaneInterval)
		defer ticker.Stop()
		for {
			m.runVulnIntelFastLane(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (m *Manager) runVulnIntelFastLane(parent context.Context) {
	if m == nil || m.vulnIntel == nil || !m.vulnSyncMu.TryLock() {
		return
	}
	defer m.vulnSyncMu.Unlock()
	m.vulnFastSyncing.Store(true)
	defer m.vulnFastSyncing.Store(false)
	cfg := vulnintel.FastLaneConfig{
		NvdAPIKey:  strings.TrimSpace(os.Getenv("NVD_API_KEY")),
		ProxyURL:   strings.TrimSpace(m.globalProxy),
		WindowDays: 7,
		MaxRuntime: vulnIntelFastLaneMaxRuntime,
	}
	cfg.PageDelay = vulnintel.PageDelayFor(cfg.NvdAPIKey)
	ctx, cancel := context.WithTimeout(parent, vulnIntelFastLaneMaxRuntime)
	defer cancel()
	result, err := vulnintel.RunFastLane(ctx, m.vulnIntel, cfg)
	if err != nil {
		if parent.Err() == nil {
			log.Printf("[vulnintel] 快通道失败: %v", err)
		}
		return
	}
	if result.Stored > 0 {
		log.Printf("[vulnintel] 快通道: 扫描 %d 条，入库 %d 条，版本待定 %d 条", result.Scanned, result.Stored, result.VersionUndetermined)
		linkCtx, linkCancel := context.WithTimeout(parent, 2*time.Minute)
		m.linkVulnIntelAssets(linkCtx)
		linkCancel()
	}
	if result.Truncated {
		log.Printf("[vulnintel] 快通道达到本轮页数或时间上限，后续轮次续传游标")
	}
}

func (m *Manager) runVulnIntelPass(parent context.Context, max time.Duration) error {
	if !m.vulnSyncMu.TryLock() {
		return nil
	}
	defer m.vulnSyncMu.Unlock()
	m.vulnSyncing.Store(true)
	defer m.vulnSyncing.Store(false)
	cfg := vulnintel.Config{
		NvdAPIKey:   strings.TrimSpace(os.Getenv("NVD_API_KEY")),
		GitHubToken: strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		PocEnabled:  true,
		ProxyURL:    strings.TrimSpace(m.globalProxy),
		MaxRuntime:  max,
	}
	ctx, cancel := context.WithTimeout(parent, max)
	defer cancel()
	err := vulnintel.Run(ctx, m.vulnIntel, cfg)
	// Even a partially completed sync may have added useful CVEs; link whatever
	// is already persisted to scoped assets, while preserving the sync error.
	linkCtx, linkCancel := context.WithTimeout(parent, 2*time.Minute)
	defer linkCancel()
	m.linkVulnIntelAssets(linkCtx)
	return err
}

func (m *Manager) SyncVulnIntelNow() bool {
	if m == nil || m.vulnIntel == nil || m.vulnSyncing.Load() || m.vulnFastSyncing.Load() {
		return false
	}
	m.vulnWG.Add(1)
	go func() {
		defer m.vulnWG.Done()
		if err := m.runVulnIntelPass(context.Background(), 30*time.Minute); err != nil {
			log.Printf("[vulnintel] 手动同步未完整完成: %v", err)
		}
	}()
	return true
}

func (m *Manager) VulnIntelStatus() map[string]any {
	if m == nil || m.vulnIntel == nil {
		return map[string]any{"enabled": false}
	}
	state := m.vulnIntel.StatusSnapshot(context.Background())
	state["enabled"] = true
	state["syncing"] = m.vulnSyncing.Load()
	state["fast_lane_syncing"] = m.vulnFastSyncing.Load()
	state["fast_lane_interval_minutes"] = int(vulnIntelFastLaneInterval / time.Minute)
	return state
}
