package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ConfigTablesRuntime 是可选的「运行数据」：具体任务及其探索图、资产、发现、
// 产物、报告产出、会话、带外/流量证据等。默认不含，由用户在界面另行勾选，用于
// 把一台机器上跑出来的作战数据「并入」另一台（而非覆盖）。
//
// 并入采用「实体解析 + 位移追加」：
//   - 共享外部实体（公司 / 资产集合 / 资产 / 公司范围）按系统自身的自然唯一键
//     解析到目标机已有行，复用其 id、合并 task_ids；源机没匹配上的才新建。
//   - 任务自有数据（任务、探索图、节点、发现、证据、会话、报告、产物……）一律
//     以「源 id + 位移」追加，不去重：同一漏洞两机都扫到会并存两条 finding。
//
// 本切片顺序即处理顺序（父表在前），已按引用依赖重排。
var ConfigTablesRuntime = []string{
	// 共享实体 + 任务根
	"companies", "asset_collections", "explorations", "tasks", "assets",
	// 任务子图第一层
	"exploration_nodes", "conversations", "findings", "reports",
	"scope_rules", "company_scope", "task_constraints", "main_sessions",
	"asset_claims", "attack_hypotheses", "board_entries", "code_sources", "loot_items",
	"conversation_activities",
	"finding_evidence", "finding_enrichment", "finding_traffic",
	"task_archives", "task_artifacts", "task_intercept_rules",
	"task_llm_profiles", "task_relations", "task_scope",
	// 第二层桥接
	"asset_auth_rejections", "asset_collection_members",
	"exploration_anchors", "exploration_edges",
	"finding_fingerprint_aliases", "finding_retests",
	"finding_traffic_bindings", "finding_updates",
	// 内容型独立表（按内容键去重，id 不动）
	"traffic_evidence_snapshots", "finding_fp_signatures",
}

// 引用列的处理类型。
type refKind int

const (
	kInt     refKind = iota // bigint 外键
	kTextInt                // 以文本存放的 bigint（如 asset_claims.task_id text）
	kIntArr                 // bigint[] 数组（如 assets.task_ids）
	kJSONArr                // jsonb 整型数组（如 findings.asset_ids）
	kSelf                   // 指向本表自身，二次回填
)

type refCol struct {
	col  string
	ref  string // 被引用表名；kSelf 时为本表名
	kind refKind
}

// 并入类别。
type mergeClass int

const (
	clsResolved       mergeClass = iota // 共享实体：按自然键解析/复用目标 id
	clsOwnedID                          // 任务自有、有代理主键 id：位移追加
	clsOwnedComposite                   // 任务自有、复合/无代理 id：位移追加，冲突跳过
	clsKeep                             // 内容型独立表：id 不动，冲突跳过
)

type tablePlan struct {
	name     string
	class    mergeClass
	idCol    string // 代理主键列名（clsOwnedID / clsResolved），否则空
	refs     []refCol
	nullCols []string // 无法解析的软引用，导入置空
}

// runtimePlans 显式声明每张运行表的并入方式与引用列（依线上 schema 核对）。
// 刻意不含指向 config 域的外键（llm_profile_id / profile_id / category_id /
// active_llm_profile_id）——config 由配置同步整体覆盖、id 与源机一致，不重映射。
var runtimePlans = map[string]tablePlan{
	"companies":         {name: "companies", class: clsResolved, idCol: "id"},
	"asset_collections": {name: "asset_collections", class: clsResolved, idCol: "id"},
	"explorations":      {name: "explorations", class: clsOwnedID, idCol: "id"},
	"tasks": {name: "tasks", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"exploration_id", "explorations", kInt}, {"company_id", "companies", kInt}}},
	"assets": {name: "assets", class: clsResolved, idCol: "id", refs: []refCol{
		{"company_id", "companies", kInt}, {"task_ids", "tasks", kIntArr}}},
	"exploration_nodes": {name: "exploration_nodes", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"exploration_id", "explorations", kInt}}},
	"conversations": {name: "conversations", class: clsOwnedID, idCol: "id"},
	"findings": {name: "findings", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"task_id", "tasks", kInt}, {"node_id", "exploration_nodes", kInt},
		{"asset_ids", "assets", kJSONArr}, {"merged_into_id", "findings", kSelf}}},
	"reports":           {name: "reports", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kInt}}},
	"scope_rules":       {name: "scope_rules", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"company_scope":     {name: "company_scope", class: clsOwnedComposite, idCol: "id", refs: []refCol{{"company_id", "companies", kInt}}},
	"task_constraints":  {name: "task_constraints", class: clsOwnedID, idCol: "id", refs: []refCol{{"exploration_id", "explorations", kInt}}},
	"main_sessions":     {name: "main_sessions", class: clsOwnedComposite, refs: []refCol{{"exploration_id", "explorations", kInt}}},
	"asset_claims":      {name: "asset_claims", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"attack_hypotheses": {name: "attack_hypotheses", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"board_entries":     {name: "board_entries", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"code_sources":      {name: "code_sources", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"loot_items":        {name: "loot_items", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kTextInt}}},
	"conversation_activities": {name: "conversation_activities", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"conversation_id", "conversations", kInt}}},
	"finding_evidence":   {name: "finding_evidence", class: clsOwnedID, idCol: "id", refs: []refCol{{"node_id", "exploration_nodes", kInt}}},
	"finding_enrichment": {name: "finding_enrichment", class: clsOwnedComposite, refs: []refCol{{"node_id", "exploration_nodes", kInt}}},
	"finding_traffic":    {name: "finding_traffic", class: clsOwnedComposite, refs: []refCol{{"node_id", "exploration_nodes", kInt}}},
	"task_archives": {name: "task_archives", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"task_id", "tasks", kInt}, {"source_task_ids", "tasks", kIntArr}}},
	"task_artifacts": {name: "task_artifacts", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"task_id", "tasks", kInt}, {"finding_id", "findings", kInt}}},
	"task_intercept_rules": {name: "task_intercept_rules", class: clsOwnedID, idCol: "id", refs: []refCol{{"task_id", "tasks", kInt}}},
	"task_llm_profiles":    {name: "task_llm_profiles", class: clsOwnedComposite, refs: []refCol{{"task_id", "tasks", kInt}}},
	"task_relations": {name: "task_relations", class: clsOwnedComposite, refs: []refCol{
		{"task_id", "tasks", kInt}, {"source_task_id", "tasks", kInt}}},
	"task_scope": {name: "task_scope", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"task_id", "tasks", kInt}, {"company_id", "companies", kInt}, {"collection_id", "asset_collections", kInt}}},
	"asset_auth_rejections": {name: "asset_auth_rejections", class: clsOwnedID, idCol: "id", refs: []refCol{{"asset_id", "assets", kInt}}},
	"asset_collection_members": {name: "asset_collection_members", class: clsOwnedComposite, refs: []refCol{
		{"collection_id", "asset_collections", kInt}, {"asset_id", "assets", kInt}}},
	"exploration_anchors": {name: "exploration_anchors", class: clsOwnedComposite, refs: []refCol{
		{"node_id", "exploration_nodes", kInt}, {"asset_id", "assets", kInt}}},
	"exploration_edges": {name: "exploration_edges", class: clsOwnedComposite, refs: []refCol{
		{"exploration_id", "explorations", kInt}, {"src_id", "exploration_nodes", kInt}, {"dst_id", "exploration_nodes", kInt}}},
	"finding_fingerprint_aliases": {name: "finding_fingerprint_aliases", class: clsOwnedComposite, refs: []refCol{
		{"task_id", "tasks", kInt}, {"finding_id", "findings", kInt}}},
	"finding_retests": {name: "finding_retests", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"finding_id", "findings", kInt}, {"conversation_id", "conversations", kInt}}},
	"finding_traffic_bindings": {name: "finding_traffic_bindings", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"finding_id", "findings", kInt}}}, // snapshot_id 文本内容键，不动
	"finding_updates": {name: "finding_updates", class: clsOwnedID, idCol: "id", refs: []refCol{
		{"finding_id", "findings", kInt}, {"source_finding_id", "findings", kSelf},
		{"asset_ids", "assets", kJSONArr},
		// traffic_ids 指向本机流量 id，跨机无法解析；清空为 []（列 NOT NULL）。
		{"traffic_ids", "__none__", kJSONArr}}, nullCols: []string{"intent_id"}},
	"traffic_evidence_snapshots": {name: "traffic_evidence_snapshots", class: clsKeep},
	"finding_fp_signatures":      {name: "finding_fp_signatures", class: clsKeep},
}

var runtimeMaxIDTables = []string{
	"companies", "conversations", "explorations", "tasks", "assets",
	"exploration_nodes", "findings", "reports", "asset_collections",
}

// idMaps 持有每张表「源 id → 目标 id」的映射。clsOwnedID 为 源+off；
// clsResolved 匹配到目标则为目标既有 id，否则 源+off。
type idMaps map[string]map[int64]int64

func (m idMaps) put(tbl string, src, dst int64) {
	mm := m[tbl]
	if mm == nil {
		mm = map[int64]int64{}
		m[tbl] = mm
	}
	mm[src] = dst
}
func (m idMaps) get(tbl string, src int64) (int64, bool) {
	if mm := m[tbl]; mm != nil {
		v, ok := mm[src]
		return v, ok
	}
	return 0, false
}

func asInt(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	s := string(raw)
	if s[0] == '"' {
		var str string
		if json.Unmarshal(raw, &str) != nil || str == "" {
			return 0, false
		}
		s = str
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func rawInt(v int64) json.RawMessage     { return json.RawMessage(strconv.FormatInt(v, 10)) }
func rawTextInt(v int64) json.RawMessage { b, _ := json.Marshal(strconv.FormatInt(v, 10)); return b }

// computeRuntimeOffset 返回大于目标机与源机现有最大整型 id、向上对齐到 10 亿的位移量。
func (d *DB) computeRuntimeOffset(data map[string]json.RawMessage) (int64, error) {
	var maxID int64
	for _, t := range runtimeMaxIDTables {
		var m sql.NullInt64
		if e := d.QueryRow(`SELECT COALESCE(MAX(id),0) FROM ` + t).Scan(&m); e == nil && m.Int64 > maxID {
			maxID = m.Int64
		}
	}
	for t, plan := range runtimePlans {
		if plan.idCol == "" {
			continue
		}
		raw, ok := data[t]
		if !ok {
			continue
		}
		var rows []map[string]json.RawMessage
		if json.Unmarshal(raw, &rows) != nil {
			continue
		}
		for _, r := range rows {
			if v, ok := asInt(r[plan.idCol]); ok && v > maxID {
				maxID = v
			}
		}
	}
	const giga = 1_000_000_000
	off := (maxID/giga + 1) * giga
	if off <= 0 {
		return 0, fmt.Errorf("runtime offset overflow (maxID=%d)", maxID)
	}
	return off, nil
}

// remapRefs 按 plan 改写一行的引用列（不含自身 id / 自引用）。引用的父若在映射里
// 找不到（父被跳过/缺失）则置空。返回该行引用的 kIntArr/tasks 展开值（供 assets 合并 task_ids）。
func remapRefs(r map[string]json.RawMessage, plan tablePlan, maps idMaps, off int64) {
	nullRaw := json.RawMessage("null")
	for _, rc := range plan.refs {
		switch rc.kind {
		case kInt:
			if sv, ok := asInt(r[rc.col]); ok {
				if nv, ok := maps.get(rc.ref, sv); ok {
					r[rc.col] = rawInt(nv)
				} else {
					r[rc.col] = nullRaw
				}
			}
		case kTextInt:
			if sv, ok := asInt(r[rc.col]); ok {
				if nv, ok := maps.get(rc.ref, sv); ok {
					r[rc.col] = rawTextInt(nv)
				} else {
					r[rc.col] = nullRaw
				}
			}
		case kIntArr, kJSONArr:
			r[rc.col] = remapArray(r[rc.col], rc.ref, maps)
		case kSelf:
			r[rc.col] = nullRaw // 二次回填
		}
	}
	for _, c := range plan.nullCols {
		if _, ok := r[c]; ok {
			r[c] = nullRaw
		}
	}
}

// remapArray 把 json 数组里每个元素按 maps[ref] 重映射；映射缺失的元素丢弃。
func remapArray(raw json.RawMessage, ref string, maps idMaps) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return raw
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) != nil {
		return raw
	}
	out := make([]json.RawMessage, 0, len(arr))
	for _, e := range arr {
		if sv, ok := asInt(e); ok {
			if nv, ok := maps.get(ref, sv); ok {
				out = append(out, rawInt(nv))
			}
			continue
		}
		out = append(out, e) // 非整型元素原样保留
	}
	b, err := json.Marshal(out)
	if err != nil {
		return raw
	}
	return b
}

// tasksFromArray 读取一行某列里已重映射的 task id 列表（用于 assets 合并）。
// 调用点在 remapRefs 之后，task_ids 已是目标机 id，这里不能再次 remap：
// 再 remap 会拿目标 id 去源映射表里查、查不到而整列丢弃，导致 task_ids 并集失效。
func tasksFromArray(r map[string]json.RawMessage, col string) []int64 {
	var arr []json.RawMessage
	if json.Unmarshal(r[col], &arr) != nil {
		return nil
	}
	var out []int64
	for _, e := range arr {
		if sv, ok := asInt(e); ok {
			out = append(out, sv)
		}
	}
	return out
}

// resolveAsset 按资产类型的自然唯一键在目标机查已有行 id。
func resolveAsset(tx *sql.Tx, r map[string]json.RawMessage) (int64, bool, error) {
	str := func(c string) (string, bool) {
		v, ok := r[c]
		if !ok || string(v) == "null" {
			return "", false
		}
		var s string
		if json.Unmarshal(v, &s) != nil {
			return "", false
		}
		return s, true
	}
	typ, _ := str("type")
	var where string
	var args []any
	switch typ {
	case "ip":
		ip, _ := str("ip")
		where, args = `type='ip' AND ip=$1`, []any{ip}
	case "subdomain":
		dom, _ := str("domain")
		rt, _ := str("record_type")
		where, args = `type='subdomain' AND domain=$1 AND COALESCE(record_type,'')=$2`, []any{dom, rt}
	case "root_domain":
		dom, _ := str("domain")
		where, args = `type='root_domain' AND domain=$1`, []any{dom}
	case "app":
		if bid, ok := str("bundle_id"); ok && bid != "" {
			where, args = `type='app' AND bundle_id=$1`, []any{bid}
		} else {
			an, _ := str("app_name")
			where, args = `type='app' AND bundle_id IS NULL AND app_name=$1`, []any{an}
		}
	case "endpoint":
		u, _ := str("url")
		m, _ := str("method")
		where, args = `type='endpoint' AND url=$1 AND method=$2`, []any{u, m}
	case "service":
		stype, _ := str("service_type")
		if stype == "http" {
			u, _ := str("url")
			where, args = `type='service' AND service_type='http' AND url=$1`, []any{u}
		} else {
			dom, _ := str("domain")
			ip, _ := str("ip")
			port := r["port"]
			sn, _ := str("service_name")
			where = `type='service' AND service_type='other' AND COALESCE(domain,'')=$1 AND COALESCE(ip,'')=$2 AND port=$3 AND service_name=$4`
			args = []any{dom, ip, string(port), sn}
		}
	default:
		return 0, false, nil // 未知类型不解析，直接新建
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM assets WHERE `+where+` LIMIT 1`, args...).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// resolveByNKey 按 nkey 解析 companies / asset_collections。
func resolveByNKey(tx *sql.Tx, tbl string, r map[string]json.RawMessage) (int64, bool, error) {
	v, ok := r["nkey"]
	if !ok || string(v) == "null" {
		return 0, false, nil
	}
	var nkey string
	if json.Unmarshal(v, &nkey) != nil {
		return 0, false, nil
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM `+tbl+` WHERE nkey=$1 LIMIT 1`, nkey).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

func insertRow(tx *sql.Tx, tbl string, r map[string]json.RawMessage, onConflict bool) error {
	b, err := json.Marshal([]map[string]json.RawMessage{r})
	if err != nil {
		return err
	}
	q := `INSERT INTO ` + tbl + ` SELECT * FROM jsonb_populate_recordset(NULL::` + tbl + `, $1::jsonb)`
	if onConflict {
		q += ` ON CONFLICT DO NOTHING`
	}
	_, err = tx.Exec(q, string(b))
	return err
}

// ImportRuntimeUnion 以实体解析并集方式把源机运行数据并入目标机。不删目标机任何行。
func (d *DB) ImportRuntimeUnion(data map[string]json.RawMessage) (counts map[string]int, off int64, err error) {
	off, err = d.computeRuntimeOffset(data)
	if err != nil {
		return nil, 0, err
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	maps := idMaps{}
	counts = make(map[string]int, len(ConfigTablesRuntime))
	// 收集需要合并 task_ids 的已存在资产：targetAssetID -> set(newTaskID)
	assetTaskMerge := map[int64]map[int64]bool{}

	for _, t := range ConfigTablesRuntime {
		raw, ok := data[t]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			continue
		}
		plan, ok := runtimePlans[t]
		if !ok {
			err = fmt.Errorf("runtime table %q has no plan", t)
			return
		}
		var rows []map[string]json.RawMessage
		if e := json.Unmarshal(raw, &rows); e != nil {
			err = fmt.Errorf("decode %s: %w", t, e)
			return
		}

		switch plan.class {
		case clsResolved:
			for _, r := range rows {
				sid, _ := asInt(r[plan.idCol])
				remapRefs(r, plan, maps, off)
				var tid int64
				var found bool
				if t == "assets" {
					tid, found, err = resolveAsset(tx, r)
				} else {
					tid, found, err = resolveByNKey(tx, t, r)
				}
				if err != nil {
					err = fmt.Errorf("resolve %s: %w", t, err)
					return
				}
				if found {
					maps.put(t, sid, tid)
					if t == "assets" {
						for _, ntid := range tasksFromArray(r, "task_ids") {
							if assetTaskMerge[tid] == nil {
								assetTaskMerge[tid] = map[int64]bool{}
							}
							assetTaskMerge[tid][ntid] = true
						}
					}
					continue
				}
				nid := sid + off
				r[plan.idCol] = rawInt(nid)
				if e := insertRow(tx, t, r, true); e != nil {
					err = fmt.Errorf("insert %s: %w", t, e)
					return
				}
				maps.put(t, sid, nid)
				counts[t]++
			}

		case clsOwnedID:
			// 先快照自引用列的原始值（remapRefs 会把它们置空）。
			type selfRef struct {
				sid int64
				col string
				ref string
				val int64
			}
			var selfRefs []selfRef
			for _, r := range rows {
				sid, _ := asInt(r[plan.idCol])
				for _, rc := range plan.refs {
					if rc.kind != kSelf {
						continue
					}
					if v, ok := asInt(r[rc.col]); ok {
						selfRefs = append(selfRefs, selfRef{sid: sid, col: rc.col, ref: rc.ref, val: v})
					}
				}
			}
			for _, r := range rows {
				sid, _ := asInt(r[plan.idCol])
				nid := sid + off
				remapRefs(r, plan, maps, off)
				r[plan.idCol] = rawInt(nid)
				if e := insertRow(tx, t, r, true); e != nil {
					err = fmt.Errorf("insert %s: %w", t, e)
					return
				}
				maps.put(t, sid, nid)
				counts[t]++
			}
			// 自引用回填（同表所有行已就位）。
			for _, sr := range selfRefs {
				nv, okm := maps.get(sr.ref, sr.val)
				if !okm {
					continue
				}
				if _, e := tx.Exec(`UPDATE `+t+` SET `+sr.col+`=$1 WHERE `+plan.idCol+`=$2`, nv, sr.sid+off); e != nil {
					err = fmt.Errorf("relink %s.%s: %w", t, sr.col, e)
					return
				}
			}

		case clsOwnedComposite:
			for _, r := range rows {
				remapRefs(r, plan, maps, off)
				if e := insertRow(tx, t, r, true); e != nil {
					err = fmt.Errorf("insert %s: %w", t, e)
					return
				}
				counts[t]++
			}

		case clsKeep:
			for _, r := range rows {
				remapRefs(r, plan, maps, off)
				if e := insertRow(tx, t, r, true); e != nil {
					err = fmt.Errorf("insert %s: %w", t, e)
					return
				}
				counts[t]++
			}
		}
	}

	// 合并已存在资产的 task_ids（触发器据此重建 task_asset_links）。
	for tid, set := range assetTaskMerge {
		ids := make([]string, 0, len(set))
		for k := range set {
			ids = append(ids, strconv.FormatInt(k, 10))
		}
		arr := "{" + strings.Join(ids, ",") + "}"
		if _, e := tx.Exec(`UPDATE assets SET task_ids = (
			SELECT ARRAY(SELECT DISTINCT e FROM unnest(task_ids || $1::bigint[]) e ORDER BY e)
		) WHERE id=$2`, arr, tid); e != nil {
			err = fmt.Errorf("merge asset %d task_ids: %w", tid, e)
			return
		}
	}

	// 复位序列。
	for _, t := range ConfigTablesRuntime {
		plan := runtimePlans[t]
		if plan.idCol == "" {
			continue
		}
		if _, e := tx.Exec(`SAVEPOINT rseq`); e != nil {
			continue
		}
		var seq sql.NullString
		if e := tx.QueryRow(`SELECT pg_get_serial_sequence($1,$2)`, t, plan.idCol).Scan(&seq); e != nil || !seq.Valid || seq.String == "" {
			_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT rseq`)
			continue
		}
		if _, e := tx.Exec(`SELECT setval($1, (SELECT GREATEST(COALESCE(MAX(`+plan.idCol+`),1),1) FROM `+t+`))`, seq.String); e != nil {
			_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT rseq`)
			continue
		}
		_, _ = tx.Exec(`RELEASE SAVEPOINT rseq`)
	}

	err = tx.Commit()
	return counts, off, err
}
