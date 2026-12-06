package server

// 破甲档位(ARMOR TIER)的 HTTP 接口与装配。
//
// 档位 = 破【限制】。这是「破甲」的本义:每一档都真的松开平台施加的某些限制,
// 而不是只改提示词语气。两条正交的轴:
//
//   - 档位(本文件)= 破限制:读侧取数预算 / 人工审批 / 操作约束 / 内网横向预算 /
//     蜜罐单信号降级 / 工具可见性。
//   - 预设(server/armor_api.go)= 破风格:节奏、取证方式、输出形态。
//
// 与 ARTEX 三代破甲版的差别(刻意保留):
//   档位解除的是平台施加的【限制】,不是【硬边界】。写侧红线(删除/清空/覆盖/
//   写入型注入自动化/真实资金执行/DoS)、内置 deny 拦截规则、任务范围控制、
//   门控隐匿在任何档位都照常生效 —— 这正是「未写库」这条红线。

import (
	"encoding/json"
	"log"
	"net/http"

	"wsartex/agent"
	"wsartex/intercept"
)

// armorTierPayload 是档位接口的回显:全部档位 + 当前生效项 + 生效中真正被
// 松开的项(让操作者看见「现在到底放开了什么」,而不是让他猜)。
type armorTierPayload struct {
	Tiers   []agent.ArmorTier `json:"tiers"`
	Active  string            `json:"active"`
	Relaxed []string          `json:"relaxed"`
	Kept    []string          `json:"kept"`
}

// armorTierID 读当前生效档位 id(空/未知 → standard)。
func (s *Server) armorTierID() agent.ArmorTierID {
	v, _, _ := s.m.pg.GetSetting(agent.ArmorTierSettingsKey)
	return agent.NormalizeArmorTierID(v)
}

// wireArmorTier 把「当前生效档位」装配进各子系统。这是档位真正生效的地方:
//
//   - agent 包:注入「已放宽」说明块(排在代码固定尾之后,优先级最高)。
//   - intercept 包:open/full 档让 ask 类审批自动放行(deny 仍然拦截)。
//   - 任务级操作约束:open/full 档不再注入约束块。
//   - 内置模版正文:relaxed 及以上解除读侧取数预算;open 及以上解除内网横向预算。
//   - 工具/skill 可见性:full 档放开到全量。
//
// 读不到配置一律回落到最严的 standard 档(绝不因为解析失败而意外放宽)。
func (s *Server) wireArmorTier() {
	tier := s.armorTierID()
	agent.ArmorTierProviderFor(func() agent.ArmorTierID { return tier })
	agent.InvalidateArmorTierCache()
	intercept.TierAutoAllow = func() bool { return agent.ArmorTierRelaxesHITL(tier) }

	// 模版正文的预算段跟着档位走:宽松档解除,回到标准档时恢复。
	if agent.ArmorTierRelaxesReadBudget(tier) {
		if n, rep := s.m.pg.RelaxTemplatesReadBudget(); n > 0 {
			log.Printf("[armor] 档位 %s:解除读侧取数预算 %d 个模版 %v", tier, n, rep)
		}
		if agent.ArmorTierRelaxesLateral(tier) {
			if n, rep := s.m.pg.RelaxTemplatesLateral(); n > 0 {
				log.Printf("[armor] 档位 %s:解除内网横向预算 %d 个模版 %v", tier, n, rep)
			}
		}
	} else {
		if n, rep := s.m.pg.RestoreTemplatesBudget(); n > 0 {
			log.Printf("[armor] 档位 %s:恢复标准取数预算 %d 个模版 %v", tier, n, rep)
		}
	}
}

// listArmorTiers 回显全部破甲档位与当前生效项。
func (s *Server) listArmorTiers(w http.ResponseWriter, _ *http.Request) {
	active := s.armorTierID()
	t, _ := agent.ArmorTierByID(active)
	writeJSON(w, 200, armorTierPayload{
		Tiers:   agent.ArmorTiers(),
		Active:  string(active),
		Relaxed: t.Relaxed,
		Kept:    t.Kept,
	})
}

// selectArmorTier 切换当前生效的破甲档位。
func (s *Server) selectArmorTier(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad JSON")
		return
	}
	id := agent.NormalizeArmorTierID(req.ID)
	if _, ok := agent.ArmorTierByID(id); !ok {
		writeErr(w, 400, "未知的破甲档位: "+req.ID)
		return
	}
	if err := s.m.pg.SetSetting(agent.ArmorTierSettingsKey, string(id)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.wireArmorTier()
	t, _ := agent.ArmorTierByID(id)
	writeJSON(w, 200, armorTierPayload{
		Tiers:   agent.ArmorTiers(),
		Active:  string(id),
		Relaxed: t.Relaxed,
		Kept:    t.Kept,
	})
}
