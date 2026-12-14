package agent

import "wsartex/db"

// shell_gate.go —— prove_goal 的 shell 落地校验闸【已停用】。
//
// 内置 WebShell / 立足点会话子系统已整体删除，落足点操作改由外部
// phpmanager-remote MCP 托管。外部 MCP 的工具调用不计入 db.WebshellToolUsage，
// 原「必须有 shell_add / shell_exec 登记才放行」的判定不再成立。这里保留同签名
// 的空实现：shell 类目标一律放行，收口由目标 criteria 与证据本身驱动。
func guardShellGoal(_ *db.ExplorationStore, _, _ *db.Node) string { return "" }
