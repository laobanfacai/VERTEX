package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	MaxTaskArtifactCount = 1000
	MaxTaskArtifactBytes = int64(2 << 30)
)

// ErrTaskArtifactQuota now only surfaces when a single new artifact cannot fit
// the whole per-task budget even after evicting every older artifact (i.e. the
// file alone exceeds the byte cap). Ordinary "full" cases are handled by
// evicting the oldest artifacts to make room, so a save no longer hard-fails.
var ErrTaskArtifactQuota = errors.New("任务证据附件配额不足（单个附件超过 2 GiB 上限，无法容纳）")

type TaskArtifact struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"task_id"`
	FindingID *int64    `json:"finding_id,omitempty"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	MediaType string    `json:"media_type"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	SourceURL string    `json:"source_url,omitempty"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateTaskArtifact inserts a new artifact, evicting the oldest artifacts of
// the same task when the per-task count or byte budget would otherwise be
// exceeded. The returned evicted slice carries the storage keys of rows that
// were deleted to make room, so the caller can remove the backing files after
// the transaction commits. A hard ErrTaskArtifactQuota is only returned when a
// single artifact cannot fit the budget even with the task emptied.
func (d *DB) CreateTaskArtifact(ctx context.Context, item TaskArtifact, storageKey string) (*TaskArtifact, []string, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM tasks WHERE id=$1 FOR UPDATE`, item.TaskID).Scan(&exists); err != nil {
		return nil, nil, err
	}
	if item.SizeBytes < 0 || item.SizeBytes > MaxTaskArtifactBytes {
		// A single file larger than the whole budget can never fit, even after
		// evicting everything; reject it rather than purge the task's evidence.
		return nil, nil, ErrTaskArtifactQuota
	}
	var count int
	var total int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(size_bytes),0) FROM task_artifacts WHERE task_id=$1`, item.TaskID).Scan(&count, &total); err != nil {
		return nil, nil, err
	}
	// Evict the oldest artifacts until both the count slot and the byte budget
	// can accommodate the incoming artifact. Oldest-first keeps the most recent
	// evidence, which is what an operator is most likely to still care about.
	var evicted []string
	for count+1 > MaxTaskArtifactCount || total+item.SizeBytes > MaxTaskArtifactBytes {
		var evID int64
		var evKey string
		var evSize int64
		err := tx.QueryRowContext(ctx, `SELECT id,storage_key,size_bytes FROM task_artifacts
WHERE task_id=$1 ORDER BY created_at ASC,id ASC LIMIT 1`, item.TaskID).Scan(&evID, &evKey, &evSize)
		if errors.Is(err, sql.ErrNoRows) {
			// Nothing left to evict but the new item still does not fit: should
			// not happen because the single-file guard above caps SizeBytes at
			// the budget, but fail safe rather than loop forever.
			return nil, nil, ErrTaskArtifactQuota
		}
		if err != nil {
			return nil, nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_artifacts WHERE id=$1`, evID); err != nil {
			return nil, nil, err
		}
		evicted = append(evicted, evKey)
		count--
		total -= evSize
	}
	if item.FindingID != nil {
		var findingTask int64
		if err := tx.QueryRowContext(ctx, `SELECT task_id FROM findings WHERE id=$1`, *item.FindingID).Scan(&findingTask); err != nil {
			return nil, nil, err
		}
		if findingTask != item.TaskID {
			return nil, nil, errors.New("finding_id 不属于当前任务")
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO task_artifacts(task_id,finding_id,name,kind,storage_key,media_type,size_bytes,sha256,source_url,note)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
RETURNING id,task_id,finding_id,name,kind,media_type,size_bytes,sha256,source_url,note,created_at`,
		item.TaskID, item.FindingID, item.Name, item.Kind, storageKey, item.MediaType, item.SizeBytes, item.SHA256, item.SourceURL, item.Note).
		Scan(&item.ID, &item.TaskID, &item.FindingID, &item.Name, &item.Kind, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.SourceURL, &item.Note, &item.CreatedAt)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return &item, evicted, nil
}

func (d *DB) ListTaskArtifacts(ctx context.Context, taskID, findingID int64) ([]TaskArtifact, error) {
	query := `SELECT id,task_id,finding_id,name,kind,media_type,size_bytes,sha256,source_url,note,created_at
FROM task_artifacts WHERE task_id=$1 AND ($2=0 OR finding_id=$2) ORDER BY created_at DESC,id DESC`
	rows, err := d.QueryContext(ctx, query, taskID, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TaskArtifact, 0)
	for rows.Next() {
		var item TaskArtifact
		if err := rows.Scan(&item.ID, &item.TaskID, &item.FindingID, &item.Name, &item.Kind, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.SourceURL, &item.Note, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (d *DB) GetTaskArtifact(ctx context.Context, id int64) (*TaskArtifact, string, error) {
	var item TaskArtifact
	var storageKey string
	err := d.QueryRowContext(ctx, `SELECT id,task_id,finding_id,name,kind,storage_key,media_type,size_bytes,sha256,source_url,note,created_at FROM task_artifacts WHERE id=$1`, id).
		Scan(&item.ID, &item.TaskID, &item.FindingID, &item.Name, &item.Kind, &storageKey, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.SourceURL, &item.Note, &item.CreatedAt)
	if err != nil {
		return nil, "", err
	}
	return &item, storageKey, nil
}

func (d *DB) DeleteTaskArtifact(ctx context.Context, id int64) (int64, string, error) {
	var taskID int64
	var key string
	err := d.QueryRowContext(ctx, `DELETE FROM task_artifacts WHERE id=$1 RETURNING task_id,storage_key`, id).Scan(&taskID, &key)
	return taskID, key, err
}

// BindTaskArtifactFinding associates an unbound artifact only when both rows belong
// to the same task. Existing bindings are never overwritten by this helper.
func (d *DB) BindTaskArtifactFinding(ctx context.Context, taskID, artifactID, findingID int64) (bool, error) {
	result, err := d.ExecContext(ctx, `UPDATE task_artifacts a SET finding_id=$3
WHERE a.id=$1 AND a.task_id=$2 AND a.finding_id IS NULL
AND EXISTS (SELECT 1 FROM findings f WHERE f.id=$3 AND f.task_id=$2)`, artifactID, taskID, findingID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
