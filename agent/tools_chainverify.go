package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	actool "wsartex/norma/tool"
)

// report_chain_verification：把一条利用链的「实打验证结论」回填到任务里。
//
// 当操作者在利用链视图点「交 agent 实打验证」，server 会挂一条高优先级提示，指示 agent 在
// 授权范围内逐步落地这条链。无论走通与否，agent 收尾时都要调用本工具，把结论写回：这条链
// 到底能不能用（usable/partial/not_usable）、关键证据/影响、以及可复现的利用 PoC。
// 利用链视图随后按 chain_key 把结论贴回对应链，显示徽标与 PoC。
//
// 它与 report_finding 互补：report_finding 登记「发现了一个已验证漏洞」进漏洞库；
// report_chain_verification 则专门更新「某条利用链的可用性结论」，让链视图闭环。

func (t *ToolSet) chainVerifyTools() []actool.CoreTool {
	return []actool.CoreTool{t.reportChainVerification()}
}

func (t *ToolSet) reportChainVerification() actool.CoreTool {
	return t.writeExpTool("report_chain_verification",
		"回填一条利用链的实打验证结论，供利用链视图显示「是否可用 + PoC」。在用『利用链真实验证』提示实打完某条链后（无论走通与否）必须调用一次。chain_key 必须原样使用提示里给出的值。",
		obj(map[string]any{
			"chain_key": str("利用链标识，原样取自验证提示中给出的 chain_key。必填。"),
			"usable":    str("验证结论：usable(整条链走通)/partial(部分步骤成功)/not_usable(打不通)。必填。"),
			"evidence":  str("关键证据与最终影响：请求/响应片段、落地效果、卡点原因等。"),
			"poc":       str("可复现的最小利用步骤或请求（走通时必给；打不通可留空）。"),
			"title":     str("链标题（可选，便于展示）。"),
		}, "chain_key", "usable"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				ChainKey string `json:"chain_key"`
				Usable   string `json:"usable"`
				Evidence string `json:"evidence"`
				PoC      string `json:"poc"`
				Title    string `json:"title"`
			}
			_ = json.Unmarshal(in, &req)
			if strings.TrimSpace(req.ChainKey) == "" {
				return actool.Errorf("chain_key 必填：请原样使用验证提示里给出的 chain_key，否则结论无法贴回对应的利用链。"), nil
			}
			if strings.TrimSpace(req.Usable) == "" {
				return actool.Errorf("usable 必填：usable / partial / not_usable 三者之一。"), nil
			}
			if err := t.ts.UpsertChainVerification(req.ChainKey, req.Title, req.Usable, "", req.Evidence, req.PoC); err != nil {
				return actool.Errorf(fmt.Sprintf("回填验证结论失败：%v", err)), nil
			}
			return actool.Text(fmt.Sprintf("已回填利用链验证结论 chain_key=%s → %s；利用链视图会显示该链的验证徽标与 PoC。", req.ChainKey, req.Usable)), nil
		})
}
