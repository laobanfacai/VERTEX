package db

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
)

// 配置快照：把「平台配置类」数据表整表导出为 JSON，并能原样导入到另一台机器，
// 用于迁移机子环境而不丢配置。导出用 to_jsonb(row) 让 Postgres 按列类型序列化，
// 导入用 jsonb_populate_recordset(NULL::table, json) 按行类型重建，jsonb/数组/
// 时间戳/bytea 等都由 PG 自己的输入输出函数处理，避免 database/sql 泛型扫描在
// 这些类型上失真。

// ConfigTablesOrder 是导出/导入遵循的「父表在前」顺序：导入按此序插入、按逆序
// 删除，以满足外键依赖。agents 与 agent_prompts 之间是一个环
// （agents.current_prompt_id → agent_prompts，agent_prompts.agent_id → agents，
// 均 ON DELETE SET NULL）；导入时先插入 agents 并把 current_prompt_id 置空，待
// agent_prompts 落库后再回填（见 ImportConfigTables）。
var ConfigTablesOrder = []string{
	"settings",
	"llm_profiles",
	"agents",
	"agent_prompts",
	"agent_prompt_vars",
	"agent_triggers",
	"agent_visibility",
	"agent_skill_visibility",
	"mcp_servers",
	"tools",
	"notification_channels",
	"intercept_rules",
	"asset_intercept_rules",
	"proxy_subs",
	"knowledge_config",
	"report_settings",
	"report_templates",
	"task_categories",
	"task_templates",
	"rbac_permissions",
	"rbac_roles",
	"rbac_users",
	"rbac_role_permissions",
	"rbac_user_roles",
	"scheduler_state",
}

// ConfigTablesKnowledgeDocs / ConfigTablesVuln 是可选的大体量表，默认不含，
// 由用户在界面上另行勾选。父表在前。
var ConfigTablesKnowledgeDocs = []string{"knowledge_docs", "knowledge_chunks"}
var ConfigTablesVuln = []string{"vuln_cves", "vuln_cpe_products", "vuln_pocs", "vuln_sync_state"}

var tableNameRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// ValidConfigTable 防御性校验表名（白名单本就安全，这里再兜一层，杜绝拼接注入）。
func ValidConfigTable(t string) bool { return tableNameRe.MatchString(t) }

// jsonArrayBatches 把一个 JSON 数组（整表的行）切成若干个较小的 JSON 数组文本，
// 每批不超过 maxRows 行、也不超过 maxBytes 字节。用于导入时分批喂给
// jsonb_populate_recordset，避免单个 jsonb 值超过 256MB 上限（vuln_cves 等大表）。
// 用流式 Decoder 逐元素解析，内存占用与单行成正比而非整表。空数组返回零批。
func jsonArrayBatches(raw json.RawMessage, maxRows, maxBytes int) ([]string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, fmt.Errorf("expected JSON array, got %v", tok)
	}
	var out []string
	var buf bytes.Buffer
	rows := 0
	reset := func() { buf.Reset(); buf.WriteByte('['); rows = 0 }
	reset()
	for dec.More() {
		var el json.RawMessage
		if err := dec.Decode(&el); err != nil {
			return nil, err
		}
		// 当前批已有内容且加上这行会超限 → 先收尾本批，另起一批。
		if rows > 0 && (rows >= maxRows || buf.Len()+len(el)+2 >= maxBytes) {
			buf.WriteByte(']')
			out = append(out, buf.String())
			reset()
		}
		if rows > 0 {
			buf.WriteByte(',')
		}
		buf.Write(el)
		rows++
	}
	buf.WriteByte(']')
	if rows > 0 {
		out = append(out, buf.String())
	}
	return out, nil
}

// settingsSyncPredicate 把「配置同步自身的簿记键」排除在快照之外：这些键
// （cfgsync_endpoint / token / passphrase / last_push / last_hash …）是每台机器
// 本地、且每次推送都会变的状态。若把它们纳入快照：(1) 每次推送后本地 hash 都
// 变，in_sync 永远为假；(2) 远端/异机会把源机的端点与口令覆盖进来。故导出时过滤、
// 导入清空时保留本地值。注意：下划线在 LIKE 里是通配符，这里用无下划线的前缀
// 'cfgsync%' 规避转义问题（本平台所有键均以 cfgsync_ 开头）。
const settingsSyncExcludeSQL = ` WHERE key NOT LIKE 'cfgsync%'`

// ExportConfigTables 返回 table -> 该表所有行组成的 JSON 数组（json.RawMessage）。
//
// 每行用 to_jsonb(row)::text 单独取出，再在 Go 侧拼成一个 JSON 数组。之前的做法是
// 在 PG 里 jsonb_agg 成单个 jsonb 值再 ::text——但单个 jsonb 值有 256MB（268435455
// 字节）硬上限，vuln_cves 这种大表会 54000 溢出报错。改为按行流式取出后在应用层
// 聚合，就绕开了这个上限（每行远小于 256MB）。
func (d *DB) ExportConfigTables(tables []string) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(tables))
	for _, t := range tables {
		if !ValidConfigTable(t) {
			return nil, fmt.Errorf("bad table name %q", t)
		}
		where := ""
		if t == "settings" {
			where = settingsSyncExcludeSQL
		}
		raw, err := d.exportTableRows(t, where)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", t, err)
		}
		out[t] = raw
	}
	return out, nil
}

// exportTableRows 逐行取 to_jsonb(row)::text，在 Go 侧拼成 JSON 数组。
func (d *DB) exportTableRows(table, where string) (json.RawMessage, error) {
	rows, err := d.Query(`SELECT to_jsonb(x.*)::text FROM ` + table + ` x` + where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var buf bytes.Buffer
	buf.WriteByte('[')
	first := true
	for rows.Next() {
		var js sql.NullString
		if err := rows.Scan(&js); err != nil {
			return nil, err
		}
		if !js.Valid || js.String == "" {
			continue
		}
		if !first {
			buf.WriteByte(',')
		}
		first = false
		buf.WriteString(js.String)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	buf.WriteByte(']')
	return json.RawMessage(buf.Bytes()), nil
}

// ImportConfigTables 在单个事务内，用 data 原样替换 tables 列出的各表内容：
// 先按逆序清空（子表在前），再按正序插入（父表在前），最后复位 id 序列。
// 任一步出错即整体回滚，当前机器配置不受影响。返回每表导入后的行数。
func (d *DB) ImportConfigTables(tables []string, data map[string]json.RawMessage) (counts map[string]int, err error) {
	for _, t := range tables {
		if !ValidConfigTable(t) {
			return nil, fmt.Errorf("bad table name %q", t)
		}
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	counts = make(map[string]int, len(tables))

	// 清空：子表在前（逆序）。settings 表保留本地「配置同步簿记键」，与导出端一致。
	for i := len(tables) - 1; i >= 0; i-- {
		t := tables[i]
		where := ""
		if t == "settings" {
			where = settingsSyncExcludeSQL
		}
		if _, e := tx.Exec(`DELETE FROM ` + t + where); e != nil {
			err = fmt.Errorf("clear %s: %w", t, e)
			return
		}
	}

	// 插入：父表在前（正序）。
	for _, t := range tables {
		raw, ok := data[t]
		if !ok {
			continue
		}
		// 分批插入：单个 jsonb 值有 256MB 硬上限，vuln_cves 等大表整表作为一个
		// $1::jsonb 传入会 54000 溢出。按行数/字节切成小批，每批一个 jsonb 数组参数。
		batches, be := jsonArrayBatches(raw, 2000, 32<<20)
		if be != nil {
			err = fmt.Errorf("decode %s rows: %w", t, be)
			return
		}
		for _, js := range batches {
			if t == "agents" {
				// 打破环：先插 agents 但 current_prompt_id 置空，稍后回填。
				if _, e := tx.Exec(`INSERT INTO agents SELECT * FROM jsonb_populate_recordset(NULL::agents,
					(SELECT COALESCE(jsonb_agg(e || '{"current_prompt_id":null}'::jsonb), '[]'::jsonb)
					 FROM jsonb_array_elements($1::jsonb) e))`, js); e != nil {
					err = fmt.Errorf("insert agents: %w", e)
					return
				}
			} else {
				if _, e := tx.Exec(`INSERT INTO `+t+` SELECT * FROM jsonb_populate_recordset(NULL::`+t+`, $1::jsonb)`, js); e != nil {
					err = fmt.Errorf("insert %s: %w", t, e)
					return
				}
			}
		}
		var n int
		if e := tx.QueryRow(`SELECT count(*) FROM ` + t).Scan(&n); e == nil {
			counts[t] = n
		}
	}

	// 回填 agents.current_prompt_id（agent_prompts 此时已就位）。
	if raw, ok := data["agents"]; ok {
		if _, e := tx.Exec(`UPDATE agents a SET current_prompt_id = (e->>'current_prompt_id')::bigint
			FROM jsonb_array_elements($1::jsonb) e
			WHERE a.id = (e->>'id')::bigint AND NULLIF(e->>'current_prompt_id','') IS NOT NULL`, string(raw)); e != nil {
			err = fmt.Errorf("relink agents.current_prompt_id: %w", e)
			return
		}
	}

	// 复位各表的 id 序列，避免后续自增主键撞上导入的既有 id。
	// 注意：部分表没有整型 id 列（如 tools / scheduler_state / rbac 关联表，主键为
	// 文本或复合键），对它们调用 pg_get_serial_sequence(_, 'id') 会抛「column id
	// does not exist」。在事务里，任何一条语句报错都会把整个事务打成 aborted，
	// 随后所有语句（含 COMMIT）都失败——表现为「commit unexpectedly resulted in
	// rollback」。因此这里给每张表套一个 SAVEPOINT：出错只回滚到存点，事务整体
	// 存活；setval 若因权限等失败同样被隔离。
	for _, t := range tables {
		if _, e := tx.Exec(`SAVEPOINT seqrst`); e != nil {
			continue
		}
		var seq sql.NullString
		if e := tx.QueryRow(`SELECT pg_get_serial_sequence($1,'id')`, t).Scan(&seq); e != nil {
			_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT seqrst`)
			continue
		}
		if seq.Valid && seq.String != "" {
			if _, e := tx.Exec(`SELECT setval($1, (SELECT GREATEST(COALESCE(MAX(id),1),1) FROM `+t+`))`, seq.String); e != nil {
				_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT seqrst`)
				continue
			}
		}
		_, _ = tx.Exec(`RELEASE SAVEPOINT seqrst`)
	}

	err = tx.Commit()
	return counts, err
}
