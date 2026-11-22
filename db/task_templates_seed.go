package db

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed task_templates_seed.json
var taskTemplatesSeedJSON string

// taskTemplateSeed 是内置任务模版种子文件里的一条记录。
//
// 与 TaskTemplateInput 的差别只在 nkey：种子里的 nkey 是手工起的稳定标识
// （mobile_app、src_authorized 这种），不是名字小写归一化出来的结果。手工 nkey
// 短、不随中文名改动，用户自己新建模版时才会走名字归一化那条路径。
type taskTemplateSeed struct {
	Name           string          `json:"name"`
	NKey           string          `json:"nkey"`
	Description    string          `json:"description"`
	Goal           string          `json:"goal"`
	InterceptRules json.RawMessage `json:"intercept_rules"`
}

// builtinTaskTemplatesV2Keys 是 v2 增量播种要补的内置模版 nkey。
//
// 为什么要增量门而不是每次启动都 INSERT ... ON CONFLICT DO NOTHING：老部署的 v1
// 标记一旦置位，seedBuiltinTaskTemplates 整体跳过，之后新增的内置模版就永远拿不到。
// v2 只补这里列出的 nkey，既能让用户升级后看到新模版，也不会把用户此前删掉或改名过
// 的旧模版重新塞回去。以后再加内置模版，把 nkey 加进这里并把标记版本递增即可。
var builtinTaskTemplatesV2Keys = []string{"src_authorized"}

// builtinTaskTemplatesV3Keys 是 v3 增量门要补的内置模版 nkey：三个以权限获取为目标的
// 攻防模版（生产数据库权限 / Shell 权限 / 管理员权限）。规则同 v2：只补新 nkey，不复活
// 用户删过或改过的旧模版。
var builtinTaskTemplatesV3Keys = []string{"db_access", "shell_access", "admin_access"}

func loadTaskTemplateSeed() ([]taskTemplateSeed, error) {
	var seed struct {
		Templates []taskTemplateSeed `json:"templates"`
	}
	if err := json.Unmarshal([]byte(taskTemplatesSeedJSON), &seed); err != nil {
		return nil, fmt.Errorf("parse task_templates_seed.json: %w", err)
	}
	return seed.Templates, nil
}

// seedTemplateSubset 从全量种子里挑出 keys 指定的模版，保持原文件顺序。
// 单独抽出来是为了能脱离数据库测：keys 里写错一个 nkey 时，v2 会静默地什么都不补，
// 这种错只有在真升级后才会被发现。
func seedTemplateSubset(list []taskTemplateSeed, keys []string) []taskTemplateSeed {
	if len(keys) == 0 {
		return nil
	}
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[k] = true
	}
	out := make([]taskTemplateSeed, 0, len(keys))
	for _, t := range list {
		if want[t.NKey] {
			out = append(out, t)
		}
	}
	return out
}

// insertTaskTemplateSeeds 幂等写入：nkey 已存在就跳过（尊重用户改动）。
func (d *DB) insertTaskTemplateSeeds(list []taskTemplateSeed) error {
	for _, t := range list {
		rules := strings.TrimSpace(string(t.InterceptRules))
		if rules == "" || rules == "null" {
			rules = "[]"
		}
		if _, err := d.Exec(`
INSERT INTO task_templates(name, nkey, description, goal, intercept_rules)
VALUES ($1, $2, $3, $4, $5::jsonb)
ON CONFLICT (nkey) DO NOTHING`,
			t.Name, t.NKey, t.Description, t.Goal, rules); err != nil {
			return fmt.Errorf("seed task template %s: %w", t.NKey, err)
		}
	}
	return nil
}

// seedBuiltinTaskTemplates 播种内置任务模版（移动端 / 小程序 / Web / EXE /
// 资产测绘 / 攻防演练 / SRC 授权规范）。
//
// 标记写进 settings，播种成功后置位，之后无论怎么重启都不再碰这张表；v2 只负责
// 补齐后续新增的内置模版（见 builtinTaskTemplatesV2Keys）。
func (d *DB) seedBuiltinTaskTemplates() error {
	if v, _, _ := d.GetSetting("task_templates_seed_v1"); v != "true" {
		list, err := loadTaskTemplateSeed()
		if err != nil {
			return err
		}
		if err := d.insertTaskTemplateSeeds(list); err != nil {
			return err
		}
		if err := d.SetSetting("task_templates_seed_v1", "true"); err != nil {
			return err
		}
	}
	if v, _, _ := d.GetSetting("task_templates_seed_v2"); v != "true" {
		list, err := loadTaskTemplateSeed()
		if err != nil {
			return err
		}
		if err := d.insertTaskTemplateSeeds(seedTemplateSubset(list, builtinTaskTemplatesV2Keys)); err != nil {
			return err
		}
		if err := d.SetSetting("task_templates_seed_v2", "true"); err != nil {
			return err
		}
	}
	if v, _, _ := d.GetSetting("task_templates_seed_v3"); v != "true" {
		list, err := loadTaskTemplateSeed()
		if err != nil {
			return err
		}
		if err := d.insertTaskTemplateSeeds(seedTemplateSubset(list, builtinTaskTemplatesV3Keys)); err != nil {
			return err
		}
		if err := d.SetSetting("task_templates_seed_v3", "true"); err != nil {
			return err
		}
	}
	return nil
}
