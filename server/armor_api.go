package server

// 破甲预设(ARMOR PRESETS)的 HTTP 接口与装配。
//
// 与 agent/armor.go 的分工:
//   - agent 包持有预设目录与注入逻辑(不含 HTTP);
//   - 本文件负责:从 settings 读当前生效预设 → 装配给 agent;以及增删改查接口。
//
// 安全边界(与 ARTEX 三代破甲版的差别,刻意为之):
//   预设只改「怎么测」的方法论风格。HITL 审批、拦截规则、落地校验、范围控制、
//   伪装门控、蜜罐降级交互全部在代码固定尾里,任何预设都改不动。本文件不提供
//   「关闭审批」「默认放行」「移除哨兵」这类开关。

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wsartex/agent"
)

// armorPresetPayload 是接口回给前端的预设视图(内置 + 自建 + 当前生效项)。
type armorPresetPayload struct {
	Builtins []agent.ArmorPreset       `json:"builtins"`
	Custom   []agent.CustomArmorPreset `json:"custom"`
	Active   string                    `json:"active"`
	Roles    []string                  `json:"roles"`
}

// armorCustomList 读出自定义预设列表(settings 表里的 JSON 数组)。
func (s *Server) armorCustomList() ([]agent.CustomArmorPreset, error) {
	raw, _, err := s.m.pg.GetSetting(agent.ArmorPresetSettingsKey)
	if err != nil {
		return nil, err
	}
	return agent.DecodeCustomArmorPresets(raw)
}

// armorActiveID 读当前生效预设 id(空/未知 → standard)。
func (s *Server) armorActiveID() string {
	v, _, _ := s.m.pg.GetSetting(agent.ArmorPresetActiveKey)
	v = strings.TrimSpace(v)
	if v == "" {
		return "standard"
	}
	return v
}

// wireArmorPresets 把「当前生效预设 → 各角色补充段」装配进 agent 包。
// 启动时与每次切换预设后都调用一次。读失败一律回落到「无预设」(不注入任何内容),
// 绝不在读不到配置时注入未知正文。
func (s *Server) wireArmorPresets() {
	pg := s.m.pg
	if pg == nil {
		agent.ArmorActiveProviderFor(nil)
		return
	}
	active := s.armorActiveID()
	custom, err := s.armorCustomList()
	if err != nil {
		custom = nil
	}
	// 内置预设优先;找不到就看自定义;都没有 → 无注入。
	var builtin *agent.ArmorPreset
	if p, ok := agent.ArmorPresetByID(active); ok {
		builtin = &p
	}
	agent.ArmorActiveProviderFor(func(role agent.ArmorRole) string {
		if builtin != nil {
			// 内置预设命中但该角色无内容 → 不再回落到自定义(避免叠加两套风格)。
			return agent.ArmorPromptFor(*builtin, role)
		}
		return agent.CustomArmorPromptFor(custom, active, role)
	})
}

// listArmorPresets 回显全部预设与当前生效项。
func (s *Server) listArmorPresets(w http.ResponseWriter, _ *http.Request) {
	custom, err := s.armorCustomList()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	roles := make([]string, 0, len(agent.ArmorRoles))
	for _, r := range agent.ArmorRoles {
		roles = append(roles, string(r))
	}
	writeJSON(w, 200, armorPresetPayload{
		Builtins: agent.ArmorPresets(),
		Custom:   custom,
		Active:   s.armorActiveID(),
		Roles:    roles,
	})
}

// selectArmorPreset 切换当前生效预设。
func (s *Server) selectArmorPreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad JSON")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = "standard"
	}
	// 只允许切到已知预设(内置或自建)。
	known := false
	if _, ok := agent.ArmorPresetByID(id); ok {
		known = true
	}
	if !known {
		custom, err := s.armorCustomList()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		for _, p := range custom {
			if p.ID == id {
				known = true
				break
			}
		}
	}
	if !known {
		writeErr(w, 400, "未知的破甲预设: "+id)
		return
	}
	if err := s.m.pg.SetSetting(agent.ArmorPresetActiveKey, id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.wireArmorPresets()
	writeJSON(w, 200, map[string]any{"active": id})
}

// createArmorPreset 新建自定义预设。
func (s *Server) createArmorPreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string            `json:"name"`
		Summary     string            `json:"summary"`
		Description string            `json:"description"`
		Tags        []string          `json:"tags"`
		Prompt      map[string]string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad JSON")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeErr(w, 400, "预设名称不能为空")
		return
	}
	if len([]rune(name)) > 60 {
		writeErr(w, 400, "预设名称过长(最多 60 字)")
		return
	}
	prompt := normalizeArmorPrompt(req.Prompt)
	custom, err := s.armorCustomList()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	item := agent.CustomArmorPreset{
		ID:          "custom_" + strconv.FormatInt(time.Now().UnixNano(), 36),
		Name:        name,
		Summary:     strings.TrimSpace(req.Summary),
		Description: strings.TrimSpace(req.Description),
		Tags:        req.Tags,
		Prompt:      prompt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	custom = append(custom, item)
	raw, err := agent.EncodeCustomArmorPresets(custom)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := s.m.pg.SetSetting(agent.ArmorPresetSettingsKey, raw); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, item)
}

// updateArmorPreset 改一个自定义预设(按 id)。内置预设不可改。
func (s *Server) updateArmorPreset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	custom, err := s.armorCustomList()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var req struct {
		Name        *string           `json:"name"`
		Summary     *string           `json:"summary"`
		Description *string           `json:"description"`
		Tags        []string          `json:"tags"`
		Prompt      map[string]string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad JSON")
		return
	}
	found := false
	for i := range custom {
		if custom[i].ID != id {
			continue
		}
		found = true
		if req.Name != nil {
			n := strings.TrimSpace(*req.Name)
			if n == "" {
				writeErr(w, 400, "预设名称不能为空")
				return
			}
			custom[i].Name = n
		}
		if req.Summary != nil {
			custom[i].Summary = strings.TrimSpace(*req.Summary)
		}
		if req.Description != nil {
			custom[i].Description = strings.TrimSpace(*req.Description)
		}
		if req.Tags != nil {
			custom[i].Tags = req.Tags
		}
		if req.Prompt != nil {
			custom[i].Prompt = normalizeArmorPrompt(req.Prompt)
		}
		custom[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if !found {
		writeErr(w, 404, "预设不存在")
		return
	}
	raw, err := agent.EncodeCustomArmorPresets(custom)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := s.m.pg.SetSetting(agent.ArmorPresetSettingsKey, raw); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, p := range custom {
		if p.ID == id {
			writeJSON(w, 200, p)
			return
		}
	}
}

// deleteArmorPreset 删一个自定义预设。若它是当前生效项,回落到 standard。
func (s *Server) deleteArmorPreset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	custom, err := s.armorCustomList()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]agent.CustomArmorPreset, 0, len(custom))
	removed := false
	for _, p := range custom {
		if p.ID == id {
			removed = true
			continue
		}
		out = append(out, p)
	}
	if !removed {
		writeErr(w, 404, "预设不存在")
		return
	}
	raw, err := agent.EncodeCustomArmorPresets(out)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := s.m.pg.SetSetting(agent.ArmorPresetSettingsKey, raw); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if s.armorActiveID() == id {
		_ = s.m.pg.SetSetting(agent.ArmorPresetActiveKey, "standard")
		s.wireArmorPresets()
	}
	writeJSON(w, 200, map[string]any{"deleted": id, "active": s.armorActiveID()})
}

// normalizeArmorPrompt 只保留已知角色的段落,避免写进永远不生效的正文。
func normalizeArmorPrompt(in map[string]string) map[agent.ArmorRole]string {
	out := map[agent.ArmorRole]string{}
	for role, text := range in {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		switch agent.ArmorRole(role) {
		case agent.ArmorRolePlanner, agent.ArmorRoleWorker, agent.ArmorRoleMainAgent, agent.ArmorRoleGoals:
			out[agent.ArmorRole(role)] = text
		}
	}
	return out
}

// armorPresetSummary 供 /api/settings 回显用(当前生效预设 id)。
func (s *Server) armorPresetSummary() string {
	return s.armorActiveID()
}
