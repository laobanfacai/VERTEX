package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"wsartex/notify"
)

var (
	ErrEvidenceConflict = errors.New("流量证据已变更，请刷新后重试")
	ErrFindingNotFound  = errors.New("漏洞不存在")
	ErrEvidenceNotFound = errors.New("流量证据不存在")
)

// This lock covers the evidence filesystem as well as its SQL references. All
// processes sharing the database use it, including readers, exports and GC.
const findingEvidenceLockKey int64 = 7337741004

func (d *DB) WithEvidenceTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, findingEvidenceLockKey); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type TrafficRef struct {
	TrafficID string `json:"traffic_id"`
	Role      string `json:"role"`
	Note      string `json:"note"`
}

func NormalizeTrafficRefs(refs []TrafficRef) ([]TrafficRef, error) {
	out := make([]TrafficRef, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		ref.TrafficID = strings.TrimSpace(ref.TrafficID)
		if ref.TrafficID == "" {
			return nil, errors.New("traffic_id 不能为空")
		}
		if ref.Role == "" {
			ref.Role = "supporting"
		}
		if !ValidTrafficRole(ref.Role) {
			return nil, fmt.Errorf("无效的流量用途 %q", ref.Role)
		}
		if !seen[ref.TrafficID] {
			out = append(out, ref)
			seen[ref.TrafficID] = true
		}
	}
	return out, nil
}

func ValidTrafficRole(role string) bool {
	return role == "baseline" || role == "proof" || role == "verification" || role == "supporting"
}

type TrafficEvidenceSnapshot struct {
	ID              string    `json:"id"`
	SourceTrafficID string    `json:"source_traffic_id"`
	CapturedAt      int64     `json:"captured_at"`
	URL             string    `json:"url"`
	Method          string    `json:"method"`
	Status          int       `json:"status"`
	ContentType     string    `json:"content_type"`
	ReqHead         string    `json:"req_head,omitempty"`
	RespHead        string    `json:"resp_head,omitempty"`
	ReqHash         string    `json:"req_hash"`
	RespHash        string    `json:"resp_hash"`
	ReqLen          int64     `json:"req_len"`
	RespLen         int64     `json:"resp_len"`
	CreatedAt       time.Time `json:"created_at"`
}

type FindingTrafficBinding struct {
	ID         int64                   `json:"id,string"`
	FindingID  int64                   `json:"finding_id,string"`
	SnapshotID string                  `json:"snapshot_id"`
	Role       string                  `json:"role"`
	Note       string                  `json:"note"`
	Position   int                     `json:"position"`
	CreatedAt  time.Time               `json:"created_at"`
	Snapshot   TrafficEvidenceSnapshot `json:"snapshot"`
}

type FindingTraffic struct {
	FindingID     int64                   `json:"finding_id,string"`
	Version       int64                   `json:"version"`
	ReportVersion int64                   `json:"report_version"`
	Bindings      []FindingTrafficBinding `json:"bindings"`
}

type PreparedTrafficEvidence struct {
	Ref      TrafficRef
	Snapshot TrafficEvidenceSnapshot
}

// Normalize makes the snapshot's text columns safe for PostgreSQL. URL and the
// head blocks come straight off the wire, so a target answering with a non-UTF-8
// header (a GBK `Content-Disposition: filename=…`, a NUL byte) would otherwise
// abort the INSERT and roll back the whole finding — losing a confirmed finding
// over a malformed response header. Applied before hashing so the ID always
// matches the bytes that actually land in the table.
func (s TrafficEvidenceSnapshot) Normalize() TrafficEvidenceSnapshot {
	s.SourceTrafficID = utf8Clean(s.SourceTrafficID)
	s.URL = utf8Clean(s.URL)
	s.Method = utf8Clean(s.Method)
	s.ContentType = utf8Clean(s.ContentType)
	s.ReqHead = utf8Clean(s.ReqHead)
	s.RespHead = utf8Clean(s.RespHead)
	return s
}

func TrafficSnapshotID(snapshot TrafficEvidenceSnapshot) string {
	snapshot = snapshot.Normalize()
	snapshot.ID = ""
	snapshot.CreatedAt = time.Time{}
	raw, _ := json.Marshal(snapshot)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// LockTaskEvidenceTx serializes writes with archive queueing (which locks the
// same task row). Once queued, its snapshot must not acquire new evidence.
func LockTaskEvidenceTx(tx *sql.Tx, taskID int64) error {
	if taskID == 0 {
		return nil
	}
	var deleted sql.NullTime
	if err := tx.QueryRow(`SELECT deleted_at FROM tasks WHERE id=$1 FOR UPDATE`, taskID).Scan(&deleted); err != nil {
		return err
	}
	if deleted.Valid {
		return ErrTaskArchiveState
	}
	var state string
	err := tx.QueryRow(`SELECT state FROM task_archives WHERE task_id=$1`, taskID).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && state != ArchiveFailed {
		return ErrTaskArchiveState
	}
	return nil
}

func LockFindingEvidenceTx(tx *sql.Tx, findingID int64, version *int64) error {
	var taskID sql.NullInt64
	if err := tx.QueryRow(`SELECT task_id FROM findings WHERE id=$1`, findingID).Scan(&taskID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFindingNotFound
		}
		return err
	}
	if err := LockTaskEvidenceTx(tx, taskID.Int64); err != nil {
		return err
	}
	var current int64
	if err := tx.QueryRow(`SELECT evidence_version FROM findings WHERE id=$1 FOR UPDATE`, findingID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFindingNotFound
		}
		return err
	}
	if version != nil && *version != current {
		return ErrEvidenceConflict
	}
	return nil
}

func InsertEvidenceSnapshotTx(tx *sql.Tx, s TrafficEvidenceSnapshot) error {
	if s.ID != TrafficSnapshotID(s) {
		return errors.New("证据快照元数据哈希不匹配")
	}
	// The ID was computed over the normalized form; store those same bytes.
	id := s.ID
	s = s.Normalize()
	s.ID = id
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
	_, err := tx.Exec(`INSERT INTO traffic_evidence_snapshots
(id,source_traffic_id,captured_at,url,method,status,content_type,req_head,resp_head,req_hash,resp_hash,req_len,resp_len,created_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT(id) DO NOTHING`,
		s.ID, s.SourceTrafficID, s.CapturedAt, s.URL, s.Method, s.Status, s.ContentType, s.ReqHead, s.RespHead, s.ReqHash, s.RespHash, s.ReqLen, s.RespLen, s.CreatedAt)
	return err
}

func AddFindingTrafficTx(tx *sql.Tx, findingID int64, prepared []PreparedTrafficEvidence) error {
	var position int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position)+1,0) FROM finding_traffic_bindings WHERE finding_id=$1`, findingID).Scan(&position); err != nil {
		return err
	}
	changed := false
	for _, item := range prepared {
		if err := InsertEvidenceSnapshotTx(tx, item.Snapshot); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE traffic_evidence_snapshots SET unreferenced_at=NULL WHERE id=$1`, item.Snapshot.ID); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO finding_traffic_bindings(finding_id,snapshot_id,role,note,position)
VALUES($1,$2,$3,$4,$5) ON CONFLICT(finding_id,snapshot_id) DO NOTHING`, findingID, item.Snapshot.ID, item.Ref.Role, item.Ref.Note, position)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n > 0 {
			changed = true
			position++
		}
	}
	if changed {
		return bumpEvidenceVersionTx(tx, findingID)
	}
	return nil
}

func bumpEvidenceVersionTx(tx *sql.Tx, findingID int64) error {
	_, err := tx.Exec(`UPDATE findings SET evidence_version=evidence_version+1 WHERE id=$1`, findingID)
	return err
}

func FindingTrafficTx(tx *sql.Tx, findingID int64) (*FindingTraffic, error) {
	out := &FindingTraffic{FindingID: findingID, Bindings: []FindingTrafficBinding{}}
	if err := tx.QueryRow(`SELECT evidence_version,report_evidence_version FROM findings WHERE id=$1`, findingID).Scan(&out.Version, &out.ReportVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrFindingNotFound
		}
		return nil, err
	}
	rows, err := tx.Query(`SELECT b.id,b.finding_id,b.snapshot_id,b.role,b.note,b.position,b.created_at,to_jsonb(s)
FROM finding_traffic_bindings b JOIN traffic_evidence_snapshots s ON s.id=b.snapshot_id WHERE b.finding_id=$1 ORDER BY b.position,b.id`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b FindingTrafficBinding
		var raw []byte
		if err := rows.Scan(&b.ID, &b.FindingID, &b.SnapshotID, &b.Role, &b.Note, &b.Position, &b.CreatedAt, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &b.Snapshot); err != nil {
			return nil, err
		}
		out.Bindings = append(out.Bindings, b)
	}
	return out, rows.Err()
}

func (d *DB) GetFindingTraffic(ctx context.Context, findingID int64) (out *FindingTraffic, err error) {
	err = d.WithEvidenceTx(ctx, func(tx *sql.Tx) error { var e error; out, e = FindingTrafficTx(tx, findingID); return e })
	return
}

func (d *DB) EditFindingTraffic(ctx context.Context, findingID, bindingID, version int64, role, note *string, remove bool, order []int64) error {
	if role != nil && !ValidTrafficRole(*role) {
		return errors.New("无效的流量用途")
	}
	return d.WithEvidenceTx(ctx, func(tx *sql.Tx) error {
		if err := LockFindingEvidenceTx(tx, findingID, &version); err != nil {
			return err
		}
		if order != nil {
			current, err := FindingTrafficTx(tx, findingID)
			if err != nil {
				return err
			}
			if len(order) != len(current.Bindings) {
				return ErrEvidenceConflict
			}
			ids := map[int64]bool{}
			for _, b := range current.Bindings {
				ids[b.ID] = true
			}
			for position, id := range order {
				if !ids[id] {
					return ErrEvidenceConflict
				}
				delete(ids, id)
				if _, err := tx.Exec(`UPDATE finding_traffic_bindings SET position=$1 WHERE finding_id=$2 AND id=$3`, position, findingID, id); err != nil {
					return err
				}
			}
		} else {
			var res sql.Result
			var err error
			if remove {
				res, err = tx.Exec(`DELETE FROM finding_traffic_bindings WHERE finding_id=$1 AND id=$2`, findingID, bindingID)
			} else {
				res, err = tx.Exec(`UPDATE finding_traffic_bindings SET role=COALESCE($3,role),note=COALESCE($4,note) WHERE finding_id=$1 AND id=$2`, findingID, bindingID, role, note)
			}
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrEvidenceNotFound
			}
		}
		return bumpEvidenceVersionTx(tx, findingID)
	})
}

type RecordFindingInput struct {
	TaskID, ExplorationID, IntentID                      int64
	VulnClass, Name, Severity, Summary, Evidence, Worker string
	RootCauseKey, Endpoint, HTTPMethod, Parameter        string
	AssetIDs                                             []int64
	CrossTaskNotifyDedup                                 bool
}

type RecordedFinding struct {
	FindingID         int64           `json:"finding_id,string"`
	NodeID            int64           `json:"finding_node_id,string"`
	Traffic           *FindingTraffic `json:"traffic"`
	Identity          FindingIdentity `json:"identity"`
	Duplicate         bool            `json:"duplicate,omitempty"`
	MergeCandidates   []int64         `json:"merge_candidates,omitempty"`
	CrossTaskDupTasks []int64         `json:"cross_task_duplicate_tasks,omitempty"`
}

type FindingIdentity struct {
	RootCauseKey string `json:"root_cause_key,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
	HTTPMethod   string `json:"http_method,omitempty"`
	Parameter    string `json:"parameter,omitempty"`
}

func findingIdentity(in RecordFindingInput) FindingIdentity {
	return FindingIdentity{RootCauseKey: strings.TrimSpace(in.RootCauseKey), Endpoint: strings.TrimSpace(in.Endpoint), HTTPMethod: strings.ToUpper(strings.TrimSpace(in.HTTPMethod)), Parameter: normalizeFindingParameter(in.Parameter)}
}

func findingMergeCandidateIDsTx(tx *sql.Tx, findingID int64) ([]int64, error) {
	rows, err := tx.Query(`SELECT c.id FROM findings f JOIN findings c ON c.task_id=f.task_id AND c.id<>f.id
WHERE f.id=$1 AND f.task_id IS NOT NULL AND c.status IN ('pending','in_progress','confirmed')
AND ((lower(btrim(c.name))=lower(btrim(f.name)) AND lower(btrim(c.vulnclass))=lower(btrim(f.vulnclass)))
 OR (lower(btrim(c.vulnclass))=lower(btrim(f.vulnclass)) AND EXISTS(
   SELECT 1 FROM jsonb_array_elements_text(f.asset_ids) a JOIN jsonb_array_elements_text(c.asset_ids) b ON b.value=a.value)))
ORDER BY c.created_at DESC,c.id DESC LIMIT 20`, findingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0, 8)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func crossTaskFindingDuplicateTasksTx(tx *sql.Tx, taskID int64, fingerprint string) ([]int64, error) {
	if taskID <= 0 || fingerprint == "" {
		return nil, nil
	}
	rows, err := tx.Query(`SELECT DISTINCT a.task_id FROM finding_fingerprint_aliases a
JOIN findings f ON f.id=a.finding_id
JOIN tasks t ON t.id=a.task_id AND t.deleted_at IS NULL
WHERE a.fingerprint=$1 AND a.task_id<>$2 AND f.status IN ('pending','in_progress','confirmed')
ORDER BY a.task_id LIMIT 20`, fingerprint, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// findingFingerprint uses the most specific available identity. HTTP method and
// parameter are part of endpoint identity so distinct inputs on the same route do
// not collapse into one finding. Query values are intentionally ignored.
func findingFingerprint(in RecordFindingInput) string {
	name := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(in.Name))), " ")
	class := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(in.VulnClass))), " ")
	if class == "" {
		return ""
	}
	method := strings.ToUpper(strings.TrimSpace(in.HTTPMethod))
	if method == "" {
		method = "*"
	}
	parameter := normalizeFindingParameter(in.Parameter)
	if parameter == "" {
		parameter = findingQueryParameters(in)
	}
	identity := ""
	if root := normalizeFindingKey(in.RootCauseKey); root != "" {
		// Dedup by root cause, but keep distinct exploitable endpoints under the
		// same root as separate findings (looser dedup, nearer per-endpoint
		// granularity) rather than collapsing them all into one row.
		identity = "root|" + root
		if endpoint := normalizeFindingEndpoint(in.Endpoint); endpoint != "" {
			identity += "|endpoint|" + endpoint + "|" + method + "|" + parameter
		}
	} else if location := findingLocation(in); strings.HasPrefix(location, "CVE-") {
		identity = "cve|" + location
	} else if endpoint := normalizeFindingEndpoint(in.Endpoint); endpoint != "" {
		identity = "endpoint|" + endpoint + "|" + method + "|" + parameter
	} else if location := findingLocation(in); location != "" {
		identity = "endpoint|" + location + "|" + method + "|" + parameter
	} else if name != "" {
		identity = "asset|" + name
	} else {
		return ""
	}
	ids := append([]int64(nil), in.AssetIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	parts := make([]string, 0, len(ids))
	last := int64(-1)
	for _, id := range ids {
		if id > 0 && id != last {
			parts = append(parts, strconv.FormatInt(id, 10))
			last = id
		}
	}
	if strings.HasPrefix(identity, "root|") || strings.HasPrefix(identity, "cve|") {
		parts = nil
	} else if strings.HasPrefix(identity, "endpoint|") && !strings.HasPrefix(identity, "endpoint|/") {
		// An absolute endpoint is an anchor; a path-only route still needs asset scope.
		parts = nil
	} else if len(parts) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(class + "|" + identity + "|" + strings.Join(parts, ",")))
	return hex.EncodeToString(sum[:16])
}

// legacyFindingFingerprint preserves dedup continuity for rows created before
// method/parameter-aware identity was introduced. It is only consulted when the
// current report has no explicit identity fields or URL query parameters.
func legacyFindingFingerprint(in RecordFindingInput) string {
	name := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(in.Name))), " ")
	class := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(in.VulnClass))), " ")
	if name == "" || class == "" {
		return ""
	}
	location := findingLocation(in)
	ids := append([]int64(nil), in.AssetIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	parts := make([]string, 0, len(ids))
	last := int64(-1)
	for _, id := range ids {
		if id > 0 && id != last {
			parts = append(parts, strconv.FormatInt(id, 10))
			last = id
		}
	}
	if strings.HasPrefix(location, "CVE-") {
		parts = nil
		name = ""
	}
	if len(parts) == 0 && location == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(class + "|" + name + "|" + strings.Join(parts, ",") + "|" + location))
	return hex.EncodeToString(sum[:16])
}

func canUseLegacyFindingFingerprint(in RecordFindingInput) bool {
	return strings.TrimSpace(in.RootCauseKey) == "" && strings.TrimSpace(in.Endpoint) == "" &&
		strings.TrimSpace(in.HTTPMethod) == "" && strings.TrimSpace(in.Parameter) == "" && findingQueryParameters(in) == ""
}

func normalizeFindingKey(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

func normalizeFindingParameter(value string) string {
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(value)), func(r rune) bool { return r == ',' || r == ';' })
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	sort.Strings(parts)
	unique := parts[:0]
	for _, part := range parts {
		if part != "" && (len(unique) == 0 || unique[len(unique)-1] != part) {
			unique = append(unique, part)
		}
	}
	return strings.Join(unique, ",")
}

func normalizeFindingEndpoint(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	if u.Host != "" {
		u.Host = strings.ToLower(u.Host)
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if path == "" {
		path = "/"
	}
	return strings.ToLower(u.Host) + path
}

func findingQueryParameters(in RecordFindingInput) string {
	values := []string{in.Endpoint, in.Name, in.Summary, in.Evidence}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		candidate := value
		if value != in.Endpoint {
			candidate = findingURLPattern.FindString(value)
		}
		u, err := url.Parse(candidate)
		if err != nil || u.RawQuery == "" {
			continue
		}
		keys := make([]string, 0, len(u.Query()))
		for key := range u.Query() {
			keys = append(keys, strings.ToLower(strings.TrimSpace(key)))
		}
		sort.Strings(keys)
		return strings.Join(keys, ",")
	}
	return ""
}

var findingURLPattern = regexp.MustCompile(`(?i)https?://[^\s"'<>）)，,]+`)
var findingCVEPattern = regexp.MustCompile(`(?i)\bCVE-\d{4}-\d{4,}\b`)

func findingLocation(in RecordFindingInput) string {
	for _, text := range []string{in.Name, in.Summary, in.Evidence} {
		if cve := findingCVEPattern.FindString(text); cve != "" {
			return strings.ToUpper(cve)
		}
	}
	if endpoint := normalizeFindingEndpoint(in.Endpoint); endpoint != "" {
		return endpoint
	}
	for _, text := range []string{in.Name, in.Summary, in.Evidence} {
		candidate := findingURLPattern.FindString(text)
		if candidate == "" {
			continue
		}
		u, err := url.Parse(strings.TrimRight(candidate, ".;:!"))
		if err == nil && u.Host != "" {
			path := strings.TrimRight(u.EscapedPath(), "/")
			if path == "" {
				path = "/"
			}
			return strings.ToLower(u.Host) + path
		}
	}
	return ""
}

func mergeFindingAssets(existing string, additional []int64) string {
	var current []int64
	_ = json.Unmarshal([]byte(existing), &current)
	seen := make(map[int64]bool, len(current)+len(additional))
	merged := make([]int64, 0, len(current)+len(additional))
	for _, id := range append(current, additional...) {
		if id > 0 && !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
	b, _ := json.Marshal(merged)
	return string(b)
}

// severityRank orders finding severities; unknown/empty ranks as 0.
func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

func higherFindingSeverity(current, incoming string) string {
	if severityRank(incoming) > severityRank(current) {
		return incoming
	}
	return current
}

// highImpactClassMarkers are normalized (lowercase, separators stripped)
// substrings of a vuln class that denote a confirmed server-side compromise.
// Matched against the class field only (a controlled taxonomy), never the
// free-text name, to avoid false positives from substrings like "rce" in
// "source" or "resource".
var highImpactClassMarkers = []string{
	"commandinjection", "oscommand", "remotecodeexecution", "codeexecution",
	"deserialization", "sqlinjection", "authenticationbypass", "authnbypass",
	"authorizationbypass", "accounttakeover", "privilegeescalation",
	"serversidetemplateinjection", "templateinjection", "xxe",
	"arbitraryfilewrite", "arbitraryfileupload", "unrestrictedfileupload",
	"webshell", "ssrftointernal",
	// common Chinese taxonomy terms
	"命令注入", "远程代码执行", "代码执行", "反序列化", "sql注入",
	"认证绕过", "身份认证绕过", "授权绕过", "越权", "权限提升",
	"模板注入", "任意文件写", "任意文件上传", "文件上传漏洞", "身份绕过",
}

// normalizeSeverityClass lowercases a vuln class and strips separators so class
// labels like "SQL Injection" / "sql-injection" / "SQL 注入" normalize alike.
func normalizeSeverityClass(class string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(class) {
		switch r {
		case ' ', '-', '_', '/', '.', ':', '（', '）', '(', ')':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// severityFloor is the ingest-side backstop for the severity rubric shipped in
// the skills. The report_finding severity is the model's own argument and tends
// to under-call verified server-side compromise (a confirmed RCE / auth-bypass
// / data-exfil reported as "medium"). When the class is unambiguously
// high-impact AND the model already graded the finding at least "medium" (so it
// is a real finding, not a speculative "maybe"), we raise a floor of "high". We
// never touch low or unknown grades — VERTEX's conservatism on weak signals is
// kept — and we never auto-assign "critical", which stays the model's judgment.
func severityFloor(in RecordFindingInput) string {
	r := severityRank(in.Severity)
	if r < 2 || r >= 3 { // leave low/unknown alone; high/critical already clear
		return in.Severity
	}
	class := normalizeSeverityClass(in.VulnClass)
	if class == "" {
		return in.Severity
	}
	for _, kw := range highImpactClassMarkers {
		if strings.Contains(class, kw) {
			return "high"
		}
	}
	return in.Severity
}

func appendFindingUpdateTx(tx *sql.Tx, findingID int64, kind string, in RecordFindingInput, summary, evidence string, prepared []PreparedTrafficEvidence) error {
	identity := make([]string, 0, 4)
	if v := strings.TrimSpace(in.RootCauseKey); v != "" {
		identity = append(identity, "root="+v)
	}
	if v := strings.TrimSpace(in.Endpoint); v != "" {
		identity = append(identity, "endpoint="+v)
	}
	if v := strings.TrimSpace(in.HTTPMethod); v != "" {
		identity = append(identity, "method="+strings.ToUpper(v))
	}
	if v := strings.TrimSpace(in.Parameter); v != "" {
		identity = append(identity, "parameter="+v)
	}
	if len(identity) > 0 {
		summary = strings.TrimSpace(summary + "\nIdentity: " + strings.Join(identity, "; "))
	}
	assets, _ := json.Marshal(in.AssetIDs)
	if in.AssetIDs == nil {
		assets = []byte("[]")
	}
	trafficIDs := make([]string, 0, len(prepared))
	for _, p := range prepared {
		if id := strings.TrimSpace(p.Ref.TrafficID); id != "" {
			trafficIDs = append(trafficIDs, id)
		}
	}
	traffic, _ := json.Marshal(trafficIDs)
	_, err := tx.Exec(`INSERT INTO finding_updates(finding_id,kind,worker,intent_id,summary,evidence,asset_ids,traffic_ids)
VALUES($1,$2,$3,NULLIF($4,0),$5,$6,$7,$8)`, findingID, kind, in.Worker, in.IntentID, summary, evidence, string(assets), string(traffic))
	return err
}

func mergeFindingReportTx(tx *sql.Tx, findingID int64, fingerprint string, in RecordFindingInput, prepared []PreparedTrafficEvidence) (*RecordedFinding, error) {
	var nodeID int64
	var oldAssets, oldSeverity string
	if err := tx.QueryRow(`SELECT COALESCE(node_id,0),asset_ids::text,severity FROM findings WHERE id=$1 FOR UPDATE`, findingID).Scan(&nodeID, &oldAssets, &oldSeverity); err != nil {
		return nil, err
	}
	stamp := time.Now().UTC().Format("2006-01-02 15:04:05")
	appendix := fmt.Sprintf("\n\n--- Evidence update by %s at %s UTC ---\n%s", in.Worker, stamp, in.Evidence)
	assets := mergeFindingAssets(oldAssets, in.AssetIDs)
	severity := higherFindingSeverity(oldSeverity, in.Severity)
	if _, err := tx.Exec(`UPDATE findings SET evidence=evidence || $2, asset_ids=$3::jsonb, severity=$4,
merge_count=merge_count+1, last_merged_at=now(), evidence_version=evidence_version+1 WHERE id=$1`, findingID, appendix, assets, severity); err != nil {
		return nil, err
	}
	if nodeID > 0 {
		if _, err := tx.Exec(`UPDATE exploration_nodes SET payload=jsonb_set(jsonb_set(payload,'{severity}',to_jsonb($3::text),true),'{evidence,poc}',to_jsonb(COALESCE(payload->'evidence'->>'poc','') || $2),true) WHERE id=$1`, nodeID, appendix, severity); err != nil {
			return nil, err
		}
		for _, assetID := range in.AssetIDs {
			if _, err := tx.Exec(`INSERT INTO exploration_anchors(node_id,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, nodeID, assetID); err != nil {
				return nil, err
			}
		}
	}
	if in.IntentID > 0 && nodeID > 0 {
		if _, err := tx.Exec(`INSERT INTO exploration_edges(exploration_id,src_id,rel,dst_id) SELECT $1,$2,$3,$4 WHERE NOT EXISTS (SELECT 1 FROM exploration_edges WHERE exploration_id=$1 AND src_id=$2 AND rel=$3 AND dst_id=$4)`, in.ExplorationID, in.IntentID, RelYields, nodeID); err != nil {
			return nil, err
		}
	}
	if err := appendFindingUpdateTx(tx, findingID, "merge", in, in.Summary, in.Evidence, prepared); err != nil {
		return nil, err
	}
	if fingerprint != "" && in.TaskID > 0 {
		if _, err := tx.Exec(`INSERT INTO finding_fingerprint_aliases(task_id,fingerprint,finding_id) VALUES($1,$2,$3) ON CONFLICT(task_id,fingerprint) DO UPDATE SET finding_id=EXCLUDED.finding_id`, in.TaskID, fingerprint, findingID); err != nil {
			return nil, err
		}
	}
	if err := AddFindingTrafficTx(tx, findingID, prepared); err != nil {
		return nil, err
	}
	out := &RecordedFinding{FindingID: findingID, NodeID: nodeID, Identity: findingIdentity(in), Duplicate: true}
	var err error
	out.Traffic, err = FindingTrafficTx(tx, findingID)
	return out, err
}

// ctx 由调用方传入本次事务所用的上下文（而非在内部取 context.Background）：
// 事务内新加的推送事件写入同样应受调用方的取消与超时约束。
func RecordFindingTx(ctx context.Context, tx *sql.Tx, in RecordFindingInput, prepared []PreparedTrafficEvidence) (*RecordedFinding, error) {
	if err := LockTaskEvidenceTx(tx, in.TaskID); err != nil {
		return nil, err
	}
	if in.TaskID > 0 {
		var expID int64
		if err := tx.QueryRow(`SELECT exploration_id FROM tasks WHERE id=$1`, in.TaskID).Scan(&expID); err != nil {
			return nil, err
		}
		if expID != in.ExplorationID {
			return nil, errors.New("漏洞所属任务与探索记录不匹配")
		}
	}
	if in.IntentID > 0 {
		var ok bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM exploration_nodes WHERE id=$1 AND exploration_id=$2 AND kind='intent')`, in.IntentID, in.ExplorationID).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("intent_id 必须是本任务的意图（关联任务意图只读）")
		}
	}
	// Enforce the severity rubric server-side: raise a floor for confirmed
	// high-impact classes the model under-graded. Applied before dedup/merge so
	// the canonical insert and any later merge both see the corrected severity.
	in.Severity = severityFloor(in)

	// Exact same-task dedup is performed under the transaction lock. Evidence,
	// traffic references, asset anchors and the intent edge all join the canonical
	// record atomically; resolved/closed findings remain eligible for a fresh row.
	fingerprint := findingFingerprint(in)
	if in.TaskID > 0 && fingerprint != "" {
		var existingID int64
		err := tx.QueryRow(`SELECT f.id FROM finding_fingerprint_aliases a JOIN findings f ON f.id=a.finding_id
WHERE a.task_id=$1 AND a.fingerprint=$2 AND f.status IN ('pending','in_progress','confirmed') FOR UPDATE OF f`, in.TaskID, fingerprint).Scan(&existingID)
		if err == sql.ErrNoRows && canUseLegacyFindingFingerprint(in) {
			legacy := legacyFindingFingerprint(in)
			if legacy != "" && legacy != fingerprint {
				err = tx.QueryRow(`SELECT f.id FROM finding_fingerprint_aliases a JOIN findings f ON f.id=a.finding_id
WHERE a.task_id=$1 AND a.fingerprint=$2 AND f.status IN ('pending','in_progress','confirmed') FOR UPDATE OF f`, in.TaskID, legacy).Scan(&existingID)
			}
		}
		if err == sql.ErrNoRows {
			// Pre-migration records have an empty fingerprint; compare their normalized
			// identity once and merge into the existing canonical row without rewriting history.
			rows, queryErr := tx.Query(`SELECT id,vulnclass,name,asset_ids::text,summary,evidence FROM findings WHERE task_id=$1 AND fingerprint='' AND status IN ('pending','in_progress','confirmed') AND lower(btrim(vulnclass))=lower(btrim($2)) AND lower(btrim(name))=lower(btrim($3)) ORDER BY id FOR UPDATE`, in.TaskID, in.VulnClass, in.Name)
			if queryErr != nil {
				return nil, queryErr
			}
			for rows.Next() {
				var id int64
				var class, name, rawAssets, summary, evidence string
				if scanErr := rows.Scan(&id, &class, &name, &rawAssets, &summary, &evidence); scanErr != nil {
					rows.Close()
					return nil, scanErr
				}
				var ids []int64
				_ = json.Unmarshal([]byte(rawAssets), &ids)
				if findingFingerprint(RecordFindingInput{VulnClass: class, Name: name, AssetIDs: ids, Summary: summary, Evidence: evidence}) == fingerprint {
					existingID = id
					break
				}
			}
			if rowsErr := rows.Err(); rowsErr != nil {
				rows.Close()
				return nil, rowsErr
			}
			if closeErr := rows.Close(); closeErr != nil {
				return nil, closeErr
			}
			if existingID > 0 {
				err = nil
				if _, err = tx.Exec(`UPDATE findings SET fingerprint=$2 WHERE id=$1 AND fingerprint=''`, existingID, fingerprint); err != nil {
					return nil, err
				}
				if _, err = tx.Exec(`INSERT INTO finding_fingerprint_aliases(task_id,fingerprint,finding_id) VALUES($1,$2,$3) ON CONFLICT(task_id,fingerprint) DO UPDATE SET finding_id=EXCLUDED.finding_id`, in.TaskID, fingerprint, existingID); err != nil {
					return nil, err
				}
			}
		}
		if err == nil {
			return mergeFindingReportTx(tx, existingID, fingerprint, in, prepared)
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
	}
	payload, _ := json.Marshal(map[string]any{"vulnclass": in.VulnClass, "name": in.Name, "severity": in.Severity, "summary": in.Summary, "identity": map[string]string{"root_cause_key": in.RootCauseKey, "endpoint": in.Endpoint, "http_method": in.HTTPMethod, "parameter": in.Parameter}, "evidence": map[string]any{"by": in.Worker, "poc": in.Evidence}})
	out := &RecordedFinding{Identity: findingIdentity(in)}
	if err := tx.QueryRow(`INSERT INTO exploration_nodes(exploration_id,kind,payload,priority,state,origin)
VALUES($1,'finding',$2,9,'confirmed',$3) RETURNING id`, in.ExplorationID, string(payload), in.Worker).Scan(&out.NodeID); err != nil {
		return nil, err
	}
	for _, asset := range in.AssetIDs {
		if _, err := tx.Exec(`INSERT INTO exploration_anchors(node_id,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, out.NodeID, asset); err != nil {
			return nil, err
		}
	}
	if in.IntentID > 0 {
		if _, err := tx.Exec(`INSERT INTO exploration_edges(exploration_id,src_id,rel,dst_id) VALUES($1,$2,$3,$4)`, in.ExplorationID, in.IntentID, RelYields, out.NodeID); err != nil {
			return nil, err
		}
	}
	assets := in.AssetIDs
	if assets == nil {
		assets = []int64{}
	}
	raw, _ := json.Marshal(assets)
	if err := tx.QueryRow(`INSERT INTO findings(task_id,node_id,vulnclass,name,severity,summary,evidence,worker,asset_ids,fingerprint)
VALUES(NULLIF($1,0),$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, in.TaskID, out.NodeID, in.VulnClass, in.Name, in.Severity, in.Summary, in.Evidence, in.Worker, string(raw), fingerprint).Scan(&out.FindingID); err != nil {
		return nil, err
	}
	if fingerprint != "" && in.TaskID > 0 {
		if _, err := tx.Exec(`INSERT INTO finding_fingerprint_aliases(task_id,fingerprint,finding_id) VALUES($1,$2,$3) ON CONFLICT(task_id,fingerprint) DO NOTHING`, in.TaskID, fingerprint, out.FindingID); err != nil {
			return nil, err
		}
	}
	if err := appendFindingUpdateTx(tx, out.FindingID, "initial", in, in.Summary, in.Evidence, prepared); err != nil {
		return nil, err
	}
	if in.CrossTaskNotifyDedup {
		if duplicateTasks, dedupErr := crossTaskFindingDuplicateTasksTx(tx, in.TaskID, fingerprint); dedupErr == nil {
			out.CrossTaskDupTasks = duplicateTasks
		}
	}
	// 在**同一事务**里登记一条推送事件：提交即保证「漏洞落库」与「推送任务存在」
	// 原子一致，不存在提交成功却没入队、消息永久丢失的窗口。
	// 这里的失败被隔离在保存点上、不影响漏洞写入（见函数注释），因此忽略返回值。
	if !in.CrossTaskNotifyDedup || len(out.CrossTaskDupTasks) == 0 {
		RecordNotificationEventTx(ctx, tx, notify.EventFindingCreated, out.FindingID, notify.Snapshot{
			Kind:      notify.EventFindingCreated,
			FindingID: out.FindingID,
			TaskID:    in.TaskID,
			VulnClass: in.VulnClass,
			Name:      in.Name,
			Severity:  in.Severity,
			Summary:   in.Summary,
			AssetIDs:  assets,
		})
	}
	if err := AddFindingTrafficTx(tx, out.FindingID, prepared); err != nil {
		return nil, err
	}
	mergeCandidates, err := findingMergeCandidateIDsTx(tx, out.FindingID)
	if err != nil {
		return nil, err
	}
	out.MergeCandidates = mergeCandidates
	out.Traffic, err = FindingTrafficTx(tx, out.FindingID)
	return out, err
}

// RecordFinding is the atomic legacy/no-recorder path used by tools and tests.
func (s *ExplorationStore) RecordFinding(ctx context.Context, in RecordFindingInput) (out *RecordedFinding, err error) {
	in.ExplorationID = s.expID
	err = s.db.WithEvidenceTx(ctx, func(tx *sql.Tx) error { var e error; out, e = RecordFindingTx(ctx, tx, in, nil); return e })
	return
}

func (d *DB) FindingIDByNodeID(nodeID int64) (id int64, err error) {
	err = d.QueryRow(`SELECT id FROM findings WHERE node_id=$1`, nodeID).Scan(&id)
	return
}

// PopulateFindingTrafficIDs only enriches already-visible nodes. It performs no
// discovery or ID guessing, and leaves the legacy node ID unchanged.
func (s *ExplorationStore) PopulateFindingTrafficIDs(nodes []*Node) error {
	byID := map[int64]*Node{}
	var args []any
	var placeholders []string
	for _, n := range nodes {
		if n == nil || n.Kind != KindFinding || byID[n.ID] != nil {
			continue
		}
		byID[n.ID] = n
		args = append(args, n.ID)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	if len(args) == 0 {
		return nil
	}
	rows, err := s.db.Query(`SELECT f.id,f.node_id,(SELECT count(*) FROM finding_traffic_bindings b WHERE b.finding_id=f.id) FROM findings f WHERE f.node_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var findingID, nodeID int64
		var count int
		if err := rows.Scan(&findingID, &nodeID, &count); err != nil {
			return err
		}
		n := byID[nodeID]
		n.FindingID, n.FindingNodeID, n.TrafficCount = findingID, nodeID, count
	}
	return rows.Err()
}

func (d *DB) SetFindingReportVersionByNodeID(ctx context.Context, nodeID int64, report string, version *int64) (n int64, err error) {
	err = d.WithEvidenceTx(ctx, func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRow(`SELECT id FROM findings WHERE node_id=$1`, nodeID).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if err := LockFindingEvidenceTx(tx, id, version); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE findings SET report=$2,report_evidence_version=COALESCE($3::bigint,CASE WHEN evidence_version=0 THEN 0 ELSE -1 END) WHERE id=$1`, id, report, version)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return
}
