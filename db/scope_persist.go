package db

import (
	"strings"
	"time"
)

// E2 范围硬防护 + D4 持久化/清理追踪（持久状态）。
//
// scope_rules：每任务的目标范围白名单/黑名单（host/CIDR/域后缀）。引擎在发包前应校验目标
// 落在白名单且不在黑名单内——平台这里持久化规则与一个确定性的「是否在范围内」判定。
// persistence_marks：授权测试中植入的持久化点登记（植入什么、在哪、如何清理），交付后据此
// 核对清理，避免遗留后门。

type TargetScopeRule struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Kind      string    `json:"kind"`    // allow | deny
	Pattern   string    `json:"pattern"` // host / 域后缀(.example.com) / ip
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type PersistenceMark struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Host      string    `json:"host"`
	Kind      string    `json:"kind"`     // webshell|cron|service|key|account|other
	Location  string    `json:"location"` // 路径/标识
	Cleanup   string    `json:"cleanup"`  // 清理指令/步骤
	Status    string    `json:"status"`   // active | cleaned
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (d *DB) ensureScopePersistSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS scope_rules (
    id         BIGSERIAL PRIMARY KEY,
    task_id    TEXT NOT NULL DEFAULT '',
    kind       TEXT NOT NULL DEFAULT 'allow',
    pattern    TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_scope_task ON scope_rules(task_id);
CREATE TABLE IF NOT EXISTS persistence_marks (
    id         BIGSERIAL PRIMARY KEY,
    task_id    TEXT NOT NULL DEFAULT '',
    host       TEXT NOT NULL DEFAULT '',
    kind       TEXT NOT NULL DEFAULT 'other',
    location   TEXT NOT NULL DEFAULT '',
    cleanup    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_persist_task ON persistence_marks(task_id, status);`)
}

func (d *DB) AddScopeRule(rl *TargetScopeRule) (int64, error) {
	kind := strings.ToLower(strings.TrimSpace(rl.Kind))
	if kind != "deny" {
		kind = "allow"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO scope_rules (task_id,kind,pattern,note) VALUES ($1,$2,$3,$4) RETURNING id`,
		strings.TrimSpace(rl.TaskID), kind, strings.ToLower(strings.TrimSpace(rl.Pattern)), strings.TrimSpace(rl.Note)).Scan(&id)
	return id, err
}

func (d *DB) ListScopeRules(taskID string) ([]TargetScopeRule, error) {
	rows, err := d.Query(`SELECT id,task_id,kind,pattern,note,created_at FROM scope_rules WHERE task_id=$1 ORDER BY id`, strings.TrimSpace(taskID))
	if err != nil {
		if strings.Contains(err.Error(), "scope_rules") {
			return []TargetScopeRule{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []TargetScopeRule{}
	for rows.Next() {
		var rl TargetScopeRule
		if err := rows.Scan(&rl.ID, &rl.TaskID, &rl.Kind, &rl.Pattern, &rl.Note, &rl.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rl)
	}
	return out, rows.Err()
}

func (d *DB) DeleteScopeRule(id int64) error {
	_, err := d.Exec(`DELETE FROM scope_rules WHERE id=$1`, id)
	return err
}

// matchPattern reports whether target matches a rule pattern. A pattern beginning
// with '.' is a domain suffix match; otherwise exact host or substring-of-host.
func matchPattern(target, pattern string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" || target == "" {
		return false
	}
	if strings.HasPrefix(pattern, ".") {
		return strings.HasSuffix(target, pattern) || target == strings.TrimPrefix(pattern, ".")
	}
	return target == pattern
}

// CheckScope evaluates a target against a task's rules. If any deny matches → out of
// scope. If allow rules exist, the target must match at least one. With no allow
// rules, anything not denied is in scope (deny-list-only mode).
func (d *DB) CheckScope(taskID, target string) (inScope bool, reason string, err error) {
	rules, err := d.ListScopeRules(taskID)
	if err != nil {
		return false, "规则读取失败", err
	}
	hasAllow := false
	allowHit := false
	for _, rl := range rules {
		if rl.Kind == "deny" && matchPattern(target, rl.Pattern) {
			return false, "命中黑名单：" + rl.Pattern, nil
		}
		if rl.Kind == "allow" {
			hasAllow = true
			if matchPattern(target, rl.Pattern) {
				allowHit = true
			}
		}
	}
	if hasAllow && !allowHit {
		return false, "不在白名单范围内", nil
	}
	return true, "在范围内", nil
}

func (d *DB) AddPersistenceMark(m *PersistenceMark) (int64, error) {
	kind := strings.TrimSpace(m.Kind)
	if kind == "" {
		kind = "other"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO persistence_marks (task_id,host,kind,location,cleanup,status)
VALUES ($1,$2,$3,$4,$5,'active') RETURNING id`,
		strings.TrimSpace(m.TaskID), strings.TrimSpace(m.Host), kind,
		strings.TrimSpace(m.Location), strings.TrimSpace(m.Cleanup)).Scan(&id)
	return id, err
}

func (d *DB) ListPersistenceMarks(taskID string) ([]PersistenceMark, error) {
	rows, err := d.Query(`SELECT id,task_id,host,kind,location,cleanup,status,created_at,updated_at
FROM persistence_marks WHERE task_id=$1 ORDER BY (status='active') DESC, updated_at DESC`, strings.TrimSpace(taskID))
	if err != nil {
		if strings.Contains(err.Error(), "persistence_marks") {
			return []PersistenceMark{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []PersistenceMark{}
	for rows.Next() {
		var m PersistenceMark
		if err := rows.Scan(&m.ID, &m.TaskID, &m.Host, &m.Kind, &m.Location, &m.Cleanup, &m.Status, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) SetPersistenceStatus(id int64, status string) error {
	status = strings.TrimSpace(status)
	if status != "cleaned" {
		status = "active"
	}
	_, err := d.Exec(`UPDATE persistence_marks SET status=$1,updated_at=now() WHERE id=$2`, status, id)
	return err
}
