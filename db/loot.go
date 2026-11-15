package db

import (
	"strings"
	"time"
)

// D1 凭证与战利品库（loot store）。
//
// 横向移动与权限提升的前提是：在一个任务树里，前面拿到的凭证/令牌/cookie/密钥/会话
// 能被后续子任务自动复用。这里提供一个按任务（父任务树）共享的战利品表。value 只存
// 前缀预览（脱敏），完整值不落库——平台只记录「拿到了什么、从哪拿的、能用在哪」，真正
// 的凭据使用由引擎在运行时注入，避免明文长期留存。

type LootItem struct {
	ID            int64     `json:"id"`
	TaskID        string    `json:"task_id"`
	Kind          string    `json:"kind"`  // credential|token|cookie|key|session|hash|host
	Label         string    `json:"label"` // 人类可读标识，如 "admin@app / 登录会话"
	ValuePreview  string    `json:"value_preview"`
	ScopeAsset    string    `json:"scope_asset,omitempty"` // 适用资产（host/url），供复用匹配
	SourceFinding string    `json:"source_finding,omitempty"`
	Note          string    `json:"note,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func (d *DB) ensureLootSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS loot_items (
    id             BIGSERIAL PRIMARY KEY,
    task_id        TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL DEFAULT 'credential',
    label          TEXT NOT NULL DEFAULT '',
    value_preview  TEXT NOT NULL DEFAULT '',
    scope_asset    TEXT NOT NULL DEFAULT '',
    source_finding TEXT NOT NULL DEFAULT '',
    note           TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_loot_task ON loot_items(task_id, created_at DESC);`)
}

// redactPreview keeps only a short, non-reversible hint of a secret value.
func redactPreview(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	n := len(v)
	switch {
	case n <= 4:
		return "****"
	case n <= 12:
		return v[:2] + "****"
	default:
		return v[:4] + "…****(" + itoaD(n) + ")"
	}
}

func itoaD(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (d *DB) AddLoot(it *LootItem) (int64, error) {
	kind := strings.TrimSpace(it.Kind)
	if kind == "" {
		kind = "credential"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO loot_items (task_id,kind,label,value_preview,scope_asset,source_finding,note)
VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		strings.TrimSpace(it.TaskID), kind, strings.TrimSpace(it.Label),
		redactPreview(it.ValuePreview), strings.TrimSpace(it.ScopeAsset),
		strings.TrimSpace(it.SourceFinding), strings.TrimSpace(it.Note)).Scan(&id)
	return id, err
}

func (d *DB) ListLoot(taskID string, limit int) ([]LootItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.Query(`SELECT id,task_id,kind,label,value_preview,scope_asset,source_finding,note,created_at
FROM loot_items WHERE ($1='' OR task_id=$1) ORDER BY created_at DESC LIMIT $2`, strings.TrimSpace(taskID), limit)
	if err != nil {
		if strings.Contains(err.Error(), "loot_items") {
			return []LootItem{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []LootItem{}
	for rows.Next() {
		var it LootItem
		if err := rows.Scan(&it.ID, &it.TaskID, &it.Kind, &it.Label, &it.ValuePreview,
			&it.ScopeAsset, &it.SourceFinding, &it.Note, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (d *DB) DeleteLoot(id int64) error {
	_, err := d.Exec(`DELETE FROM loot_items WHERE id=$1`, id)
	return err
}
