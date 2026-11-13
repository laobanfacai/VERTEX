package db

import (
	"encoding/json"
	"time"
)

// FindingUpdate is one append-only report of evidence for a canonical finding.
type FindingUpdate struct {
	ID              int64     `json:"id,string"`
	FindingID       int64     `json:"finding_id,string"`
	SourceFindingID *int64    `json:"source_finding_id,omitempty"`
	Kind            string    `json:"kind"`
	Worker          string    `json:"worker"`
	IntentID        *int64    `json:"intent_id,omitempty"`
	Summary         string    `json:"summary"`
	Evidence        string    `json:"evidence"`
	AssetIDs        []int64   `json:"asset_ids"`
	TrafficIDs      []string  `json:"traffic_ids"`
	CreatedAt       time.Time `json:"created_at"`
}

// ListFindingUpdates returns the newest evidence events first, bounded for UI use.
func (d *DB) ListFindingUpdates(findingID int64, limit int) ([]FindingUpdate, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	rows, err := d.Query(`SELECT id,finding_id,source_finding_id,kind,worker,intent_id,summary,evidence,asset_ids::text,traffic_ids::text,created_at
FROM finding_updates WHERE finding_id=$1 ORDER BY id DESC LIMIT $2`, findingID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	updates := make([]FindingUpdate, 0)
	for rows.Next() {
		var item FindingUpdate
		var assets, traffic string
		if err := rows.Scan(&item.ID, &item.FindingID, &item.SourceFindingID, &item.Kind, &item.Worker, &item.IntentID, &item.Summary, &item.Evidence, &assets, &traffic, &item.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(assets), &item.AssetIDs)
		_ = json.Unmarshal([]byte(traffic), &item.TrafficIDs)
		if item.AssetIDs == nil {
			item.AssetIDs = []int64{}
		}
		if item.TrafficIDs == nil {
			item.TrafficIDs = []string{}
		}
		updates = append(updates, item)
	}
	return updates, rows.Err()
}
