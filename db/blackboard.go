package db

import (
	"strings"
	"time"
)

// A2 共享黑板 + 资产认领锁（orchestration coordination）。
//
// 多 Agent 编排派生出的多路子任务若各打各的，会撞车、重复、互相不知道对方拿到了什么。
// 这里给一个任务树提供两张协同表：
//   - board_entries：共享黑板，任一路把发现/进展/线索写上去，其他路读得到。
//   - asset_claims：资产认领锁，一路在打某个资产前先认领，别路看到已被认领就避开。
// 这是控制面状态；真正的实时读写由引擎在运行时驱动，这里保证跨子任务可见与持久。

type BoardEntry struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Lane      string    `json:"lane"` // 写入方（哪一路/角色）
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	CreatedAt time.Time `json:"created_at"`
}

type AssetClaim struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	AssetKey  string    `json:"asset_key"` // host/url/标识
	ClaimedBy string    `json:"claimed_by"`
	Status    string    `json:"status"` // claimed|released|done
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (d *DB) ensureBlackboardSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS board_entries (
    id         BIGSERIAL PRIMARY KEY,
    task_id    TEXT NOT NULL DEFAULT '',
    lane       TEXT NOT NULL DEFAULT '',
    key        TEXT NOT NULL DEFAULT '',
    value      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_board_task ON board_entries(task_id, created_at DESC);
CREATE TABLE IF NOT EXISTS asset_claims (
    id         BIGSERIAL PRIMARY KEY,
    task_id    TEXT NOT NULL DEFAULT '',
    asset_key  TEXT NOT NULL DEFAULT '',
    claimed_by TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'claimed',
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(task_id, asset_key)
);`)
}

func (d *DB) AddBoardEntry(e *BoardEntry) (int64, error) {
	var id int64
	err := d.QueryRow(`INSERT INTO board_entries (task_id,lane,key,value) VALUES ($1,$2,$3,$4) RETURNING id`,
		strings.TrimSpace(e.TaskID), strings.TrimSpace(e.Lane), strings.TrimSpace(e.Key), strings.TrimSpace(e.Value)).Scan(&id)
	return id, err
}

func (d *DB) ListBoard(taskID string, limit int) ([]BoardEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 300
	}
	rows, err := d.Query(`SELECT id,task_id,lane,key,value,created_at FROM board_entries
WHERE task_id=$1 ORDER BY created_at DESC LIMIT $2`, strings.TrimSpace(taskID), limit)
	if err != nil {
		if strings.Contains(err.Error(), "board_entries") {
			return []BoardEntry{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []BoardEntry{}
	for rows.Next() {
		var e BoardEntry
		if err := rows.Scan(&e.ID, &e.TaskID, &e.Lane, &e.Key, &e.Value, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ClaimAsset tries to claim an asset for a lane. Returns (claim, acquired). If the
// asset is already actively claimed by another lane, acquired=false and the existing
// claim is returned so the caller can back off.
func (d *DB) ClaimAsset(taskID, assetKey, by, note string) (AssetClaim, bool, error) {
	taskID, assetKey, by = strings.TrimSpace(taskID), strings.TrimSpace(assetKey), strings.TrimSpace(by)
	var existing AssetClaim
	err := d.QueryRow(`SELECT id,task_id,asset_key,claimed_by,status,note,created_at,updated_at
FROM asset_claims WHERE task_id=$1 AND asset_key=$2`, taskID, assetKey).Scan(
		&existing.ID, &existing.TaskID, &existing.AssetKey, &existing.ClaimedBy,
		&existing.Status, &existing.Note, &existing.CreatedAt, &existing.UpdatedAt)
	if err == nil {
		if existing.Status == "claimed" && existing.ClaimedBy != by {
			return existing, false, nil // held by another lane
		}
		// re-claim / takeover of a released or own claim
		_, e := d.Exec(`UPDATE asset_claims SET claimed_by=$1,status='claimed',note=$2,updated_at=now()
WHERE id=$3`, by, strings.TrimSpace(note), existing.ID)
		existing.ClaimedBy, existing.Status = by, "claimed"
		return existing, e == nil, e
	}
	if err.Error() != "sql: no rows in result set" && !strings.Contains(err.Error(), "asset_claims") {
		return AssetClaim{}, false, err
	}
	var c AssetClaim
	e := d.QueryRow(`INSERT INTO asset_claims (task_id,asset_key,claimed_by,status,note)
VALUES ($1,$2,$3,'claimed',$4) RETURNING id,created_at,updated_at`,
		taskID, assetKey, by, strings.TrimSpace(note)).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
	if e != nil {
		return AssetClaim{}, false, e
	}
	c.TaskID, c.AssetKey, c.ClaimedBy, c.Status, c.Note = taskID, assetKey, by, "claimed", strings.TrimSpace(note)
	return c, true, nil
}

func (d *DB) UpdateClaimStatus(id int64, status string) error {
	status = strings.TrimSpace(status)
	if status != "released" && status != "done" && status != "claimed" {
		status = "released"
	}
	_, err := d.Exec(`UPDATE asset_claims SET status=$1,updated_at=now() WHERE id=$2`, status, id)
	return err
}

func (d *DB) ListClaims(taskID string) ([]AssetClaim, error) {
	rows, err := d.Query(`SELECT id,task_id,asset_key,claimed_by,status,note,created_at,updated_at
FROM asset_claims WHERE task_id=$1 ORDER BY updated_at DESC LIMIT 500`, strings.TrimSpace(taskID))
	if err != nil {
		if strings.Contains(err.Error(), "asset_claims") {
			return []AssetClaim{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []AssetClaim{}
	for rows.Next() {
		var c AssetClaim
		if err := rows.Scan(&c.ID, &c.TaskID, &c.AssetKey, &c.ClaimedBy, &c.Status, &c.Note, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
