package db

import (
	"strings"
	"time"
)

// 源码审计来源（code source）。
//
// 一个任务可附加一份或多份源码（上传的 ZIP 包、或 clone 的 GitHub 仓库）。文件落盘在
// 任务工作目录 <workRoot>/tasks/<taskID>/shared/code/<slug>/ 下（由 server 侧写入），
// 本表只登记元信息（来源、slug、文件数、字节数、状态）。源码交给 agent 用 read_source /
// grep_source / list_source_tree 自行审计——这里不做任何静态分析引擎，也绝不执行源码。

type CodeSource struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Kind      string    `json:"kind"`   // zip | github
	Name      string    `json:"name"`   // 人类可读名（仓库名 / 包名）
	Origin    string    `json:"origin"` // github url 或原始文件名
	Slug      string    `json:"slug"`   // 落盘子目录名（相对源码根）
	FileCount int       `json:"file_count"`
	ByteSize  int64     `json:"byte_size"`
	Status    string    `json:"status"` // ready | error
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (d *DB) ensureCodeSourceSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS code_sources (
    id          BIGSERIAL PRIMARY KEY,
    task_id     TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'zip',
    name        TEXT NOT NULL DEFAULT '',
    origin      TEXT NOT NULL DEFAULT '',
    slug        TEXT NOT NULL DEFAULT '',
    file_count  INT  NOT NULL DEFAULT 0,
    byte_size   BIGINT NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'ready',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_code_src_task ON code_sources(task_id, created_at DESC);`)
}

func (d *DB) AddCodeSource(c *CodeSource) (int64, error) {
	kind := strings.TrimSpace(c.Kind)
	if kind == "" {
		kind = "zip"
	}
	status := strings.TrimSpace(c.Status)
	if status == "" {
		status = "ready"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO code_sources (task_id,kind,name,origin,slug,file_count,byte_size,status,note)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		strings.TrimSpace(c.TaskID), kind, strings.TrimSpace(c.Name), strings.TrimSpace(c.Origin),
		strings.TrimSpace(c.Slug), c.FileCount, c.ByteSize, status, strings.TrimSpace(c.Note)).Scan(&id)
	return id, err
}

func (d *DB) ListCodeSources(taskID string) ([]CodeSource, error) {
	rows, err := d.Query(`SELECT id,task_id,kind,name,origin,slug,file_count,byte_size,status,note,created_at
FROM code_sources WHERE ($1='' OR task_id=$1) ORDER BY created_at DESC LIMIT 500`, strings.TrimSpace(taskID))
	if err != nil {
		if strings.Contains(err.Error(), "code_sources") {
			return []CodeSource{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []CodeSource{}
	for rows.Next() {
		var c CodeSource
		if err := rows.Scan(&c.ID, &c.TaskID, &c.Kind, &c.Name, &c.Origin, &c.Slug,
			&c.FileCount, &c.ByteSize, &c.Status, &c.Note, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetCodeSource(id int64) (*CodeSource, error) {
	var c CodeSource
	err := d.QueryRow(`SELECT id,task_id,kind,name,origin,slug,file_count,byte_size,status,note,created_at
FROM code_sources WHERE id=$1`, id).Scan(&c.ID, &c.TaskID, &c.Kind, &c.Name, &c.Origin, &c.Slug,
		&c.FileCount, &c.ByteSize, &c.Status, &c.Note, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) DeleteCodeSource(id int64) error {
	_, err := d.Exec(`DELETE FROM code_sources WHERE id=$1`, id)
	return err
}
