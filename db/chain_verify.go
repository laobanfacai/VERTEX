package db

import (
	"database/sql"
	"strings"
	"time"
)

// 利用链真实验证结果（Exploit-Chain Verification Result）。
//
// exploit-chains 本身是离线推演（只投影剧本、不发包）。当操作者把某条链「交给 agent 实打验证」
// 后，agent 在授权范围内逐步落地，最终用 report_chain_verification 工具把结论写回这里：
// 这条链到底能不能走通（status）、证据/影响（evidence/impact）、以及可复现的利用 PoC（poc）。
// exploit-chains 读取时按 chain_key 把结论贴回对应的链，前端据此显示「已验证可用 / 不可用 /
// 部分可用 / 验证中」徽标与 PoC。
//
// 以 exploration_id + chain_key 为主键：server 侧 exploit_chain/exploit_verify 与 agent 侧
// 工具操作的都是同一任务的同一 ExplorationStore，expID 一致；chain_key 由
// chainKey(kind,title,findingIDs) 确定性生成，三方共用，保证推演链与验证结论对得上。

// ChainVerification 是一条链的验证结论。
type ChainVerification struct {
	ChainKey  string    `json:"chain_key"`
	Title     string    `json:"title"`
	Status    string    `json:"status"` // usable | not_usable | partial | pending
	Impact    string    `json:"impact"`
	Evidence  string    `json:"evidence"`
	PoC       string    `json:"poc"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (d *DB) ensureChainVerifySchema() {
	_, _ = d.Exec(`
CREATE TABLE IF NOT EXISTS exploration_chain_verifications (
    exploration_id BIGINT NOT NULL,
    chain_key      TEXT   NOT NULL,
    title          TEXT   NOT NULL DEFAULT '',
    status         TEXT   NOT NULL DEFAULT 'pending',
    impact         TEXT   NOT NULL DEFAULT '',
    evidence       TEXT   NOT NULL DEFAULT '',
    poc            TEXT   NOT NULL DEFAULT '',
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (exploration_id, chain_key)
);`)
}

// normChainStatus 把模型给的自由文本归一到四个合法状态之一。
func normChainStatus(s string) string {
	x := strings.ToLower(strings.TrimSpace(s))
	switch {
	case x == "usable" || x == "ok" || x == "success" || strings.Contains(x, "可用") || strings.Contains(x, "走通") || strings.Contains(x, "成功"):
		return "usable"
	case x == "partial" || strings.Contains(x, "部分") || strings.Contains(x, "partial"):
		return "partial"
	case x == "not_usable" || x == "fail" || x == "failed" || strings.Contains(x, "不可用") || strings.Contains(x, "打不通") || strings.Contains(x, "失败"):
		return "not_usable"
	case x == "pending" || x == "" || strings.Contains(x, "验证中") || strings.Contains(x, "进行中"):
		return "pending"
	}
	// 兜底：未知文本当作部分可用（有结论但未归类），避免丢信息。
	return "partial"
}

// UpsertChainVerification 写入/更新一条链的验证结论（按 exploration_id+chain_key 幂等覆盖）。
func (s *ExplorationStore) UpsertChainVerification(chainKey, title, status, impact, evidence, poc string) error {
	chainKey = strings.TrimSpace(chainKey)
	if chainKey == "" {
		return nil
	}
	_, err := s.db.Exec(`
INSERT INTO exploration_chain_verifications(exploration_id, chain_key, title, status, impact, evidence, poc, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7, now())
ON CONFLICT (exploration_id, chain_key) DO UPDATE SET
    title=CASE WHEN EXCLUDED.title<>'' THEN EXCLUDED.title ELSE exploration_chain_verifications.title END,
    status=EXCLUDED.status,
    impact=EXCLUDED.impact,
    evidence=EXCLUDED.evidence,
    poc=EXCLUDED.poc,
    updated_at=now()`,
		s.expID, chainKey, strings.TrimSpace(title), normChainStatus(status),
		strings.TrimSpace(impact), strings.TrimSpace(evidence), strings.TrimSpace(poc))
	return err
}

// MarkChainPending 在派发验证时预置一条「验证中」记录，让前端立刻显示进行中状态。
// 已存在结论（非 pending）时不覆盖，避免把上一次的真实结论抹成 pending。
func (s *ExplorationStore) MarkChainPending(chainKey, title string) error {
	chainKey = strings.TrimSpace(chainKey)
	if chainKey == "" {
		return nil
	}
	_, err := s.db.Exec(`
INSERT INTO exploration_chain_verifications(exploration_id, chain_key, title, status, updated_at)
VALUES ($1,$2,$3,'pending', now())
ON CONFLICT (exploration_id, chain_key) DO UPDATE SET
    title=CASE WHEN EXCLUDED.title<>'' THEN EXCLUDED.title ELSE exploration_chain_verifications.title END,
    status='pending',
    updated_at=now()
WHERE exploration_chain_verifications.status='pending' OR exploration_chain_verifications.status=''`,
		s.expID, chainKey, strings.TrimSpace(title))
	return err
}

// ChainVerifications 返回本 exploration 下所有链的验证结论，按 chain_key 索引。
func (s *ExplorationStore) ChainVerifications() (map[string]ChainVerification, error) {
	out := map[string]ChainVerification{}
	rows, err := s.db.Query(`
SELECT chain_key, title, status, impact, evidence, poc, updated_at
FROM exploration_chain_verifications WHERE exploration_id=$1`, s.expID)
	if err != nil {
		if strings.Contains(err.Error(), "exploration_chain_verifications") {
			return out, nil // 表还没建（旧库）→ 当作无结论
		}
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ChainVerification
		var ua sql.NullTime
		if err := rows.Scan(&v.ChainKey, &v.Title, &v.Status, &v.Impact, &v.Evidence, &v.PoC, &ua); err != nil {
			return out, err
		}
		if ua.Valid {
			v.UpdatedAt = ua.Time
		}
		out[v.ChainKey] = v
	}
	return out, rows.Err()
}
