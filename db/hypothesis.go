package db

import (
	"strings"
	"time"
)

// A3 攻击假设引擎（hypothesis ledger）。
//
// planner 的推理过去是隐式的：它选了一个方向，但「为什么选、验证了没、结论是什么」没有
// 一等公民记录。这里把推理显式化为可审计的假设账本：每条假设有陈述、依据、价值分、成本分、
// 状态（open|validating|confirmed|refuted）与证据。价值/成本分支撑收敛判据（高价值低成本
// 先打；连续证伪则该方向降权）。生成器从 findings/intents 确定性地派生候选假设。

type Hypothesis struct {
	ID         int64     `json:"id"`
	TaskID     string    `json:"task_id"`
	Statement  string    `json:"statement"`
	Rationale  string    `json:"rationale"`
	Status     string    `json:"status"` // open|validating|confirmed|refuted
	Evidence   string    `json:"evidence,omitempty"`
	ValueScore int       `json:"value_score"` // 1-5，命中后的价值
	CostScore  int       `json:"cost_score"`  // 1-5，验证成本
	Priority   float64   `json:"priority"`    // value/cost，服务端计算
	Source     string    `json:"source"`      // generated|manual
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (d *DB) ensureHypothesisSchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS attack_hypotheses (
    id          BIGSERIAL PRIMARY KEY,
    task_id     TEXT NOT NULL DEFAULT '',
    statement   TEXT NOT NULL DEFAULT '',
    rationale   TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open',
    evidence    TEXT NOT NULL DEFAULT '',
    value_score INT  NOT NULL DEFAULT 3,
    cost_score  INT  NOT NULL DEFAULT 3,
    source      TEXT NOT NULL DEFAULT 'manual',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_hyp_task ON attack_hypotheses(task_id, updated_at DESC);`)
}

func clampScore(n int) int {
	if n < 1 {
		return 1
	}
	if n > 5 {
		return 5
	}
	return n
}

func (d *DB) AddHypothesis(h *Hypothesis) (int64, error) {
	v, c := clampScore(h.ValueScore), clampScore(h.CostScore)
	status := strings.TrimSpace(h.Status)
	if status == "" {
		status = "open"
	}
	src := strings.TrimSpace(h.Source)
	if src == "" {
		src = "manual"
	}
	var id int64
	err := d.QueryRow(`INSERT INTO attack_hypotheses (task_id,statement,rationale,status,evidence,value_score,cost_score,source)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		strings.TrimSpace(h.TaskID), strings.TrimSpace(h.Statement), strings.TrimSpace(h.Rationale),
		status, strings.TrimSpace(h.Evidence), v, c, src).Scan(&id)
	return id, err
}

// AddHypothesisDedup inserts only if an identical statement does not already exist
// for the task (so the generator is idempotent across reruns).
func (d *DB) AddHypothesisDedup(h *Hypothesis) (int64, bool, error) {
	var existing int64
	err := d.QueryRow(`SELECT id FROM attack_hypotheses WHERE task_id=$1 AND statement=$2 LIMIT 1`,
		strings.TrimSpace(h.TaskID), strings.TrimSpace(h.Statement)).Scan(&existing)
	if err == nil {
		return existing, false, nil
	}
	if err.Error() != "sql: no rows in result set" && !strings.Contains(err.Error(), "attack_hypotheses") {
		return 0, false, err
	}
	id, e := d.AddHypothesis(h)
	return id, e == nil, e
}

func (d *DB) UpdateHypothesis(id int64, status, evidence string) error {
	_, err := d.Exec(`UPDATE attack_hypotheses SET
  status=COALESCE(NULLIF($1,''),status),
  evidence=CASE WHEN $2<>'' THEN $2 ELSE evidence END,
  updated_at=now() WHERE id=$3`, strings.TrimSpace(status), strings.TrimSpace(evidence), id)
	return err
}

func (d *DB) ListHypotheses(taskID string, limit int) ([]Hypothesis, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.Query(`SELECT id,task_id,statement,rationale,status,evidence,value_score,cost_score,source,created_at,updated_at
FROM attack_hypotheses WHERE task_id=$1
ORDER BY (CASE status WHEN 'confirmed' THEN 0 WHEN 'validating' THEN 1 WHEN 'open' THEN 2 ELSE 3 END),
         (value_score::float / GREATEST(cost_score,1)) DESC, updated_at DESC LIMIT $2`,
		strings.TrimSpace(taskID), limit)
	if err != nil {
		if strings.Contains(err.Error(), "attack_hypotheses") {
			return []Hypothesis{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []Hypothesis{}
	for rows.Next() {
		var h Hypothesis
		if err := rows.Scan(&h.ID, &h.TaskID, &h.Statement, &h.Rationale, &h.Status, &h.Evidence,
			&h.ValueScore, &h.CostScore, &h.Source, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		if h.CostScore < 1 {
			h.CostScore = 1
		}
		h.Priority = float64(h.ValueScore) / float64(h.CostScore)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (d *DB) DeleteHypothesis(id int64) error {
	_, err := d.Exec(`DELETE FROM attack_hypotheses WHERE id=$1`, id)
	return err
}
