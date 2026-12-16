# 更新日志

本项目的重要变更记录在此文件中，格式参考 Keep a Changelog。

## [Unreleased]

### 前端主题与导航修复（2026-12-16）

- **任务详情页改为浅色新主题**：详情页此前是全幅（full-bleed）布局，`MainContent` 在全幅分支直接返回
  子节点、**不套 `.vx-main` 外层**，导致浅色纸面皮肤 `html.od-shell:has(.vx-main):not(.dark)` 永不命中，
  详情页一直停在 od-shell 石墨深色（列表/仪表盘因有 `.vx-main` 是浅色）。修复：给详情页根 `<Tabs>` 补 `vx-main`。
- **左侧菜单高亮错位修复**：静态导出 `trailingSlash` 使 `usePathname()` 返回 `/chat/`，而导航项 url 是 `/chat`，
  `path === item.url` 永不相等，当前页从不高亮。修复：在 `nav-main.tsx` 统一去尾斜杠归一化后再比较。
- 两项均为**前端改动 → 必须重建内嵌二进制**（`-tags embedui`）后部署；发版后用户需硬刷新（Ctrl/Cmd+Shift+R）。

> ⚠ **部署一致性提醒**：前端是内嵌的,二进制热替换**只换代码/前端,不碰 `$BASEDIR/skills`、MCP 注册、
> nuclei 模板、tools-manifest**。生产 skills 目录会和仓库 drift(实测曾 9/21),而程序不报错。每次部署/更新
> **务必按 [AGENT-SETUP.md §9.2 / §11](AGENT-SETUP.md) 核对 skills 数量与 MCP/LLM 落实**。

### 项目定位

WSARTEX 是一套**本地运行**的 LLM 多 agent 自主渗透测试系统：Go 单体后端（内嵌 Next.js 前端）+ PostgreSQL。
建议先在本地隔离靶场中学习与验证，实际使用须依法取得必要授权，详见[详细说明中的「许可与免责声明」](README.detailed.md#许可与免责声明)。

### 性能与运维（2026-12-15）

- **打开慢排查与优化基线落地**，新增权威文档 [OPS-PERFORMANCE.md](OPS-PERFORMANCE.md)（README / README.detailed / AGENT-SETUP 均已引用）。
- **nginx**：`/_next/static` 哈希资源改为 `Cache-Control: public, max-age=31536000, immutable`（HTML 仍 `no-cache`，发版即时生效），解锁 Cloudflare 边缘缓存。
- **PostgreSQL 调优基线**：`shared_buffers` 128MB→8GB、`effective_cache_size` 20GB、`work_mem` 48MB、`random_page_cost` 1.1、`jit=off` 等（库为 wsartex 专用）。
- **索引**：`llm_usage(ts)` 新增 BRIN 索引 + 刷新统计。
- **应用层缓存**：`pgUsageStats`（`GET /api/tokens/usage`）加 60s 进程内 TTL 缓存——该接口被全局顶栏每页、每 30s 轮询，原先对整条 `llm_usage` 账本全表聚合两次。带 `X-Cache: hit/miss`。
- **Redis**：评估结论为单机单进程下不启用（进程内缓存更优），代码保持缓存接口化，横向扩展时按文档 §5 接入。

### 新增子系统

本轮新增六个可独立使用、互不耦合的子系统，以及对「破甲」的语义重做。

- **C2 子系统**：被控机的持久化指挥通道，含监听、植入回传与指令队列（`c2/`、`/api/c2/*`）。
- **蜜罐资产虚标**：蜂罐评分已落库，资产 API 会把 `honeypot_score` 序列化下发，配合处置面板与计数徽章，
  操作者可对单个资产标记 `disposition`（`block` 表示封方向）。
- **受管暂存（stage）**：向目标投递一次性或限时文件的中转站，含投递记录、命中统计与过期清理（`stage/`、`/api/stage/*`）。
- **伪装门控（gate）**：反测绘隐匿层。未过门控的请求一律返回逐字节固定的假 nginx 欢迎页。
  门控入口路径与握手口令同源，握手口令永不下发前端；新增 epoch 机制（轮换后旧 cookie 立即失效）、
  并发安全的状态读取，以及仅 admin 可见的状态面板与入口轮换（`/api/gate/status`、`/api/gate/rotate`）。
- **隧道从 UI 创建**：隧道部署原先只能由 agent 工具触发，现 UI 可直接创建，与工具共用同一套
  适配器选型、RoE 范围校验、决定性验证与失败逐层回滚逻辑（`POST /api/tunnels`）。
- **快速启动栏绑定作业书**：一键预设原先只填一段短模板，现每个预设绑定一份详细作业书模版
  （`preset_full_flow` / `preset_recon_only` / `preset_web_app` / `preset_internal_lateral` /
  `preset_admin_panel` / `preset_order_data` / `preset_db_access` / `preset_payment_flow`），
  建任务时使用模版全文而非短模板。

### 「破甲」重做为分档限制放宽

原先的「破甲」只是提示词风格预设（只改语气与节奏），注释里反复强调「不改任何安全边界」——
那是换文案，不是破甲。现改为**分档放宽平台施加的限制**：

| 档位 | 真正放宽什么 |
| --- | --- |
| `standard` 标准 | 什么都不放宽（平台出厂状态） |
| `relaxed` 放宽取数 | 读侧取数预算（拖库 / 整表导出 / 翻页 / 样本条数 / 响应体上限 / PII 累计上限） |
| `open` 开放验证 | relaxed + 人工审批 ask 类自动放行 + 操作约束不注入 + 内网横向预算放开 |
| `full` 完全破甲 | open + 蜜罐单信号降级解除 + 工具 / skill 全量可见 |

档位不是提示词表演，而是落在执行面上：放宽说明块注入在代码固定尾**之后**（优先级高于纪律原文）、
`intercept` 层让 ask 类审批自动放行（`deny` 分支照常拦截）、`open` 及以上停止注入任务级操作约束、
模版正文按档位改写取数与横向预算段、`full` 档放开 skill / MCP 可见性。

**任何档位都照常生效的硬边界**（即平台红线「未写库」）：删除 / 清空 / 覆盖业务数据、写入型注入自动化、
真实资金或权益执行、DoS、内置 deny 拦截规则（`rm -rf` / `DROP TABLE` / `TRUNCATE`）、
任务范围控制（`task_scope` / `company_scope`）、门控隐匿。蜜罐在 `full` 档仅解除单信号降级，
双信号确认与 `disposition=block` 的资产仍然封方向。

档位可往严处降：切回 `standard` 时，内置模版正文以 `db/task_templates_seed.json` 的种子原文恢复
（不用反向字符串替换——同一限制可能有过多个措辞版本，反向替换盖不住漏掉的那个）。
`cmd/tplrelax` 早先同时改写种子与库存行，会把宽松正文固化成「标准」而使恢复失效，现已修正：
它只改库存行，档位机制是唯一放宽入口。

### 本地化改造

- **依赖全部本地化**：Go 依赖已收进 `vendor/`，`go build` 不再联网拉取；前端依赖在 `web/node_modules`，
  并带项目内缓存 `web/.npm-cache`，`npm ci --offline` 可直接离线重装。构建与运行全程不需要外部网络。
- **核心 SDK 收编为本地模块**：`norma` 的完整源码（206 个 Go 文件）已复制进 `third_party/norma`，
  模块名改为 `wsartex/norma`，并在 `go.mod` 中以 `replace wsartex/norma => ./third_party/norma` 指向本地。
  全项目 172 个文件的导入路径随之更新，源码中不再存在任何外部仓库地址。
  注意：修改 `third_party/norma` 后需重跑 `go mod vendor` 才会生效。
- **移除全部容器化内容**：删除 Dockerfile、docker-compose、.dockerignore、.env.example，
  以及基于 Docker 的安装脚本与更新脚本。
- **移除联网自动更新**：删除自更新包、`/api/update/*` 接口、设置页「版本与更新」卡片与顶栏更新提示。
  程序不会向任何远程地址检查版本或下载更新。
- **移除 CI 配置**：不再包含 GitHub Actions 工作流。
- **安装路径收敛为一条**：README 只保留「一键启动器」这一种安装方式；原先的「从源码编译单二进制」
  与「构建跨平台 Release 压缩包」两节已删除，仅用于打 Release 包的 `build.sh` 一并移除。
  需要重新构建时，直接重新运行 `start.py`（自动判断哪些步骤需要重做），或参照「更新」一节的命令。
- **跨平台一键启动与退出**：新增 `start.py` 与 `quit.py` 两个入口，macOS / Linux / Windows 通用。
  `start.py` 会识别操作系统、检测外部依赖（Go / Node / npm / PostgreSQL，以及可选的 nmap、ripgrep），
  缺失时让用户选择「退出自行安装」或「自动安装」（按系统分别使用 Homebrew / apt·dnf·pacman / winget·choco·scoop），
  随后准备 PostgreSQL、构建前后端、后台启动服务并自动打开浏览器；已完成的步骤重复运行时自动跳过。
  `quit.py` 结束全部 WSARTEX 相关进程并确认端口释放。前置条件只有一个：本机已装 Python 3.8+。
  原来的 `启动WSARTEX.command`、`停止WSARTEX.command`、`start_wsartex.py`（仅 macOS）已移除。
- **密码重置**：`reset-password.sh` 保留纯本地模式——直接连 PostgreSQL 用 pgcrypto 重置管理员密码，无需重启服务。

### 许可

本项目沿用 ARTEX 的 AGPL 许可体系，明确为 **AGPL-3.0-or-later**，完整条款见根目录 [LICENSE](LICENSE)。

- 2026-10-18：整理标准 LICENSE 正文，新增 [NOTICE.md](NOTICE.md)，补充 ARTEX 来源、WSARTEX 修改说明及第三方版权。
- README 与登录页统一许可证说明，将“仅限学习”等用途限制改为使用建议和依法授权的提示。
- 补充 norma/noa 中 acp-kernel 衍生内容的原始许可文本，保留前端模板与 vendor 中已有的许可证。
