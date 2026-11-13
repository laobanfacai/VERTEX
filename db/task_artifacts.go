package db

import (
	"context"
	"errors"
	"time"
)

const (
	MaxTaskArtifactCount = 300
	MaxTaskArtifactBytes = int64(500 << 20)
)

var ErrTaskArtifactQuota = errors.New("任务证据附件配额已满（最多 300 件 / 500 MiB）")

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

func (d *DB) CreateTaskArtifact(ctx context.Context, item TaskArtifact, storageKey string) (*TaskArtifact, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM tasks WHERE id=$1 FOR UPDATE`, item.TaskID).Scan(&exists); err != nil {
		return nil, err
	}
	var count int
	var total int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(size_bytes),0) FROM task_artifacts WHERE task_id=$1`, item.TaskID).Scan(&count, &total); err != nil {
		return nil, err
	}
	if count >= MaxTaskArtifactCount || item.SizeBytes < 0 || total > MaxTaskArtifactBytes-item.SizeBytes {
		return nil, ErrTaskArtifactQuota
	}
	if item.FindingID != nil {
		var findingTask int64
		if err := tx.QueryRowContext(ctx, `SELECT task_id FROM findings WHERE id=$1`, *item.FindingID).Scan(&findingTask); err != nil {
			return nil, err
		}
		if findingTask != item.TaskID {
			return nil, errors.New("finding_id 不属于当前任务")
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO task_artifacts(task_id,finding_id,name,kind,storage_key,media_type,size_bytes,sha256,source_url,note)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
RETURNING id,task_id,finding_id,name,kind,media_type,size_bytes,sha256,source_url,note,created_at`,
		item.TaskID, item.FindingID, item.Name, item.Kind, storageKey, item.MediaType, item.SizeBytes, item.SHA256, item.SourceURL, item.Note).
		Scan(&item.ID, &item.TaskID, &item.FindingID, &item.Name, &item.Kind, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.SourceURL, &item.Note, &item.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &item, nil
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
