<div align="center">

# WSARTEX 详细说明

AI 自主渗透测试系统（Go 后端 + Next.js 前端）

[简明使用说明](README.md) · 原项目参考：**ARTEX**

**启动方式：装好 Python 后双击 `start.py`；停止运行 `quit.py`**（macOS / Linux / Windows 通用，不需要 Docker，见[安装与启动](#启动与停止)）

</div>

---

## 审批记录详情

全局「审批记录」、任务内「拦截审批」及对话中的审批卡片均支持展开查看详情，沿用本项目的组件和主题。

## 与最初 ARTEX 版本相比

当前 WSARTEX 从原始 ARTEX 的 Go + Norma 多 Agent 探索框架继续演进而来。最初版本已经具备双图数据模型、scope-as-code 范围守卫、流量记录代理、planner/worker/mainagent 协作、任务覆盖与 Markdown 报告；这些是当前系统的基础，并非本次新增。

| 能力 | 最初版本 | 当前版本及使用入口 |
| --- | --- | --- |
| 数据与部署 | 双 SQLite 图、开发脚本或手动构建；前端需单独构建后嵌入 | PostgreSQL 双图；`start.py` 自动准备依赖、构建前端并启动，另支持 Docker Compose；发布可用 `-tags embedui` 编译为内嵌前端的单二进制 |
| 探索协作 | Planner 派发意图、Worker 执行、Main Agent 人工引导 | 保留原链路，加入跨 work 执行过程检索、共享 todolist、更多可编辑 Agent/工具配置以及暂停、纠偏、补充目标等控制 |
| 资产数据 | 任务范围内由 Agent 发现并写入图 | 增加 ScopeSentry 导入、FOFA 与 IP.THC 手动同步，以及任务创建后的被动自动资产发现；新资产会联动漏洞情报 |
| 工具链 | 以本地命令、HTTP 工具为主，MCP 作为扩展接口 | 增加 MCP 安装器、工具发现与 Agent 授权；提供 Nuclei、Subfinder、WebPath、OOB 标记等内置 MCP，落脚点/Webshell 改为外部 MCP（`phpmanager-remote`）接入。可用工具受安装状态、连通性、Agent 授权和任务范围共同限制 |
| 漏洞情报 | Agent 可基于探索结果验证 | 增加 NVD、CISA KEV 同步、组件匹配和受限只读自动校验；匹配/版本命中仍只是线索，不直接生成漏洞发现。代码含 GHSA 数据解析/版本区间支持，但当前完整同步流程未调用 GHSA 同步 |
| 结果交付 | Markdown 报告与任务证据 | 增加 DOCX/Markdown ZIP、可编辑报告模板、截图附件、报告历史、可选叙述风格、结构化漏洞分析与人工复测记录 |
| 平台管理 | 单管理员与基础配置 | 增加多用户角色/权限、审计、三种界面语言、知识库、系统工具/MCP/Skills 管理及任务工作区 |

以下说明按“入口 → 触发条件 → 调用链 → 结果”描述当前实现。实际可执行能力以系统中已安装并显示健康的工具为准；界面有入口不代表外部依赖已经安装或服务已经可达。

## 功能使用方法与调用逻辑

### 1. 创建任务与 Agent 探索

1. 在「任务」中创建任务，填写目标和授权范围；确认范围包含计划检查的域名、IP、端口或应用。没有配置可用 LLM 时，任务不会进行真实的 LLM 探索。
2. 保存并启动后，服务端先建立任务范围和探索图。Planner 读取目标、授权约束、资产图和已完成探索，判断是否有新方向，并将有限的意图放入队列。
3. Worker 领取一条意图，读取关联资产与其他 Worker 的相关执行记录，调用分配给该 Agent 的工具；工具请求通过安全守卫检查，网络活动按当前代理/流量记录设置处理。
4. Worker 把资产、事实、证据或已确认漏洞写回资产图/任务探索图。图变更唤醒 Planner，重复规划与执行，直到目标被证明、没有新意图或任务被暂停/结束。
5. 人可在任务对话中补充提示、约束或目标，也可查看覆盖、活动、Worker 执行链与审批卡片。新增资产不自动等于授权；范围守卫仍是最后一道边界。

简化链路：

```mermaid
sequenceDiagram
  participant U as 操作员
  participant API as WSARTEX API
  participant P as Planner
  participant W as Worker
  participant G as 范围守卫/工具
  participant DB as 资产图与任务探索图
  U->>API: 创建任务并声明范围
  API->>DB: 写入任务目标与范围
  API->>P: 启动规划循环
  P->>DB: 读取图、覆盖与约束
  P->>W: 派发一条意图
  W->>G: 请求调用工具
  G-->>W: 范围内执行结果/拦截审批
  W->>DB: 写入资产、事实、证据或发现
  DB-->>P: 图变化唤醒下一轮规划
```

### 2. 工具目录与自动调用

在「系统 → 工具」查看工具并配置各 Agent 的可见/启用状态。内置工具的处理代码由程序提供；界面配置主要决定 Agent 是否能看到它、提示词/参数默认值等，不会凭空安装外部命令。Worker 的常用工具按功能分组如下：

| 工具组 | 使用目的 | 调用逻辑与结果 |
| --- | --- | --- |
| HTTP 探测与请求 | `http_probe`、`http_request`、`session_login` 检查服务、发送授权请求或建立登录会话 | Agent 根据意图选择工具；守卫检查目标范围与策略；请求结果可形成事实/证据，并可进入流量记录 |
| 响应分析 | `http_response_diff`、`api_contract`、`js_audit` 比较响应、分析 API 合约或客户端脚本线索 | 对已获取的响应/资源作分析；结果是进一步调查线索，不单独证明漏洞 |
| 证据与脚本 | `save_evidence`、`list_artifacts`、`save_script`、`run_script`、`poc_scaffold` 保存证据、列出任务产物、执行受控脚本或生成 PoC 骨架 | 脚本执行仍受工具策略、授权范围和审批门控制；PoC 骨架不是已验证漏洞 |
| 后台作业 | `job_start`、`job_status`、`job_output`、`job_stop` 管理耗时任务 | 先启动并得到作业 ID，再轮询状态/读取输出；停止只作用于对应作业 |
| 监听器 | `listener_start`、`listener_stop`、`listener_sessions` 管理任务 OOB 回连监听器 | 仅在相关测试方向需要时由 Agent 调用；监听记录用于关联标记，不应把回连本身夸大为任意代码执行 |
| 漏洞情报 | `search_vulns`、`get_vuln`、`get_poc`、`search_recent_critical` 查询已同步情报 | 只返回情报、影响条件或外部 PoC 链接；不会下载/执行第三方 PoC，也不能仅凭版本匹配登记 finding |
| 图与漏洞记录 | `insert_assets`、`list_assets`、`record_fact`、`list_findings`、`add_finding` | 资产/事实用于推进探索；`add_finding` 应只用于有本次任务可复核证据的确认结果，避免把情报命中当漏洞 |
| 知识与执行回看 | 知识检索、`search_all_worker_traces`、`get_worker_trace`、`node_detail` | Agent 可检索已有资料和其他 work 的过程，减少重复探测；不能越过当前任务的工具授权和范围 |

自动选择不是“把所有工具无条件跑一遍”：Agent 按提示词、目标线索和工具授权选工具；调用时再经过参数校验、范围/策略守卫与必要审批。MCP 工具还必须通过安装、服务健康检查和 Agent 可见性授权。

### 3. MCP 工具安装、注册和运行

Linux 部署可在项目目录执行安装器。安装器会准备受支持的二进制/模板、注册默认 MCP 服务并设置默认 Agent 可见性；具体依赖和参数以 [`mcp/README.md`](mcp/README.md) 为准：

```sh
cd /opt/wsartex
sudo bash ./mcp/install-mcp.sh --oob-public-url 'https://oob.example.com'
sudo systemctl restart wsartex
```

调用链：安装器写入服务配置和数据库注册项 → WSARTEX 重启时连接启用的 MCP 服务并执行 `tools/list` → 「系统 → MCP」显示连通状态与工具列表 → Agent 配置授予相应服务 → Agent 在任务中根据意图选择具体工具 → MCP Server 执行并将结果返回 Agent。

默认集成包括 Nuclei、Subfinder、WebPath、OOB 标记和 Webshell。此处的 Nuclei 集成只暴露安全的元数据/指纹能力，不提供 Nuclei 自动利用；Subfinder 不提供字典爆破；第三方 Hunter 查询未接入。安装器重复运行不会覆盖用户已经关闭的 Agent 授权。若只看到缓存工具而健康状态失败，工具当前不可用，应先检查服务、日志、权限和依赖。

OOB 安装后还需由部署者按需开放/转发 TCP 18889（HTTP 标记）和 18890（原始 TCP 标记）；安装器不修改云防火墙。HTTP 监听器返回空 204，TCP 只比较随机标记令牌；监听器会定期清理旧标记，不保存来访地址、请求头或请求正文。

### 4. FOFA、IP.THC 与 ScopeSentry 资产导入

**手动同步**：打开「资产同步」，配置 FOFA 邮箱/API Key 或 IP.THC 查询参数；先预览查询结果，再选择集合/任务并导入。FOFA 每次同步最多 5000 条，默认每页 100 条；IP.THC 支持子域查询与 IP 反向 DNS 查询。ScopeSentry 按其地址/API Key 连接，选择项目、任务和资产类型后导入。

**任务自动发现**：新任务保存授权范围后，服务端异步挑选最多 3 个域名/IP 锚点：根域/子域向 IP.THC 请求子域结果并向 FOFA 查询相关域名；IP 锚点向 IP.THC 查询反向 DNS，并按 IP 查询 FOFA。自动发现开关可在设置中关闭；FOFA 未配置 Key 时自动跳过 FOFA 部分。结果先进入全局资产库，再按范围规则关联当前任务。

授权处理有明确差异：根域下经验证属于该锚点的子域可写入本任务范围；IP 反查得到的跨根域名称仅作为候选资产，不自动授权。FOFA 结果只有匹配任务锚点/范围的资产才关联当前任务。任务活动中会显示发现数量与新增范围数量；失败原因写服务日志。外部被动数据源结果仍应由操作员核对授权边界。

### 5. 711 代理与流量记录

在「系统 → 设置」粘贴 711 提供的代理连接地址并保存，点击「测试」确认出口 IP，再点击「启用」将其设为全局代理；「停用」清除本次全局代理。该代理作用于通过全局代理配置的出站网络请求，包括任务网络工具以及支持代理的情报/资产查询请求。启用后不会在目标返回 403 或访问失败时自动切换或重试 711；需要操作员显式测试并启用。

若开启流量记录代理，Agent 的受记录 HTTP 请求经本机 MITM 记录代理转发；其上游再使用已配置全局代理。关闭流量记录后，出站请求可按全局代理直连转发。任务页面「流量」按任务查看已记录请求/响应，报告或 finding 可引用实际绑定的流量证据；不要用域名和时间猜绑定关系。

### 6. 漏洞情报同步、即时匹配和自动校验

在「系统 → 漏洞情报」查看同步状态并可手动启动同步。服务启动时会运行 NVD 与 CISA KEV 完整同步，之后约每 6 小时运行一次；启动 7 分钟后还会每 30 分钟拉取 NVD 近期高危情报快通道。可选设置 `NVD_API_KEY`、`GITHUB_TOKEN` 改善上游数据访问（GitHub Token 用于公开 PoC 元数据检索，不会执行 PoC）；数据保存到本地 PostgreSQL。源码也包含 GHSA 数据解析及版本区间处理，但当前 `Run` 同步链没有调用 GHSA 同步，因此界面/Agent 查询不会获得通过此路径拉取的新 GHSA 数据。

有两条情报使用路径：

1. **Agent 查询**：`search_vulns` 按厂商/产品/版本查情报；`get_vuln` 读单条 CVE 详情；`get_poc` 仅返回公开仓库链接；`search_recent_critical` 查询近期严重漏洞。Agent 可根据产品和版本自主调用。
2. **资产即时联动**：新资产写入或情报同步后，系统将资产指纹与本地情报库做异步匹配，在任务探索图添加「情报联动」提示。高危/严重或 KEV 候选还可能触发受限只读校验：比较已知版本影响区间，并对仍在任务范围内的 HTTP 服务根路径发送一次不跟随重定向的 HEAD 请求（6 秒超时）。校验结果以「自动校验」提示写回任务。

自动校验仅作为排查线索：最多每轮处理有限数量资产、同一任务资产设 24 小时去重；任务暂停/结束或资产不在范围时不执行。它不运行 PoC、不利用目标、不创建 finding，也不能单独作为报告漏洞结论。确认漏洞仍需在授权范围内进行独立、可复核的验证。

### 7. 自定义 XSS 探针提示

在「系统 → 设置」填写自定义 XSS 探针并保持「自动注入」开启。配置会在每次启动 Worker 时读取，并加入该 Worker 的系统提示；关闭开关或清空内容后，之后启动的 Worker 不再收到该提示。它只提供测试方向，不会由设置页面自动向目标发送请求；具体是否使用仍取决于任务意图、授权范围和工具守卫。只应配置自己控制的回连域名，并在明确授权的测试环境使用；不得将第三方用户浏览器导向未经授权的远程脚本。

### 8. 报告、模板与叙述风格

在「系统 → 报告管理」先配置出具方、人员、Logo、CVSS 版本和模板；生成时从任务选择已确认漏洞及报告语言，再选择 DOCX 或带截图的 Markdown ZIP 并查看报告历史。确认漏洞可由 reporter Agent 自动撰写 Markdown 漏洞详情；交付报告生成时再生成报告级摘要/服务结果，并可按选定风格重新生成漏洞叙述覆盖层，不会改写已审核的持久漏洞记录。

叙述风格可选专业或白话第一视角。白话风格按证据时间顺序说明做了什么、看到什么、证据如何支持判断及为何进入下一步，允许克制的轻幽默；不生成隐藏的逐字思维链。报告的「隐藏内部路径」开关默认开启，只控制平台自身临时目录等内部路径；关闭后可保留更多路径信息。目标 URL、受影响端点和复现路径会按证据记录。该开关不是通用敏感信息脱敏器，也不会替代人工审查；报告只应发给有权接收的对象。

漏洞详情中的影响、风险、修复建议、CVSS 与复现步骤来自漏洞结构化分析/持久富化；截图上传后绑定到复现步骤，生成文件时一并导出。报告输入仅应包含已确认且有证据支撑的发现；情报匹配或自动校验提示不是已确认漏洞。

### 9. 手动复测、知识库与治理

- **手动复测**：在任务漏洞列表或漏洞详情点击「复测」，可提供修复版本、测试条件或限制；系统启动独立 `retester` Agent 会话并保留结论/证据。结论为「已修复」且会话正常完成时才自动更新漏洞状态；「仍可复现」「无法确认」、失败或中止不会自动标成已修复。
- **知识库**：在「系统 → 知识库」导入或编辑全局资料/任务资料；Agent 按任务需要调用知识检索工具。默认关键词检索；配置兼容 OpenAI 的 Embeddings 接口并启用 pgvector 后可语义检索。调用记录可在界面查看。
- **账号权限**：在「系统 → 用户与权限」创建用户、分配角色及数据范围；只读角色用于查看，审计页用于核对登录与权限变更。按最小权限配置，MCP/Agent 工具授权也应逐项检查。
- **语言**：顶栏切换简体中文、繁体中文或 English；报告语言在生成流程中独立选择，不随界面语言强制变化。

### 10. 落脚点/Webshell 能力（已外置为外部 MCP）

> **变更（webshell 移除大改，已并入 main 并部署两台生产）**：内置 webshell / session / tunnel / c2 /
> listener / reverse 子系统**已整体删除**，不再在本程序内建立或执行会话。落脚点类操作统一改为路由到
> **用户自管的外部 webshell MCP**（`phpmanager-remote`，覆盖 php/asp/aspx/cfm）。

接入方式 = 一行 `db.mcp_servers`（transport `http`、url、`env` 映射为 HTTP 头含 `Authorization`），
schema 里以 `enabled=false` 占位种子存在，配套路由 Skill `skills/phpmanager-remote-mcp/SKILL.md`；
部署时需确认该行存在并按需 `enabled=true`、Bearer 配好（见 §「远程 MCP」与 AGENT-SETUP §9.2）。
**保留**只读的 `/api/credentials/intranet` 凭据台账（喂资产页，不执行）。Agent 仍只能在任务授权范围内调用，
危险远端操作要求明确人为批准，Agent 不得自行批准；此能力不等于自动植入 webshell，也不会无授权部署文件。

### 11. 审批与范围守卫

工具调用前，系统依据任务 scope、操作约束与工具风险分类检查目标和动作；范围外请求拒绝，可能产生破坏或外传影响的操作可进入审批。用户可从全局「审批记录」、任务「拦截审批」或对话审批卡查看参数和原因并作出处理。审批通过只放行该项请求，不会自动扩大任务范围；修改授权范围应回到任务范围管理入口明确操作并留存记录。


## 资产同步（ScopeSentry）

支持从 ScopeSentry 直接同步资产数据，免去重复收集：

- 在「**资产同步**」页填 ScopeSentry 的地址与 API Key，接入数据源；
- 按**项目**或**任务**维度选择要同步的目标与资产类型（域名 / 子域 / IP / 端口 / 站点 / 端点…）；
- 一键导入并按公司资产范围归并，直接进入 WSARTEX 的资产图供 agent 探索使用。

## 报告、知识库与账号治理

- **交付报告**：在「系统 → 报告管理」配置出具方、Logo、人员与 CVSS 版本，保存多份模板；按任务和漏洞子集生成简体中文、繁体中文或英文 DOCX，也可生成带截图资源的 Markdown ZIP，并管理历史报告。
- **漏洞结构化分析**：确认漏洞后自动生成影响、风险、修复建议、CVSS 与结构化复现描述；详情页可重新分析和编辑漏洞字段。
- **复现截图**：上传截图并绑定复现步骤，可排序、改说明；截图随 DOCX 或 Markdown ZIP 导出。
- **两层知识库**：「系统 → 知识库」支持全局知识与任务资料、手工编辑、TXT/Markdown/CSV/JSON/DOCX/PDF 导入、检索预览和调用日志。默认关键词检索；配置兼容 OpenAI 的 Embeddings 接口并启用 pgvector 后可语义检索。任务 Agent 可直接调用知识检索工具。
- **多用户权限**：「系统 → 用户与权限」可创建账号、设置角色范围字段（全局 / 已分配 / 本人）并编辑权限矩阵。内置管理员、操作员、审计员和只读角色；登录与权限管理操作记录在审计页。旧版单管理员密码会在启动时迁移到内置 `admin` 账号，旧用户名 `WSARTEX` 仍可用于登录。
- **语言选择**：顶部语言菜单提供简体中文、繁体中文和 English；报告可独立选择语言。

### Docker 部署

Docker 是可选部署方式；本地 `start.py` 流程保持可用。Docker Compose 会启动 PostgreSQL/pgvector 与 WSARTEX，并持久化数据库、工作数据和 Skills：

```bash
cp .env.example .env
# 编辑 .env，设置足够长且唯一的 POSTGRES_PASSWORD
docker compose up --build -d
```

默认通过 `http://localhost:8787` 访问。首次登录仍在页面设置管理员密码。Compose 的 `pgdata`、`wsartex_data` 和 `wsartex_skills` 卷需纳入你的备份计划。容器运行时的报告生成需要 Python 文档依赖，镜像已包含；本地运行时请在当前 Python 环境安装 `python-docx`、`pdfplumber` 和 `pypdf`。

---

## 安装

> 依赖数据库 **PostgreSQL**；探索需配置 **LLM**（`ANTHROPIC_API_KEY` 或 `OPENAI_API_KEY`，也可在 UI 里配）。
>
> **跑起来只需要两步：装好 Python，然后运行 `start.py`。** 其余依赖（Go / Node / PostgreSQL）脚本会检测并在你确认后自动安装。
>
> **自动化 agent / 运维、或需要非交互逐步安装（含 penelope、suo5、chisel、ligolo、impacket 等 `start.py` 不负责的军火库工具）：见 [`AGENT-SETUP.md`](AGENT-SETUP.md)。** 那份文档可脚本化地覆盖从零到构建、交叉编译、systemd 部署、钉版工具清单的全过程。

### 启动与停止

> **不需要 Docker。** 前置条件只有一个：本机已安装 **Python 3.8 或更高版本**。
> - macOS：在终端运行 `python3 --version` 确认已安装；如提示缺失可到 <https://www.python.org/downloads/> 下载安装。
> - Windows：到 <https://www.python.org/downloads/> 下载安装，**安装时勾选「Add Python to PATH」**。
> - Linux：`sudo apt install python3`（或发行版对应的包管理器）。

下载整个项目文件夹后，**双击 `start.py`**（或在项目根目录执行 `python3 start.py`）。它会：

1. **识别当前操作系统**（macOS / Linux / Windows），并据此选择后续的安装与启动方式
2. **检测外部依赖**：Go、Node.js、npm、PostgreSQL 客户端，以及可选的 nmap、ripgrep
3. 若有必需依赖缺失，**让你选择**：
   - `1` 退出运行，自己手动安装（脚本会打印对应系统的安装命令）
   - `2` 由脚本自动安装（macOS 用 Homebrew；Linux 按发行版选用 apt/dnf/pacman/zypper/apk；Windows 用 winget/choco/scoop）
4. 自动安装完成后，**让你选择**：`1` 退出运行，`2` 启动 WSARTEX
5. 若必需依赖齐全、但缺少可选工具（nmap / ripgrep），**再问一次**：`1` 跳过直接启动，`2` 安装后启动
6. 依赖就绪，**启动 WSARTEX**，并在默认浏览器中打开管理界面

启动过程还会自动完成：准备并启动 PostgreSQL（创建角色与数据库、随机生成密码）、生成 `config.json`（已存在则不覆盖）、构建前端、编译后端、后台启动服务并等待健康检查通过。

首次全流程约 **5–20 分钟**（取决于是否需要装依赖）；之后再次运行 `start.py` 只需数秒——已完成的步骤会自动跳过，检测到服务已在运行则直接打开浏览器。

**停止服务：运行 `quit.py`**（同样双击即可）。它会结束所有与 WSARTEX 相关的进程并确认端口已释放。数据库 PostgreSQL 属独立的系统服务，`quit.py` **不会**停止它；需要时它会打印对应命令。

```bash
python3 start.py    # 启动（检测依赖 → 构建 → 后台启动 → 打开浏览器）
python3 quit.py     # 停止（结束 WSARTEX 全部相关进程）
```

说明：

- 服务只监听 `127.0.0.1`，不对局域网开放；运行日志与 PID 在 `data/wsartex-launcher.log`、`data/wsartex-launcher.pid`（该目录已被 `.gitignore` 忽略）。
- 首次下载源码后需要联网安装外部工具和前端依赖。Go 依赖已包含在 `vendor/`，核心 SDK 源码在 `third_party/norma/`；`web/node_modules/` 与 `web/.npm-cache/` 不随仓库分发。启动器会按需运行 `npm ci`，已有本地缓存时会优先尝试离线安装，失败后联网重试。
- 无需手动新建 `data/`，启动器会自动创建；全新安装时也会生成 `config.json` 与登录签名密钥 `jwt.key`。
- 若 `config.json` 丢失但数据库角色已存在，启动器无法得知原密码，会提示你参考 `config.example.json` 手动补齐数据库连接配置，再重新启动。
- 自动化/无图形环境下启动：`python3 start.py` 同样可用，只是浏览器打开失败会给出提示而不中断。

---

## 手动更新源码

程序没有自动更新通道。使用 Git 下载的项目可在保存本地修改后手动运行 `git pull`；使用源码压缩包的项目则手动替换程序源码，并保留本地配置和数据。

更新代码后**重新运行 `start.py`**：它会自动判断哪些步骤需要重做，只重跑必要的部分。Go 依赖已包含在 `vendor/`；前端依赖可复用本地安装或缓存，新增或缺失的依赖需要联网安装。

> 升级只换程序、不动数据：PostgreSQL 数据库、`./data`（SQLite 流量索引、transcripts 等）、`./skills` 都会保留。**数据库迁移无需手动执行**——`wsartex` 每次启动会幂等重跑 `schema.sql`（含 `ADD COLUMN` / `CREATE INDEX IF NOT EXISTS`），即“重启即迁移”。升级前仍建议先备份 `./data` 与数据库。
>
> 注意 **JWT 签名密钥 `jwt.key` 存放在可执行文件同级目录**（即项目根目录），不在 `./data` 下。它决定登录态是否延续，备份时别漏。

---

## 配置

**数据库**（`config.json`，或用环境变量 `WSARTEX_PG_DSN` 覆盖）：

```json
{
  "database": {
    "host": "127.0.0.1", "port": 5432,
    "user": "wsartex", "password": "yourpass",
    "dbname": "wsartex", "sslmode": "disable"
  }
}
```

**LLM**：`export ANTHROPIC_API_KEY=sk-...`（或 `OPENAI_API_KEY`），也可在 UI 的「LLM 配置」页填写。
可选：`WSARTEX_LLM_PROVIDER` / `WSARTEX_LLM_MODEL` / `WSARTEX_LLM_BASE_URL` / `WSARTEX_LLM_PROXY`。

**并发**：每个任务的 work agent 数在「系统配置」里配置（默认 3）。

**恢复初始状态**：在「系统配置 → 清除所有数据」中输入当前登录密码并确认，可永久清除项目数据库中的历史与配置、`data/` 工作区及登录密钥，自动重启后进入首次设置密码页面。该操作不进入回收站、不自动备份；程序、数据库连接配置和项目 skills 文件保留。清除期间会停止后台任务，旧登录凭据随之失效。

**常用参数**：`./wsartex -addr :8787 -proxy :8788`（`-addr` 前端+API，`-proxy` 流量录制代理）。`start.py` 默认按该端口组合拉起服务。

### 远程 MCP（http / sse）

远程 MCP 可在系统设置中选择 `http`（Streamable HTTP）或 `sse`（旧版 SSE）。
旧版 SSE 服务通常使用 `GET /sse` 建立事件流，再通过服务返回的
`/message?sessionId=...` 接收 JSON-RPC 请求；配置时将 URL 填为 `/sse`，请求头按
`Authorization=Bearer <token>` 填写。

### 反向代理部署（HTTPS / 只开放 443）

前端和 API/SSE 都由同一个后端端口（默认 `:8787`）提供，实时活动流默认走**同源**地址，因此**无需配置 `NEXT_PUBLIC_SSE_BASE`**，公网只开放 443、把 8787 留在内网即可。

SSE 是长连接 + 持续推送，反代**必须关闭缓冲**，否则浏览器能连上却收不到事件（表现为活动流一直转圈）。Nginx 示例：

```nginx
server {
    listen 443 ssl;
    server_name your.domain.com;
    # ssl_certificate / ssl_certificate_key ...

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;

        # SSE 关键项：关缓冲、长超时、HTTP/1.1
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
    }
}
```

> 仅当 SSE 需要走与页面不同的来源（如独立子域）时，才在**构建期**设置 `NEXT_PUBLIC_SSE_BASE`（该变量在 `next build` 时固化进静态包，容器运行时再设无效）。

---



## 开发

### 手动漏洞复测

任务详情的「复测」页签可分页选择本任务的漏洞、查看历次结论和证据，并手动发起复测。启动后保留当前页签，显示转圈图标和「复测中」；确认修复后同步更新漏洞状态。

在漏洞列表每行操作区点击「复测」，或在漏洞详情的「漏洞复测」区域点击「发起复测」，填写可选的修复版本、测试条件或限制，系统会创建独立的复测 Agent 会话，启动后保留当前页面。列表的平铺、按任务分组和资产视图均支持该入口；复测运行时显示转圈图标和「复测中」，需要查看时点击进入对应会话，结束后恢复「复测」。复测无需重新启动原扫描任务，结论分为「仍可复现」「已修复」「无法确认」，每次的结论、证据和会话链接保存在漏洞详情中。

新版后端首次启动会预置可编辑的「漏洞复测」（`retester`）Agent，可在 Agent 管理中配置提示词、LLM、运行预算和工具。默认使用其绑定的 LLM，未绑定则使用全局激活配置。复测会话成功完成且结论为「已修复」时，系统自动将漏洞处置状态改为「已修复」；执行中、失败、停止或其他结论保留原状态。原始证据和报告始终保留。也可在状态下拉菜单中手动选择「已修复」。同一漏洞正在复测时复用已有会话，停止、失败或服务重启后可重新发起。

本版历史记录通过漏洞详情和会话查看，暂未纳入漏洞报告导出或任务归档包，也未自动关联流量包。演示模式只生成明确标注的模拟记录，不请求真实目标。

### 本地运行与测试

日常使用只有两个入口：**启动 `start.py`、停止 `quit.py`**（见上一节「启动与停止」）。下面几条是改代码时用的命令：

- 后端：`go run ./cmd/wsartex`（不带 `-tags embedui` 则不内嵌前端）
- 前端：`cd web && npm run dev`（`/api` 反代到后端，带热更新）
- 测试：`./test.sh`（把测试指向独立的 `wsartex_test` 库；直接 `go test ./...` 会连上开发库，别这么跑）
- Mock 预览（无后端）：`cd web && NEXT_PUBLIC_MOCK=1 npm run dev`

---

## 系统技术架构

WSARTEX 是一套 **LLM 多 agent 驱动的自主渗透系统**：Go 单体后端（内嵌 Next.js 前端）+ PostgreSQL，agent 能力由 `norma` SDK 提供（`agentcore` / `tool` / `permission` / `harness` / `memory` / `transcript`）。核心是**双图架构**，以及围绕它的两条自主性机制：**worker 间过程级信息交换**与 **planner 多轮共享 todolist 稳定攻击链路**。

> **依赖与本地模块**：Go 依赖与核心 SDK 源码已包含在仓库中；首次构建仍需准备外部工具和前端依赖。
> - Go 依赖在 `vendor/`；前端通过 `npm ci` 安装，`web/node_modules/` 与本地缓存 `web/.npm-cache/` 均被 Git 忽略。
> - 核心 SDK **norma 的完整源码已收进仓库**，作为本地模块 `third_party/norma`（模块名 `wsartex/norma`），由 `go.mod` 的
>   `replace wsartex/norma => ./third_party/norma` 指向，不再依赖任何外部仓库。
> - **改 `third_party/norma` 的源码后，需要重跑一次 `go mod vendor`**，否则 `vendor/` 里仍是旧副本、构建不会生效。

### 总体分层

```mermaid
flowchart TB
  subgraph FE["前端 Next.js（go:embed 内嵌单二进制）"]
    UI["仪表盘 · 任务 · 资产 · 覆盖图 · 流量 · 工作空间 · 系统配置"]
  end
  subgraph SRV["server（Go net/http）"]
    API["REST /api/*　JWT 鉴权　SSE"]
    ENG["engine 调度循环"]
    MGR["Manager　任务/引擎/store 生命周期"]
  end
  subgraph AG["agent（norma SDK）"]
    GO["goals　目标分解 + 提取范围"]
    PL["planner　规划者（唯一意图生成者）"]
    WK["worker　执行者 ×N"]
    MA["mainagent　人在环路"]
  end
  subgraph DB["PostgreSQL"]
    AGRAPH["资产图　assets / companies / task_scope"]
    EGRAPH["探索图　exploration_nodes / anchors / activity"]
  end
  subgraph SUB["支撑子系统"]
    PROXY["流量记录代理　MITM + CA 留痕"]
    GUARD["guard / intercept　工具审批门"]
    ENR["enrich　DNS / HTTP 异步补全"]
    EXT["MCP · skills · memory · report"]
  end

  UI -->|HTTP| API
  API --> MGR --> ENG
  ENG --> PL
  ENG --> WK
  API --> MA
  API --> GO
  PL --> DB
  WK --> DB
  MA --> DB
  GO --> DB
  WK -->|"Bash / HTTP 全程留痕"| PROXY
  WK --> GUARD
  WK --> ENR
  PL -.-> EXT
  WK -.-> EXT
  MA -.-> EXT
```

| 层 | 职责 |
| --- | --- |
| **前端** | Next.js 静态导出，`go:embed` 内嵌进单二进制；可视化任务/资产/探索链路/覆盖图，人在环路对话 |
| **server** | `net/http` 路由 + JWT 鉴权 + SSE；`Manager` 托管任务、引擎、DB store 的生命周期 |
| **engine** | 每任务一个 `plannerLoop` + N 个 worker goroutine；意图领取、超时/暂停/drain |
| **agent** | goals / planner / worker / mainagent，`ToolSet` 把双图暴露成 LLM 工具 |
| **db** | 双图的 Postgres 落地（pgx）；schema 随 `go:embed` 每次启动幂等建表 |
| **支撑** | 记录型 MITM 代理、审批门、异步补全、MCP/技能/记忆/报告 |

### 双图架构：探索图 + 资产图

系统把「**目标是什么**」和「**测到了什么程度**」拆成两张相互独立、又通过锚点相连的图：

- **资产图（Asset Graph，全局共享）**：跨任务同一份的资产真值库。节点为 `root_domain / subdomain / ip / service / app / endpoint`，归属公司；域名→子域→服务→端点的父子关系与去重 key 全部由程序计算，agent 只提交原始信息。
- **探索图（Exploration Graph，每任务独立）**：一次任务的“思考与推进”过程。节点为 `goal（目标）/ intent（意图）/ fact（事实）/ finding（漏洞）/ hint（提示）`，靠 `spawns / derived_from / yields / proves` 等边连成**血缘链**，回答“哪个方向派生自哪些事实、产出了什么”。
- **两图靠锚点相连**：`exploration_anchors(node_id, asset_id)` 把意图/事实/漏洞锚定到具体资产上——于是既能从“探索方向”看它打的是哪些资产，也能从“某个资产”反查它在本任务被哪些意图测过、得出过哪些事实。这也支撑了**资产测试覆盖度**与**资产覆盖图**（范围内资产 + 已测高亮）。

```mermaid
flowchart LR
  subgraph EG["探索图（每任务独立 · 推进链）"]
    direction TB
    G["goal 目标"]
    I1["intent 意图 A"]
    F1["fact 事实"]
    I2["intent 意图 B"]
    FD["finding 漏洞"]
    G -->|spawns| I1
    I1 -->|yields| F1
    F1 -->|derived_from| I2
    I2 -->|proves| FD
  end
  subgraph AG["资产图（全局共享 · 真值库）"]
    direction TB
    RD["root_domain"]
    SD["subdomain"]
    SV["service"]
    EP["endpoint"]
    RD --> SD --> SV --> EP
  end
  I1 -. anchor .-> SD
  F1 -. anchor .-> SV
  I2 -. anchor .-> EP
  FD -. anchor .-> EP
```

> 分工：**planner** 读探索图态势、判目标、只在有未覆盖的新方向时派**意图**进 frontier；**worker** 领**一条意图**、用真实工具执行、把新资产/事实/漏洞写回两图后即停。资产图是共享事实，探索图是每任务的推进链。

### 引擎与意图生命周期（一次探索的闭环）

引擎是**事件驱动**的闭环：图一变就唤醒 planner，planner 派意图，worker 领意图执行并写回，写回又触发下一轮——直到目标被证明（`prove_goal`）。

```mermaid
sequenceDiagram
  autonumber
  participant EV as 图变更 debounce
  participant P as planner
  participant FR as frontier 意图队列
  participant W as worker
  participant PX as 记录代理
  participant DB as 双图 + activity

  EV-->>P: 唤醒
  P->>DB: 读态势(graph_overview 预取 + coverage/scope)
  P->>FR: 派 0..N 个意图(带 asset_ids)
  Note over P,FR: 大多数唤醒派 0 个——无新方向即结束
  W->>FR: claimNext 领一条意图
  W->>DB: 取意图 asset_ids 的原始资产作为初始信息
  W->>PX: 真实工具执行(Kali / Bash / HTTP)
  PX-->>W: 响应(全程留痕 + CA 验证)
  W->>DB: 写回 fact / asset / finding + 每步 activity
  DB-->>EV: 图变更
  EV-->>P: 再次唤醒(闭环)
```

### worker 间的过程级信息交换

一次深入的探索里，很多有价值的观察（某个报错、某段响应、某个隐藏参数）出现在一个 worker 的**执行过程**中，却未必被写成正式 fact。为避免重复劳动、让链路上的 worker 能站在彼此的肩膀上，worker 具备**跨 work 检索过程**的能力：

- `search_all_worker_traces(q)`：在**本任务其他 work 的执行过程**里按关键字检索（自动排除自己这条意图的步骤），命中项带 `intent_id`；
- `list_worker_traces` / `get_worker_trace(intent_id, step_ids=[…])`：先看有哪些 work 跑过，再取某个 work 具体几步的完整内容做细节交换。

这样即便探索图上还没有对应的 fact，后续 worker 也能复用他人过程中的观察——**信息在 worker 之间以“执行过程”为粒度流动**，而边界不变（每个 worker 仍只做自己领到的那条意图）。

```mermaid
flowchart LR
  WA["worker A（意图 #12）"] -->|"每步 activity"| ACT[("探索图 · activity 过程库")]
  WB["worker B（意图 #34）"] -->|"每步 activity"| ACT
  WC["worker C（意图 #56）"] ==>|"1) search_all_worker_traces(q)"| ACT
  ACT ==>|"2) 命中 A/B 的步骤（排除自己）"| WC
  WC ==>|"3) get_worker_trace(id, step_ids)"| ACT
  ACT ==>|"4) 返回完整过程内容"| WC
```

### planner 多轮共享 todolist → 稳定的攻击链路

真实攻击链往往是**有前后依赖的多步序列**（如：发现注入点 → 拿到凭据 → 横向 → 提权），一次性把这些并行派下去只会乱套。planner 因此持有一份**按任务保留、跨唤醒共享的规划待办（todolist）**：

- planner 是事件驱动的——图一变就被唤醒，但**每次唤醒是全新会话**；共享的 todolist 让它把一条串行利用链**记录一次**、然后在后续多轮里**按依赖逐步派意图**，而不是把整条链在一轮里全部前置展开；
- 每轮只对「前置步骤已完成、其依赖的 fact 已存在」的下一步派意图，并随进展更新清单（把已被 fact 满足的步骤标完成）。

```mermaid
flowchart TB
  subgraph TODO["共享 todolist（按任务保留 · 跨唤醒常驻）"]
    direction LR
    T1["1 注入点　[已完成]"]
    T2["2 取凭据　[进行中]"]
    T3["3 横向　[待前置]"]
    T4["4 提权　[待前置]"]
    T1 -.前置满足.-> T2 -.-> T3 -.-> T4
  end
  R1["第 1 轮唤醒　派意图①"] --> T1
  R2["第 2 轮（①产出 fact）　派意图②"] --> T2
  R3["第 3 轮（②产出 fact）　派意图③"] --> T3
```

于是攻击链在“事件驱动 + 无状态会话”的环境下依然**稳定推进、不重复、不错序**——这是 WSARTEX 能自主走完多步利用链的关键。

---

## 性能与运维基线

生产部署的性能、数据库调优、缓存与慢查询处理规范，统一维护在 **[OPS-PERFORMANCE.md](OPS-PERFORMANCE.md)**：PostgreSQL 配置基线、nginx 静态资源缓存、索引/BRIN 选型、热点接口的进程内缓存模式、Redis 的取舍与接入方法，以及回滚点与变更台账。做任何“优化/变慢”类工作前务必先读。

---

## 许可与免责声明

### 开源协议

本项目基于 ARTEX 修改，采用 **GNU Affero General Public License v3.0 或后续版本（AGPL-3.0-or-later）**。完整条款见 [LICENSE](LICENSE)，原项目来源、修改说明和第三方版权见 [NOTICE.md](NOTICE.md)。第三方组件仍保留各自的版权和许可证，不因本项目的整体授权而被替换。

以下是便于理解的摘要，具体权利义务以 LICENSE 及适用的第三方许可证为准：

- 可以使用、复制、修改和分发，也可以商业使用。
- 仅在本地自己使用或修改，且不分发、不向其他用户提供修改版的网络交互服务，通常无需公开修改后的源码。
- 分发原版或修改版时，应保留版权、许可和免责声明；修改版应注明修改及日期。受本协议覆盖的衍生作品应按 AGPL 授权；分发可执行程序时，还须按协议提供完整的对应源码。
- 修改版本支持用户通过网络交互时，须显著向这些用户提供免费获取该版本完整对应源码的方式。源码提供义务不等于必须公开数据库、密码、API Key 等运行数据或凭据。

### 使用建议与法律责任

建议先在本地隔离靶场中学习、研究和验证。对实际系统开展安全测试时，应事先取得必要授权，明确目标范围、测试方式及数据处理边界，并遵守适用法律法规。不得利用本工具从事非法入侵、数据窃取、勒索、拒绝服务等违法活动。

这些建议和法律责任提示不构成对 AGPL 所授予权利的额外限制，也不代替目标系统所有者的授权。

### 免责声明

在适用法律允许的范围内，本项目按“现状（AS IS）”提供，不附带任何明示或默示担保。作者、版权持有人及贡献者的免责与责任限制以 LICENSE 第 15、16 条及适用法律为准。使用者应自行评估使用风险，保护数据并履行相应的法律义务。
