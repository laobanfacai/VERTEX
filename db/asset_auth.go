package db

import "time"

// AssetAuthHealth contains only aggregate rejection metadata, never credentials.
type AssetAuthHealth struct {
	AssetID      int64     `json:"asset_id"`
	AuthIndex    int       `json:"auth_index"`
	RecentCount  int       `json:"recent_count"`
	LastRejected time.Time `json:"last_rejected"`
}

// RecordAssetAuthRejection persists explicit 401/403 responses from a
// credentialed login attempt. The returned count covers the trailing 24 hours.
func (s *AssetStore) RecordAssetAuthRejection(assetID int64, authIndex, status int) (int, error) {
	if assetID <= 0 || authIndex < 0 || (status != 401 && status != 403) {
		return 0, nil
	}
	if _, err := s.db.Exec(`DELETE FROM asset_auth_rejections WHERE created_at < now() - interval '90 days'`); err != nil {
		return 0, err
	}
	if _, err := s.db.Exec(`
INSERT INTO asset_auth_rejections(asset_id, auth_index, http_status)
SELECT $1, $2, $3
WHERE EXISTS (SELECT 1 FROM assets WHERE id = $1 AND $2 < cardinality(auth))`, assetID, authIndex, status); err != nil {
		return 0, err
	}
	var count int
	err := s.db.QueryRow(`SELECT count(*) FROM asset_auth_rejections
WHERE asset_id = $1 AND auth_index = $2 AND created_at >= now() - interval '24 hours'`, assetID, authIndex).Scan(&count)
	return count, err
}

// ListAssetAuthHealth returns credential indexes with at least three explicit
// rejections in the last day. A row is a review signal, not proof of expiry.
func (s *AssetStore) ListAssetAuthHealth() ([]AssetAuthHealth, error) {
	rows, err := s.db.Query(`
SELECT asset_id, auth_index, count(*)::int, max(created_at)
FROM asset_auth_rejections
WHERE created_at >= now() - interval '24 hours'
GROUP BY asset_id, auth_index
HAVING count(*) >= 3
ORDER BY max(created_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AssetAuthHealth, 0)
	for rows.Next() {
		var item AssetAuthHealth
		if err := rows.Scan(&item.AssetID, &item.AuthIndex, &item.RecentCount, &item.LastRejected); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
