package db

import (
	"strings"
	"time"
)

// 代理订阅（proxy subscription）。
//
// 一条订阅就是一个分享链接 URL（base64 节点列表 / clash YAML / 通用订阅皆可）。节点解析、
// 测活、自动拉取与故障切换全部交给内置的 mihomo 代理核（见 server/proxycore）——本表只登记
// 订阅元信息。VERTEX 把全局出口代理指向代理核的本地入口，由核负责在多节点间选路/切换。

type ProxySub struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	Enabled     bool      `json:"enabled"`
	NodeCount   int       `json:"node_count"`   // 上次拉取解析出的节点数（展示用）
	LastFetched time.Time `json:"last_fetched"` // 上次成功拉取时间；零值=从未
	Note        string    `json:"note,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

func (d *DB) ensureProxySubSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS proxy_subs (
    id           BIGSERIAL PRIMARY KEY,
    name         TEXT NOT NULL DEFAULT '',
    url          TEXT NOT NULL DEFAULT '',
    enabled      BOOLEAN NOT NULL DEFAULT true,
    node_count   INT NOT NULL DEFAULT 0,
    last_fetched TIMESTAMPTZ,
    note         TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);`)
}

func (d *DB) AddProxySub(s *ProxySub) (int64, error) {
	var id int64
	err := d.QueryRow(`INSERT INTO proxy_subs (name,url,enabled,note)
VALUES ($1,$2,$3,$4) RETURNING id`,
		strings.TrimSpace(s.Name), strings.TrimSpace(s.URL), s.Enabled, strings.TrimSpace(s.Note)).Scan(&id)
	return id, err
}

func (d *DB) ListProxySubs() ([]ProxySub, error) {
	rows, err := d.Query(`SELECT id,name,url,enabled,node_count,
COALESCE(last_fetched, 'epoch'::timestamptz),note,created_at
FROM proxy_subs ORDER BY created_at ASC LIMIT 200`)
	if err != nil {
		if strings.Contains(err.Error(), "proxy_subs") {
			return []ProxySub{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []ProxySub{}
	for rows.Next() {
		var s ProxySub
		if err := rows.Scan(&s.ID, &s.Name, &s.URL, &s.Enabled, &s.NodeCount,
			&s.LastFetched, &s.Note, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) SetProxySubEnabled(id int64, enabled bool) error {
	_, err := d.Exec(`UPDATE proxy_subs SET enabled=$2 WHERE id=$1`, id, enabled)
	return err
}

func (d *DB) UpdateProxySubFetch(id int64, nodeCount int) error {
	_, err := d.Exec(`UPDATE proxy_subs SET node_count=$2, last_fetched=now() WHERE id=$1`, id, nodeCount)
	return err
}

func (d *DB) DeleteProxySub(id int64) error {
	_, err := d.Exec(`DELETE FROM proxy_subs WHERE id=$1`, id)
	return err
}
