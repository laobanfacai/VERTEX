package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrFindingMergeConflict = errors.New("漏洞不满足合并条件")

// FindingMergeCandidate is a same-task, weak-match suggestion. It is never
// applied automatically; an operator must explicitly choose the merge action.
type FindingMergeCandidate struct {
	Finding *DBFinding `json:"finding"`
	Reason  string     `json:"reason"`
}

func (d *DB) ListFindingMergeCandidates(findingID int64) ([]FindingMergeCandidate, error) {
	rows, err := d.Query(`SELECT c.id,
CASE WHEN lower(btrim(c.name))=lower(btrim(f.name)) AND lower(btrim(c.vulnclass))=lower(btrim(f.vulnclass))
     THEN '名称与类别相同' ELSE '类别相同且关联资产有交集' END
FROM findings f
JOIN findings c ON c.task_id=f.task_id AND c.id<>f.id
WHERE f.id=$1 AND f.task_id IS NOT NULL
  AND c.status IN ('pending','in_progress','confirmed')
  AND ((lower(btrim(c.name))=lower(btrim(f.name)) AND lower(btrim(c.vulnclass))=lower(btrim(f.vulnclass)))
       OR (lower(btrim(c.vulnclass))=lower(btrim(f.vulnclass)) AND EXISTS(
          SELECT 1 FROM jsonb_array_elements_text(f.asset_ids) a
          JOIN jsonb_array_elements_text(c.asset_ids) b ON b.value=a.value)))
ORDER BY c.created_at DESC,c.id DESC LIMIT 20`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type row struct {
		id     int64
		reason string
	}
	var matches []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.reason); err != nil {
			return nil, err
		}
		matches = append(matches, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]FindingMergeCandidate, 0, len(matches))
	for _, item := range matches {
		finding, err := d.GetFinding(item.id)
		if err != nil {
			return nil, err
		}
		if finding != nil {
			out = append(out, FindingMergeCandidate{Finding: finding, Reason: item.reason})
		}
	}
	return out, nil
}

// MergeFindingsInto keeps the selected target as the canonical row. Sources are
// preserved as duplicate records for audit; evidence, anchors, reports and traffic
// bindings are appended/moved atomically and the target timeline records provenance.
func (d *DB) MergeFindingsInto(ctx context.Context, taskID, targetID int64, sourceIDs []int64, reason string) (*DBFinding, error) {
	if taskID <= 0 || targetID <= 0 || len(sourceIDs) == 0 {
		return nil, ErrFindingMergeConflict
	}
	err := d.WithEvidenceTx(ctx, func(tx *sql.Tx) error {
		var targetTask sql.NullInt64
		var targetNode int64
		var targetStatus, targetAssets, targetSeverity string
		if err := tx.QueryRow(`SELECT task_id,COALESCE(node_id,0),status,asset_ids::text,severity FROM findings WHERE id=$1 FOR UPDATE`, targetID).Scan(&targetTask, &targetNode, &targetStatus, &targetAssets, &targetSeverity); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrFindingNotFound
			}
			return err
		}
		if !targetTask.Valid || targetTask.Int64 != taskID || !mergeableFindingStatus(targetStatus) {
			return ErrFindingMergeConflict
		}
		seen := map[int64]bool{targetID: true}
		assets := mergeFindingAssets(targetAssets, nil)
		changed := false
		for _, sourceID := range sourceIDs {
			if sourceID <= 0 || seen[sourceID] {
				continue
			}
			seen[sourceID] = true
			var sourceTask sql.NullInt64
			var sourceNode int64
			var sourceStatus, sourceName, evidence, report, worker, severity, sourceAssets string
			if err := tx.QueryRow(`SELECT f.task_id,COALESCE(f.node_id,0),f.status,f.name,f.evidence,f.report,f.worker,f.severity,f.asset_ids::text
FROM findings f WHERE f.id=$1 FOR UPDATE`, sourceID).Scan(&sourceTask, &sourceNode, &sourceStatus, &sourceName, &evidence, &report, &worker, &severity, &sourceAssets); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrFindingMergeConflict
				}
				return err
			}
			if !sourceTask.Valid || sourceTask.Int64 != taskID || !mergeableFindingStatus(sourceStatus) {
				return ErrFindingMergeConflict
			}
			var sourceAssetIDs []int64
			_ = json.Unmarshal([]byte(sourceAssets), &sourceAssetIDs)
			assets = mergeFindingAssets(assets, sourceAssetIDs)
			stamp := time.Now().UTC().Format("2006-01-02 15:04:05")
			note := strings.TrimSpace(reason)
			if note == "" {
				note = "人工确认合并"
			}
			appendix := fmt.Sprintf("\n\n--- 人工合并来源 #%d：%s（%s，%s UTC；%s）---\n%s", sourceID, sourceName, worker, stamp, note, evidence)
			if strings.TrimSpace(report) != "" {
				appendix += "\n\n来源详细报告：\n" + report
			}
			targetSeverity = higherFindingSeverity(targetSeverity, severity)
			if _, err := tx.Exec(`UPDATE findings SET evidence=evidence || $2,asset_ids=$3::jsonb,severity=$4,merge_count=merge_count+1,last_merged_at=now(),evidence_version=evidence_version+1 WHERE id=$1`, targetID, appendix, assets, targetSeverity); err != nil {
				return err
			}
			if targetNode > 0 {
				if _, err := tx.Exec(`UPDATE exploration_nodes SET payload=jsonb_set(jsonb_set(payload,'{severity}',to_jsonb($3::text),true),'{evidence,poc}',to_jsonb(COALESCE(payload->'evidence'->>'poc','') || $2),true) WHERE id=$1`, targetNode, appendix, targetSeverity); err != nil {
					return err
				}
				if sourceNode > 0 {
					if _, err := tx.Exec(`INSERT INTO exploration_anchors(node_id,asset_id) SELECT $1,asset_id FROM exploration_anchors WHERE node_id=$2 ON CONFLICT DO NOTHING`, targetNode, sourceNode); err != nil {
						return err
					}
				}
			}
			var trafficIDs []string
			trafficRows, err := tx.Query(`SELECT snapshot_id FROM finding_traffic_bindings WHERE finding_id=$1 ORDER BY position,id`, sourceID)
			if err != nil {
				return err
			}
			for trafficRows.Next() {
				var id string
				if err := trafficRows.Scan(&id); err != nil {
					trafficRows.Close()
					return err
				}
				trafficIDs = append(trafficIDs, id)
			}
			if err := trafficRows.Err(); err != nil {
				trafficRows.Close()
				return err
			}
			if err := trafficRows.Close(); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE traffic_evidence_snapshots s SET unreferenced_at=NULL WHERE EXISTS(SELECT 1 FROM finding_traffic_bindings b WHERE b.finding_id=$1 AND b.snapshot_id=s.id)`, sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO finding_traffic_bindings(finding_id,snapshot_id,role,note,position,created_at)
SELECT $1,b.snapshot_id,b.role,b.note,b.position+COALESCE((SELECT MAX(position)+1 FROM finding_traffic_bindings WHERE finding_id=$1),0),b.created_at
FROM finding_traffic_bindings b WHERE b.finding_id=$2 ON CONFLICT(finding_id,snapshot_id) DO NOTHING`, targetID, sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM finding_traffic_bindings WHERE finding_id=$1`, sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO finding_fingerprint_aliases(task_id,fingerprint,finding_id)
SELECT task_id,fingerprint,$2 FROM findings WHERE id=$1 AND fingerprint<>''
UNION SELECT task_id,fingerprint,$2 FROM finding_fingerprint_aliases WHERE finding_id=$1
ON CONFLICT(task_id,fingerprint) DO UPDATE SET finding_id=EXCLUDED.finding_id`, sourceID, targetID); err != nil {
				return err
			}
			trafficJSON, _ := json.Marshal(trafficIDs)
			sourceAssetJSON, _ := json.Marshal(sourceAssetIDs)
			if _, err := tx.Exec(`INSERT INTO finding_updates(finding_id,source_finding_id,kind,worker,summary,evidence,asset_ids,traffic_ids)
VALUES($1,$2,'manual_merge','operator',$3,$4,$5,$6)`, targetID, sourceID, note, evidence, string(sourceAssetJSON), string(trafficJSON)); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE findings SET status='duplicate',merged_into_id=$2,last_merged_at=now(),evidence_version=evidence_version+1 WHERE id=$1`, sourceID, targetID); err != nil {
				return err
			}
			changed = true
		}
		if !changed {
			return ErrFindingMergeConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d.GetFinding(targetID)
}

func mergeableFindingStatus(status string) bool {
	return status == FindingPending || status == FindingInProgress || status == FindingConfirmed
}
