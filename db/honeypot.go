package db

// 批 6 L1 蜜罐静态签名识别(HONEYPOT-DETECTION-DESIGN.md 二·L1):db 层只做
// 存取,签名匹配逻辑全部在 honeydetect 包。评分与证据由 server/agent 挂点在
// service 资产落库后写入;planner 注入与 UI 经这里读出。

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 蜜罐处置档(操作者对疑似蜜罐资产的决定)。
//
// 语义边界:处置只决定"要不要在这个方向上继续花资源",不改变平台的审批、
// 拦截、范围控制。系统默认是"单信号只降级交互",对应下面的 watch。
const (
	// HoneypotDispositionNone = 未处置。系统按单信号纪律自动降级交互。
	HoneypotDispositionNone = ""
	// HoneypotDispositionWatch = 持续观察(降级交互,不投递/不爆破/不利用)。
	HoneypotDispositionWatch = "watch"
	// HoneypotDispositionBlock = 确认蜜罐,封锁该方向,不再派意图。
	HoneypotDispositionBlock = "block"
	// HoneypotDispositionFalsePositive = 判定误报,恢复正常交互。
	HoneypotDispositionFalsePositive = "false_positive"
)

// HoneypotDispositions 是全部合法处置档。
var HoneypotDispositions = []string{
	HoneypotDispositionNone,
	HoneypotDispositionWatch,
	HoneypotDispositionBlock,
	HoneypotDispositionFalsePositive,
}

// ValidHoneypotDisposition 报告处置档是否合法。空串(未处置)合法。
func ValidHoneypotDisposition(d string) bool {
	for _, v := range HoneypotDispositions {
		if d == v {
			return true
		}
	}
	return false
}

// SetHoneypotScore 写入资产的蜜罐评分与证据。重复评估取更高分,证据(JSON 数组
// 文本)合并去重;评分不升且证据无新增时不动行(幂等)。
func (s *AssetStore) SetHoneypotScore(assetID int64, score float64, evidence []string) error {
	if assetID <= 0 || score <= 0 {
		return nil
	}
	var curScore float64
	var curEvidence string
	if err := s.db.QueryRow(
		`SELECT honeypot_score, COALESCE(honeypot_evidence,'') FROM assets WHERE id = $1`,
		assetID).Scan(&curScore, &curEvidence); err != nil {
		return err
	}
	merged := MergeHoneypotEvidence(curEvidence, evidence)
	if score < curScore {
		score = curScore // 取更高分
	}
	if score == curScore && merged == curEvidence {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE assets SET honeypot_score = $2, honeypot_evidence = $3 WHERE id = $1`,
		assetID, score, merged)
	return err
}

// MergeHoneypotEvidence 把新命中证据合并进已有证据(JSON 数组文本),去重;
// 旧值不是合法 JSON 数组时按无旧值处理(不丢新证据)。
func MergeHoneypotEvidence(existing string, add []string) string {
	var items []string
	if existing != "" {
		_ = json.Unmarshal([]byte(existing), &items)
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[it] = true
	}
	for _, it := range add {
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		items = append(items, it)
	}
	if len(items) == 0 {
		return ""
	}
	b, err := json.Marshal(items)
	if err != nil {
		return existing
	}
	return string(b)
}

// SetHoneypotDisposition 记录操作者对某疑似蜜罐资产的处置决定。
//
// 只允许改已被标记(score>0)的资产:没命中静态签名的资产没有"疑似蜜罐"这回事,
// 给它写处置决定只会制造噪声。非法档返回错误,不静默忽略。
func (s *AssetStore) SetHoneypotDisposition(assetID int64, disposition string) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id 非法")
	}
	d := strings.TrimSpace(disposition)
	if !ValidHoneypotDisposition(d) {
		return fmt.Errorf("处置档非法：%q（合法值：watch / block / false_positive / 空串=未处置）", disposition)
	}
	var score float64
	if err := s.db.QueryRow(`SELECT honeypot_score FROM assets WHERE id = $1`, assetID).Scan(&score); err != nil {
		return err
	}
	if score <= 0 {
		return fmt.Errorf("资产 #%d 没有蜜罐信号，无需处置", assetID)
	}
	_, err := s.db.Exec(`UPDATE assets SET honeypot_disposition = $2 WHERE id = $1`, assetID, d)
	return err
}

// HoneypotAsset 是 planner 注入用的一行疑似蜜罐资产。
type HoneypotAsset struct {
	ID          int64
	Label       string // url,否则 host:port
	Score       float64
	Evidence    string // JSON 数组文本
	Disposition string // 操作者处置决定（见 HoneypotDisposition*）
}

// HoneypotAssetsByTask 列出本任务 score>0 的资产,按评分降序,limit<=0 默认 20。
func (s *AssetStore) HoneypotAssetsByTask(taskID int64, limit int) ([]HoneypotAsset, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`
SELECT id, COALESCE(url,''), COALESCE(domain,''), COALESCE(ip,''), port,
       honeypot_score, COALESCE(honeypot_evidence,''), COALESCE(honeypot_disposition,'')
FROM assets
WHERE $1 = ANY(task_ids) AND honeypot_score > 0
ORDER BY honeypot_score DESC, id DESC
LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HoneypotAsset
	for rows.Next() {
		var h HoneypotAsset
		var urlv, domain, ip string
		var port *int
		if err := rows.Scan(&h.ID, &urlv, &domain, &ip, &port, &h.Score, &h.Evidence, &h.Disposition); err != nil {
			return nil, err
		}
		switch {
		case urlv != "":
			h.Label = urlv
		case port != nil:
			host := domain
			if host == "" {
				host = ip
			}
			h.Label = fmt.Sprintf("%s:%d", host, *port)
		default:
			h.Label = domain
			if h.Label == "" {
				h.Label = ip
			}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HoneypotFlaggedAsset 是资产列表里的「疑似蜜罐」虚标投影(UI 徽章用)。
type HoneypotFlaggedAsset struct {
	ID          int64   `json:"id"`
	Type        string  `json:"type"`
	Label       string  `json:"label"`
	Score       float64 `json:"score"`
	Evidence    string  `json:"evidence"`
	Disposition string  `json:"disposition"` // 操作者处置决定（见 HoneypotDisposition*）
	TaskIDs     []int64 `json:"task_ids"`
}

// HoneypotFlaggedAssets 列出所有 score>0 的资产(虚标视图)。taskID>0 时只列
// 属于该任务的;minScore>0 时按评分下限过滤;limit<=0 默认 200。
// 评分与证据都只来自 assets 表已落库的静态签名结果,不再重跑检测。
func (s *AssetStore) HoneypotFlaggedAssets(taskID int64, minScore float64, limit int) ([]HoneypotFlaggedAsset, error) {
	if limit <= 0 {
		limit = 200
	}
	q := `
SELECT id, type,
       COALESCE(url,''), COALESCE(domain,''), COALESCE(ip,''), port,
       honeypot_score, COALESCE(honeypot_evidence,''), COALESCE(honeypot_disposition,''),
       array_to_json(task_ids)::text
FROM assets
WHERE honeypot_score > 0`
	args := []any{}
	if minScore > 0 {
		q += " AND honeypot_score >= $1"
		args = append(args, minScore)
	}
	if taskID > 0 {
		q += fmt.Sprintf(" AND $%d = ANY(task_ids)", len(args)+1)
		args = append(args, taskID)
	}
	q += fmt.Sprintf(" ORDER BY honeypot_score DESC, id DESC LIMIT %d", limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HoneypotFlaggedAsset
	for rows.Next() {
		var h HoneypotFlaggedAsset
		var urlv, domain, ip string
		var port *int
		var taskIDsRaw []byte
		if err := rows.Scan(&h.ID, &h.Type, &urlv, &domain, &ip, &port,
			&h.Score, &h.Evidence, &h.Disposition, &taskIDsRaw); err != nil {
			return nil, err
		}
		switch {
		case urlv != "":
			h.Label = urlv
		case port != nil:
			host := domain
			if host == "" {
				host = ip
			}
			h.Label = fmt.Sprintf("%s:%d", host, *port)
		default:
			h.Label = domain
			if h.Label == "" {
				h.Label = ip
			}
		}
		if len(taskIDsRaw) > 0 {
			_ = json.Unmarshal(taskIDsRaw, &h.TaskIDs)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// CountHoneypotFlagged 统计「疑似蜜罐」虚标资产数量(评分 > 0)。
// taskID > 0 时限定任务。给前端标签页徽章用——徽章要在页面加载时就有数,
// 不能等用户点开蜜罐标签页才从面板里回传。
func (s *AssetStore) CountHoneypotFlagged(taskID int64) (int, error) {
	q := `SELECT COUNT(*) FROM assets WHERE honeypot_score > 0`
	var args []any
	if taskID > 0 {
		q += " AND $1 = ANY(task_ids)"
		args = append(args, taskID)
	}
	var n int
	if err := s.db.QueryRow(q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
