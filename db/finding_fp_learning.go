package db

import (
	"log"
	"strings"
	"time"
)

// 误报学习（False-Positive Learning）。
//
// 当操作者把一个漏洞判为「误报」时，我们从它的类别 + 名称抽一个稳定签名记进
// finding_fp_signatures，并累计命中次数与最近一次的理由。之后遇到类别/名称相同的
// 新漏洞，SuggestFalsePositive 会把历史误报作为「可能同样是误报」的提示返回给前端，
// 由操作者决定是否采信——永不自动改状态。这是一个纯确定性、基于签名归一化的学习层，
// 不依赖 LLM/embedding，重启后依然有效（全部落库）。

// FPSignature is one learned false-positive pattern.
type FPSignature struct {
	Signature string    `json:"signature"`
	VulnClass string    `json:"vulnclass"`
	NameNorm  string    `json:"name_norm"`
	SampleName string   `json:"sample_name"`
	Hits      int       `json:"hits"`
	Reason    string    `json:"reason,omitempty"`
	FirstAt   time.Time `json:"first_at"`
	LastAt    time.Time `json:"last_at"`
}

// FPSuggestion is returned for a live finding that matches a learned signature.
type FPSuggestion struct {
	Match      bool   `json:"match"`
	Signature  string `json:"signature,omitempty"`
	Hits       int    `json:"hits,omitempty"`
	Reason     string `json:"reason,omitempty"`
	SampleName string `json:"sample_name,omitempty"`
	Confidence string `json:"confidence,omitempty"` // low | medium | high
	Note       string `json:"note,omitempty"`
}

// ensureFPLearningSchema creates the learning table. Failure never blocks startup;
// the suggestion layer simply stays empty.
func (d *DB) ensureFPLearningSchema() {
	if _, err := d.Exec(`
CREATE TABLE IF NOT EXISTS finding_fp_signatures (
    signature   TEXT PRIMARY KEY,
    vulnclass   TEXT NOT NULL DEFAULT '',
    name_norm   TEXT NOT NULL DEFAULT '',
    sample_name TEXT NOT NULL DEFAULT '',
    hits        INT  NOT NULL DEFAULT 0,
    reason      TEXT NOT NULL DEFAULT '',
    first_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_fp_sig_vulnclass ON finding_fp_signatures(vulnclass);`); err != nil {
		log.Printf("[fp-learning] schema unavailable (%v); false-positive learning disabled", err)
	}
}

// fpSignature builds the stable key from a finding's class + name. Case/whitespace
// insensitive; a missing name falls back to the class alone.
func fpSignature(vulnclass, name string) (sig, classNorm, nameNorm string) {
	classNorm = strings.ToLower(strings.Join(strings.Fields(vulnclass), " "))
	nameNorm = strings.ToLower(strings.Join(strings.Fields(name), " "))
	sig = classNorm + "|" + nameNorm
	return sig, classNorm, nameNorm
}

// RecordFalsePositive upserts the signature for a finding an operator marked as a
// false positive, incrementing its hit count and refreshing the latest reason.
func (d *DB) RecordFalsePositive(vulnclass, name, reason string) error {
	sig, classNorm, nameNorm := fpSignature(vulnclass, name)
	if strings.TrimSpace(sig) == "|" {
		return nil // nothing identifiable to learn
	}
	sample := strings.TrimSpace(name)
	if sample == "" {
		sample = strings.TrimSpace(vulnclass)
	}
	_, err := d.Exec(`
INSERT INTO finding_fp_signatures (signature, vulnclass, name_norm, sample_name, hits, reason, first_at, last_at)
VALUES ($1,$2,$3,$4,1,$5,now(),now())
ON CONFLICT (signature) DO UPDATE SET
  hits = finding_fp_signatures.hits + 1,
  sample_name = CASE WHEN EXCLUDED.sample_name <> '' THEN EXCLUDED.sample_name ELSE finding_fp_signatures.sample_name END,
  reason = CASE WHEN btrim(EXCLUDED.reason) <> '' THEN EXCLUDED.reason ELSE finding_fp_signatures.reason END,
  last_at = now()`,
		sig, classNorm, nameNorm, sample, strings.TrimSpace(reason))
	return err
}

// SuggestFalsePositive reports whether a learned signature matches this finding.
// An exact class+name hit is the strongest; a class-only hit (same vulnclass marked
// FP before, different name) is a softer "worth a second look" nudge.
func (d *DB) SuggestFalsePositive(vulnclass, name string) (FPSuggestion, error) {
	sig, classNorm, nameNorm := fpSignature(vulnclass, name)
	// Exact signature first.
	var out FPSuggestion
	var hits int
	var reason, sample string
	err := d.QueryRow(`SELECT hits, reason, sample_name FROM finding_fp_signatures WHERE signature=$1`, sig).Scan(&hits, &reason, &sample)
	if err == nil && hits > 0 {
		out = FPSuggestion{Match: true, Signature: sig, Hits: hits, Reason: reason, SampleName: sample}
		switch {
		case hits >= 3:
			out.Confidence = "high"
		case hits == 2:
			out.Confidence = "medium"
		default:
			out.Confidence = "low"
		}
		out.Note = "历史上相同类别且相同名称的漏洞被判为误报"
		return out, nil
	}
	if err != nil && err.Error() != "sql: no rows in result set" {
		// table may not exist yet; treat as no match
		if strings.Contains(err.Error(), "finding_fp_signatures") {
			return FPSuggestion{Match: false}, nil
		}
	}
	// Class-only fallback (same vulnclass, any name) — only when there's a real name
	// to distinguish and at least two prior FPs in the class.
	if classNorm != "" && nameNorm != "" {
		var classHits int
		var cReason, cSample string
		err2 := d.QueryRow(`SELECT COALESCE(SUM(hits),0), COALESCE(MAX(reason),''), COALESCE(MAX(sample_name),'')
FROM finding_fp_signatures WHERE vulnclass=$1`, classNorm).Scan(&classHits, &cReason, &cSample)
		if err2 == nil && classHits >= 2 {
			return FPSuggestion{
				Match:      true,
				Signature:  classNorm + "|*",
				Hits:       classHits,
				Reason:     cReason,
				SampleName: cSample,
				Confidence: "low",
				Note:       "该类别此前多次出现误报，建议复核证据再确认",
			}, nil
		}
	}
	return FPSuggestion{Match: false}, nil
}

// ListFPSignatures returns the learned patterns, most-hit first, for the UI.
func (d *DB) ListFPSignatures(limit int) ([]FPSignature, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.Query(`SELECT signature, vulnclass, name_norm, sample_name, hits, reason, first_at, last_at
FROM finding_fp_signatures ORDER BY hits DESC, last_at DESC LIMIT $1`, limit)
	if err != nil {
		if strings.Contains(err.Error(), "finding_fp_signatures") {
			return []FPSignature{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := make([]FPSignature, 0, limit)
	for rows.Next() {
		var s FPSignature
		if err := rows.Scan(&s.Signature, &s.VulnClass, &s.NameNorm, &s.SampleName, &s.Hits, &s.Reason, &s.FirstAt, &s.LastAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ForgetFPSignature removes one learned pattern (operator override when a signature
// turns out to be a real class of bug after all).
func (d *DB) ForgetFPSignature(signature string) error {
	_, err := d.Exec(`DELETE FROM finding_fp_signatures WHERE signature=$1`, signature)
	return err
}
