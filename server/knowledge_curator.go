package server

// 知识整理 agent（kbcurator）的预置与工具绑定。
//
// 这是老魏版 ARTEX 里「独立知识整理 Agent」的对应实现：它不参与渗透编排
// 循环，也不做任何目标探测，只在知识库层面工作 —— 去重、合并、补检索维度
// （component/language/tags/action/asset）、纠正正负极性与核验标记、规范分类。
//
// 一次性播种（settings flag 守卫）：用户删掉或改名后不会被重启重新拉回。

import (
	"encoding/json"
	"log"

	"wsartex/agent"
)

// knowledgeCuratorAgentKey is the agent key of the seeded curator.
const knowledgeCuratorAgentKey = "kbcurator"

// seedKnowledgeCurator creates the editable "知识整理" agent and binds the
// knowledge tools it needs (list / search / add / update + category list).
// Guarded by a settings flag so a user's delete or rename survives restart.
func (s *Server) seedKnowledgeCurator() {
	const flag = "kbcurator_agent_seed_v1"
	if v, _, _ := s.m.pg.GetSetting(flag); v == "true" {
		// agent 行已存在 → 只收敛工具绑定（每次开机跑，幂等）。
		s.convergeKnowledgeCuratorToolBindings()
		return
	}
	defer func() { _ = s.m.pg.SetSetting(flag, "true") }() // 只尝试一次

	if exist, _ := s.m.pg.GetAgentByKey(knowledgeCuratorAgentKey); exist != nil {
		return // key 已被占用（用户手建过）——不覆盖
	}
	a, err := s.m.pg.CreateAgent(knowledgeCuratorAgentKey, "知识整理",
		"知识库整理：盘点、去重、合并条目，补齐检索维度，纠正正负极性与核验状态，规范分类。不渗透、不探测目标。")
	if err != nil {
		log.Printf("[kbcurator] 创建 agent 失败: %v", err)
		return
	}
	if err := s.m.pg.SeedPromptIfEmpty(a.ID, agent.KnowledgeCuratorDefaultPrompt); err != nil {
		log.Printf("[kbcurator] seed prompt 失败: %v", err)
	}
	if err := s.seedKnowledgeCuratorTools(); err != nil {
		log.Printf("[kbcurator] seed 工具失败: %v", err)
	}
	s.convergeKnowledgeCuratorToolBindings()
	if err := s.m.pg.AddAgentToToolBinding(knowledgeCuratorAgentKey, []string{
		"search_knowledge", "list_knowledge_categories", "add_knowledge",
	}); err != nil {
		log.Printf("[kbcurator] 绑定工具失败: %v", err)
	}
	log.Printf("[kbcurator] 已预置「知识整理」agent")
}

// convergeKnowledgeCuratorToolBindings makes the knowledge-tool bindings
// match the intended split:
//
//   - search_knowledge / add_knowledge / list_knowledge_categories → the
//     execution agents (worker/planner/mainagent) + the curator.
//   - list_knowledge / update_knowledge → the curator ONLY. A worker may
//     search and append, but it must not rewrite or re-classify the shared
//     corpus.
//
// Idempotent: runs on every startup, so a user's manual re-binding is
// corrected back to the intended split.
func (s *Server) convergeKnowledgeCuratorToolBindings() {
	// list_knowledge / update_knowledge 只属于整理 agent：worker/planner/
	// mainagent 不得改写共享语料（worker 仍可 search_knowledge + add_knowledge）。
	for _, k := range []string{"mainagent", "planner", "worker"} {
		if err := s.m.pg.RemoveAgentFromTool(k, "list_knowledge"); err != nil {
			log.Printf("[kbcurator] 解绑 %s 的 list_knowledge 失败: %v", k, err)
		}
		if err := s.m.pg.RemoveAgentFromTool(k, "update_knowledge"); err != nil {
			log.Printf("[kbcurator] 解绑 %s 的 update_knowledge 失败: %v", k, err)
		}
	}
	// SeedTool 是「首插入 only」：老库里这两把钥匙可能还带着别的 agent 绑定，
	// 这里显式收敛成「仅整理 agent」（这两把钥匙本就是系统内置工具）。
	for _, k := range []string{"list_knowledge", "update_knowledge"} {
		if _, err := s.m.pg.Exec(`UPDATE tools SET agents='["`+knowledgeCuratorAgentKey+`"]'::jsonb
			WHERE key=$1 AND system`, k); err != nil {
			log.Printf("[kbcurator] 收敛 %s 绑定失败: %v", k, err)
		}
	}
}

// seedKnowledgeCuratorTools inserts the curator-only tools into the tools
// table (first-insert-only semantics: an operator's edits are preserved).
func (s *Server) seedKnowledgeCuratorTools() error {
	ts := agent.NewToolSet(nil, knowledgeCuratorAgentKey)
	curatorTools, ok := agent.KnowledgeCuratorTools(ts)
	if !ok {
		return nil
	}
	agents, _ := json.Marshal([]string{knowledgeCuratorAgentKey})
	for _, t := range curatorTools {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.pg.SeedTool(t.Name(), t.Description(), schema, agents); err != nil {
			return err
		}
	}
	return nil
}
