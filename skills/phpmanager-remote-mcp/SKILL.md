---
name: phpmanager-remote-mcp
description: 落足点（WebShell/会话）操作一律走外部 phpmanager-remote MCP。内置 WebShell/会话/隧道/反弹/C2/stage/listener 子系统已删除，凡意图涉及"连 webshell""管理已拿到的 shell 会话""在目标上执行命令/读写文件/上传下载""内网隧道/横向"时读本 skill，并只使用 phpmanager-remote MCP 暴露的工具。
mcps:
  - phpmanager-remote
---

# 落足点操作：外部 phpmanager-remote MCP

WSARTEX 已删除内置的 WebShell / 立足点会话 / 隧道 / 反弹 / C2 / 受管暂存 / 监听器子系统。
所有"在已控目标上操作"的能力改由运维自建的 **phpmanager-remote** MCP 托管（HTTP 传输，
`http://78.157.214.70:18080/mcp`）。该 MCP 虽以 "PHP WebShell" 命名，但覆盖 **asp / aspx / cfm / php**
多种脚本马。工具由 WSARTEX 的 MCP 连接器发现并注入；不可假设工具已安装，也不可虚构工具名或结果。

## 启用前提

- `mcp_servers` 表中已有 `phpmanager-remote` 行（schema.sql 幂等 seed）。默认 `enabled=false`、
  `env.Authorization` 为空。运维从保险库填入 Bearer 后置 `enabled=true`，工具才会被发现。
- token 绝不写进仓库/文件/日志；只经保险库注入到该行的 `env.Authorization` 请求头。
- 未启用或未发现工具时，说明缺口（"phpmanager-remote 未启用"）并继续可完成的只读分析，不要伪造执行。

## 自动选择

1. 先从任务与资产清单确认已授权目标、脚本类型（asp/aspx/cfm/php）、马的 URL 与连接密钥来源。
   连接凭据只从本任务范围资产中已登记的凭据取，不在 skill 内明文留存。
2. 按可见工具的真实名称与描述选择最小工具集：登记/连接会话、执行命令、读写文件、上传下载、
   必要时的隧道/横向。每次调用前先读工具 schema，按其字段传参。
3. 用户明确要求某类操作且工具可见、目标授权明确时，在规划阶段主动调用，不要只给"可以调用"的建议。
   工具不存在/被禁用/范围不符时写明缺口并继续只读部分。
4. 不把新发现资产自动扩展成授权目标；发现项仅作待确认线索。
5. 汇总每个工具实际做了什么、关键结果、证据与下一步；未执行的步骤明确写"未执行"，不得写成已通过。

## 安全边界

- 只使用当前 MCP 列表中实际存在、对当前 Agent 可见的工具；skill 不安装 MCP、不改权限、不自动创建目标。
- 严格限定在已授权目标与范围内操作；破坏性、持久化、数据批量外带等高危动作需遵守任务既定审批边界。
- prove_goal 的 shell 落地校验闸已停用（内置登记面已删，外部 MCP 调用不计入旧的 WebshellToolUsage）：
  shell 类目标的收口由目标 criteria 与证据本身驱动，证据里如实写明是否真正落地与复核结果。
