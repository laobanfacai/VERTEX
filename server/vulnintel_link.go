package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"wsartex/db"
	"wsartex/vulnintel"
)

const vulnIntelHintPrefix = "[情报联动]"

// linkVulnIntelAssets attaches recent/KEV component matches to the active task
// graphs. Matching stays advisory: hints never create findings or prove impact.
func (m *Manager) linkVulnIntelAssets(ctx context.Context) {
	if m == nil || m.vulnIntel == nil || m.pg == nil {
		return
	}
	result, err := m.vulnIntel.LinkAssetsToVulns(ctx, time.Now().Add(-7*24*time.Hour))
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
	}
	log.Printf("[vulnintel] 资产联动: 命中资产 %d，新增任务提示 %d 条", result.MatchedAssets, added)
}

func intelAssetTag(id int64) string { return fmt.Sprintf("资产(id=%d)", id) }
