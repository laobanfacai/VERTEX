# AGENT-SETUP — 环境与工具安装 runbook（给自动化 Agent / 运维）

> 面向**自动化 agent 或运维**的可复现安装手册：读完本文即可从零把 WSARTEX（本仓）在一台 Linux
> 主机上装好、构建、部署，并把渗透「军火库」外部工具按钉版清单装齐。
>
> 面向**普通用户**的「双击 `start.py`」一键流程见 [`README.detailed.md`](README.detailed.md#安装)；本文是
> 非交互、逐步、可脚本化的版本，并额外覆盖 `start.py` **不**负责安装的外部工具（penelope、suo5、
> chisel、naabu、ligolo、impacket/nxc 等）。
>
> 约定：`$REPO` = 本仓库根目录；`$DATADIR` = 运行时数据目录（默认 `$REPO/data`，生产部署通常是
> `/opt/wsartex/data`）；`$BASEDIR` = 二进制所在目录（生产为 `/opt/wsartex`）。命令以 Ubuntu 24.04/26.04
> 为例，其它发行版替换包管理器即可。

---

## 0. 一眼总览（最短路径）

```bash
# 1) 基础依赖
sudo apt update && sudo apt install -y git curl build-essential python3 postgresql postgresql-contrib
# 2) Go 1.26.3（见 §2）、Node 20+/npm（见 §3）
# 3) PostgreSQL + pgvector + 库/角色/DSN（见 §4）
# 4) 构建并运行（见 §6）
python3 start.py          # 交互式一键；或按 §6 手动 / §7 交叉编译部署
# 5) 军火库外部工具（start.py 不装）：见 §8，penelope 见 §8.1
# 6) 上线为可用节点的三件套 MCP/Skills/LLM（§1–§8 只是空壳，这三件必做）：见 §9
```

必备依赖：**Go 1.26.3**、**Node.js ≥20 + npm**、**PostgreSQL ≥16（推荐 18）+ pgvector**、**Python 3.8+**
（报告/部分工具用，生产机实测 3.14 可用）。LLM 不是安装期依赖，可在 UI 或 `config.json` 里配。

> ### ⚠ 铁律:二进制热替换 ≠ 全量部署
> 换 `wsartex` 二进制(前端是内嵌的,所以 UI 改动也只换二进制)**只搞定了代码与前端**。下面三样
> **不随二进制走、必须单独落盘/入库**,漏一样生产就是"空壳或半残",且 `/api/health` 照样 `ok` 不会报错:
> 1. **Skills** → `$BASEDIR/skills`(§9.2,最常漏;实测生产曾只有 9/21 个)
> 2. **MCP 注册行 + nuclei 模板 + browser 运行时** → 跑 `mcp/install-mcp.sh`、`playwright install`(§9.1)
> 3. **LLM 配置**(§9.3)、**外部工具 + `packaging/tools-manifest.json`**(§8)
>
> 每次全新部署**或**更新后,照 §11 验收清单逐条打勾;尤其跑一遍 §9.2 的 skills 数量对比。

---

## 1. 操作系统与基础包

```bash
sudo apt update
sudo apt install -y git curl ca-certificates build-essential \
    python3 python3-venv python3-pip \
    postgresql postgresql-contrib \
    ripgrep nmap          # 可选：ripgrep 用于源码审计/检索，nmap 用于扫描
```

- 磁盘：源码 + 前端 `node_modules` + Go 构建缓存 + 数据库，预留 ≥10 GB。
- 内存：前端构建阶段易 OOM，**≥8 GB**；<8 GB 必须按 §6.2 的省内存配方构建，并建议给 PostgreSQL 加
  swap（PG 被 OOM-kill 会导致 wsartex 连不上 5432 反复重启）。

---

## 2. Go 工具链（钉 1.26.3）

`go.mod` 要求 `go 1.26.3`。系统自带的旧版（如 1.23）不行。

```bash
# 持久安装到固定目录（生产机放 /opt/wsartex/go；构建沙箱放 $REPO/../goroot）
GOVER=1.26.3
curl -fsSLo /tmp/go.tgz https://go.dev/dl/go${GOVER}.linux-amd64.tar.gz
sudo rm -rf /opt/go && sudo tar -C /opt -xzf /tmp/go.tgz && sudo mv /opt/go /opt/goroot
export GOROOT=/opt/goroot
export PATH=$GOROOT/bin:$PATH
export GOFLAGS=-mod=mod          # 本仓带 vendor/，但构建按 mod 模式更稳
export GOTOOLCHAIN=local         # 禁止 go 自动下载别的工具链版本
export GOCACHE=$HOME/.cache/go-build GOPATH=$HOME/go
go version   # 应为 go1.26.3 linux/amd64
```

> ARM64 构建机交叉编译 linux/amd64 产物见 §7。

---

## 3. Node.js 与 npm

```bash
# Node ≥ 20（示例用 NodeSource；也可用 nvm）
curl -fsSL https://deb.nodesource.com/setup_20.x | sudo -E bash -
sudo apt install -y nodejs
node -v && npm -v
cd $REPO/web && npm ci   # 首次安装前端依赖（web/node_modules 不随仓库分发）
```

---

## 4. PostgreSQL + pgvector

```bash
sudo apt install -y postgresql postgresql-contrib
# pgvector：Ubuntu 可用 postgresql-<主版本>-pgvector，或从源码编译
sudo apt install -y postgresql-18-pgvector || {
  sudo apt install -y postgresql-server-dev-18 make gcc
  git clone --depth1 https://github.com/pgvector/pgvector /tmp/pgvector
  make -C /tmp/pgvector && sudo make -C /tmp/pgvector install
}
# 建角色 + 库（随机密码）
PGPW=$(openssl rand -hex 16)
sudo -u postgres psql -c "CREATE ROLE wsartex LOGIN PASSWORD '$PGPW';"
sudo -u postgres psql -c "CREATE DATABASE wsartex OWNER wsartex;"
sudo -u postgres psql -d wsartex -c "CREATE EXTENSION IF NOT EXISTS vector;"
# 写 DSN（生产机惯例：/opt/wsartex/.pg-env，被 systemd EnvironmentFile 读取）
echo "WSARTEX_PG_DSN=postgres://wsartex:$PGPW@127.0.0.1:5432/wsartex?sslmode=disable" | sudo tee $BASEDIR/.pg-env
```

- 库表（含 `sessions` / `tunnels` / `pending_scope` 等）由程序启动时自建（`schema.sql` 自 Exec），无需手工 migrate。
- 排障：`systemctl is-active postgresql@18-main`；被 OOM 杀后 `sudo pg_ctlcluster 18 main start`。

---

## 5. 环境变量参考（全集）

`config.BaseDir()` = 二进制所在目录；清单/配置相对它解析。下表为代码实际读取的变量（`os.Getenv`）。

| 变量 | 作用 | 默认 / 说明 |
|---|---|---|
| `WSARTEX_PG_DSN` | PostgreSQL DSN | 必填（见 §4）；也可在 `config.json` |
| `WSARTEX_CONFIG` | `config.json` 路径 | `$BASEDIR/config.json` |
| `WSARTEX_SKILL_DIR` | Skills 目录 | `$BASEDIR/skills` |
| `WSARTEX_LLM_PROVIDER` / `WSARTEX_LLM_MODEL` / `WSARTEX_LLM_BASE_URL` | LLM 配置覆盖 | 也可在 UI/`config.json`；探索必需 |
| `WSARTEX_LLM_PROXY` / `WSARTEX_LLM_STREAM` | LLM 走代理 / 流式 | 可选 |
| `WSARTEX_BTW_MAX_OUTPUT_TOKENS` | 单次输出 token 上限 | 可选 |
| `WSARTEX_REVIEW_LIVE_CONFIG` | 配置审阅实时化 | 可选 |
| **反弹 / 内网栈** | | |
| `WSARTEX_PENELOPE_PATH` | penelope.py 路径 | 缺省 `$DATADIR/tools/penelope.py`（见 §8.1） |
| `WSARTEX_PENELOPE_PYTHON` | 跑 penelope 的解释器 | 缺省 `python3` |
| `WSARTEX_CALLBACK_ADDR` / `WSARTEX_CALLBACK_HOST` | 反弹/隧道回连地址 | 公网可达地址，reverse/tunnel 用 |
| `WSARTEX_TUNNEL_PORT_RANGE` | 隧道/监听端口段 | 如 `31000-31100` |
| `WSARTEX_CHISEL_PATH` / `WSARTEX_SUO5_PATH` / `WSARTEX_SUO5_PAYLOADS_DIR` | 隧道工具路径覆盖 | 缺省 `$DATADIR/tools/<name>` |
| **反测绘门控** | | |
| `WSARTEX_GATE` | 开启伪装门控（未过门控返回假 nginx 页） | 默认关 |
| `WSARTEX_GATE_PATH` / `WSARTEX_GATE_TOKEN` / `WSARTEX_GATE_TTL_HOURS` | 门控入口路径 / HMAC token / 放行时限 | 配合 `WSARTEX_GATE` |
| **工具清单** | | |
| `WSARTEX_TOOLS_MANIFEST` | 钉版清单路径 | 缺省 `$BASEDIR/packaging/tools-manifest.json`（见 §8） |
| **漏洞情报（可选）** | | |
| `NVD_API_KEY` / `GITHUB_TOKEN` | 改善 NVD / 公开 PoC 元数据抓取 | 可选 |

> 另有少量上游遗留名 `ARTEX_WEBSHELL_DIR` / `ARTEX_WEBSHELL_PAYLOAD_DIR` / `ARTEX_PLATFORM_PROXY` 仍被兼容读取。

---

## 6. 构建与运行

### 6.1 一键（交互式）
```bash
cd $REPO && python3 start.py   # 检测依赖 → 构建前后端 → 起 PG → 后台启动 → 开浏览器
python3 quit.py                # 停止
```

### 6.2 手动构建（可脚本化；含省内存配方）

**前端**（嵌入生产二进制的必须 `NEXT_PUBLIC_MOCK=0`）：
```bash
cd $REPO/web
rm -rf out .next
NEXT_PUBLIC_MOCK=0 NEXT_EXPORT=1 SKIP_TS_CHECK=1 NO_REACT_COMPILER=1 \
  NEXT_TELEMETRY_DISABLED=1 NODE_OPTIONS="--max-old-space-size=1280 --max-semi-space-size=2" \
  npx next build
# 关键：--max-semi-space-size=2 压 young-gen RSS，是 <8G 机器不 OOM 的要害
test -d out || { echo "前端构建失败"; exit 1; }
rm -rf $REPO/server/webui/dist && mkdir -p $REPO/server/webui/dist && cp -r out/* $REPO/server/webui/dist/
grep -rl '__mock\|mockHandler' $REPO/server/webui/dist && { echo "混入 mock，禁止部署"; exit 1; } || true
```

**后端（内嵌前端的单二进制）**：
```bash
cd $REPO
SHA=$(git rev-parse --short HEAD)
CGO_ENABLED=0 go build -tags embedui -ldflags "-s -w -X main.version=vertex-$SHA" -o /tmp/wsartex ./cmd/wsartex
# 铁律：
#  - 目标必须是 ./cmd/wsartex（package main，有 var version），绝不是 ./server（库包→非 ELF 占位）
#  - 必带 -tags embedui，否则全 UI 404（health 仍 ok，极易误判）
#  - -X main.version=vertex-<sha>，否则 health 显 dev
# 校验：
file /tmp/wsartex   # 应为 ELF 64-bit x86-64
grep -ac 'DOCTYPE html' /tmp/wsartex   # >0 说明前端已嵌
```

运行（开发）：`WSARTEX_PG_DSN=... /tmp/wsartex -addr 127.0.0.1:18787`，`curl 127.0.0.1:18787/api/health`。

---

## 7. 交叉编译 + 部署到远端（linux/amd64）

构建机为 arm64（如沙箱）时，产物必须交叉编译为 linux/amd64：
```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags embedui \
  -ldflags "-s -w -X main.version=vertex-$SHA" -o /tmp/wsartex ./cmd/wsartex
python3 -c "d=open('/tmp/wsartex','rb').read(20); assert d[:4]==b'\x7fELF' and hex(d[18])=='0x3e', 'not linux/amd64 ELF'"
```

部署（systemd；`ExecStart` 的 drop-in override 里加 `-addr 127.0.0.1:18787`）：
```bash
# 备份→上传→置可执行→替换→重启→验证
ssh root@HOST 'cp -p /opt/wsartex/wsartex /opt/wsartex/wsartex.bak-'"$SHA"'-'"$(date +%Y%m%d-%H%M%S)"
scp /tmp/wsartex root@HOST:/opt/wsartex/wsartex.new
ssh root@HOST 'cd /opt/wsartex && chmod 0755 wsartex.new && mv wsartex.new wsartex && systemctl restart wsartex'
# 上传后必须 chmod 0755，否则 203/EXEC 死循环
ssh root@HOST 'sleep 20; systemctl is-active wsartex; curl -s 127.0.0.1:18787/api/health'
```
验证：`/api/health` 的 `version` 对得上；`/function/intranet/`、`/function/tasks/` 返回 200；authed API
（`/api/tasks` 等）返回 401（走真实鉴权而非 mock）。回滚：`cp -p` 对应 `wsartex.bak-*` → `wsartex` → `systemctl restart`。

---

## 8. 军火库外部工具（钉版清单）

清单：[`packaging/tools-manifest.json`](packaging/tools-manifest.json)。运行时在
`$BASEDIR/packaging/tools-manifest.json`（或 `WSARTEX_TOOLS_MANIFEST`）读取；
`server/toolscheck.go` 在启动时对**存在**且**钉了非空 sha256**的工具做完整性校验。

- `path` 相对 `$DATADIR`（例：`tools/penelope.py` → `$DATADIR/tools/penelope.py`）。
- `env` 为可选的路径覆盖环境变量（env 优先于默认路径）。
- `sha256` 空串 = 未钉（不校验）；**哈希不匹配只警告不阻断**（允许自编译/换版）。
- 清单文件缺失 = 开发态，自检整体静默跳过（生产要让自检生效，需把清单放到 `$BASEDIR/packaging/`）。
- **换版本时同步更新清单 sha256**（见 §8.1 示例），否则启动日志会刷告警。
- `impacket` / `nxc` / `pypykatz` 是 Python venv 工具：部署时在 `$DATADIR/tools/` 建符号链接指向 venv 入口
  （如 `tools/nxc -> ../postx-venv/bin/nxc`），`impacket` 条目链到 venv bin 目录（目录条目只查存在性）。

通用安装式（以隧道/扫描类单文件二进制为例）：
```bash
mkdir -p $DATADIR/tools
# 从各上游 release 下载 linux/amd64 二进制，放到 $DATADIR/tools/<name>，chmod +x
install -m0755 <下载的二进制> $DATADIR/tools/<name>
# 重算并回填清单 sha256（保持钉版自检可用）
python3 - <<PY
import json,hashlib
m="$BASEDIR/packaging/tools-manifest.json"; d=json.load(open(m))
for t in d["tools"]:
    if t["name"]=="<name>": t["sha256"]=hashlib.sha256(open("$DATADIR/tools/<name>","rb").read()).hexdigest()
json.dump(d,open(m,"w"),ensure_ascii=False,indent=2); open(m,"a").write("\n")
PY
```
各工具上游（见清单 `purpose`）：suo5、chisel、gogo、naabu/httpx/katana（projectdiscovery）、fscan、
ligolo-agent/ligolo-proxy、peass、mimikatz、laZagne、impacket/nxc/pypykatz（venv）。按需安装，缺失不阻断启动。

### 8.1 penelope（受管反弹 shell handler）— 必读

penelope 是 `reverse_*` 工具的受管子进程。本仓**已随附打过补丁的** `penelope.py`，直接拷贝即可：

```bash
mkdir -p $DATADIR/tools $DATADIR/reverse
install -m0644 $REPO/packaging/tools/penelope.py $DATADIR/tools/penelope.py   # 0644 即可，世界可读
# 服务以非 root 用户（如 wsartex）运行时，确保 tools/ reverse/ 该用户可写、penelope.py 可读：
chown <svc_user>:<svc_user> $DATADIR/tools $DATADIR/reverse
# 验证（prod python3 任意 3.8+，实测 3.14 可用；纯 stdlib，无需 pip）
python3 -m py_compile $DATADIR/tools/penelope.py && echo OK
python3 $DATADIR/tools/penelope.py --help | grep -q -- --mcp && echo "MCP ready"
```

要点：
- 路径解析：`WSARTEX_PENELOPE_PATH` > `$DATADIR/tools/penelope.py`；解释器：`WSARTEX_PENELOPE_PYTHON` > `python3`。
- **headless 补丁**：上游在 `--mcp` 的反弹监听分支恒进交互菜单（`tty.setraw(sys.stdin)`），在无 TTY 的
  受管环境（systemd，stdin=/dev/null）会崩。本仓补丁在 `if not sys.stdin.isatty():` 时跳过交互菜单、
  改阻塞，让 MCP 守护线程常驻。详见 [`packaging/tools/UPSTREAM-NOTICE.md`](packaging/tools/UPSTREAM-NOTICE.md)。
- `HOME`：penelope 把状态写到 `~/.penelope`。确保服务用户的 `HOME`（systemd 一般自动设为该用户的家目录，
  如 `/opt/wsartex`）可写；否则会 `PermissionError`。
- penelope 的工作目录 `reverse/` 日志与会话落盘在 `$DATADIR/reverse`、`~/.penelope`。
- **换版本/改补丁后**，用下式重算 sha256 回填清单（否则启动自检告警）：
  ```bash
  python3 - <<PY
  import json,hashlib
  m="$BASEDIR/packaging/tools-manifest.json"; d=json.load(open(m))
  for t in d["tools"]:
      if t["name"]=="penelope": t["sha256"]=hashlib.sha256(open("$DATADIR/tools/penelope.py","rb").read()).hexdigest()
  json.dump(d,open(m,"w"),ensure_ascii=False,indent=2); open(m,"a").write("\n")
  PY
  ```
- 冒烟自测（全绑 127.0.0.1，勿暴露公网）：以服务用户起 `penelope.py --mcp --mcp-host 127.0.0.1
  --mcp-port <p1> --mcp-token <t> -p <p2> -i 127.0.0.1 -C </dev/null`，确认进程常驻、`tools/list` 返回工具、
  向 `127.0.0.1:<p2>` 投一个反弹后 `list_sessions` 能看到会话；验证完清理进程/端口/`~/.penelope`。

---

## 9. 上线为「可用节点」三件套（MCP / Skills / LLM）— 必做

> §1–§8 装完只能让 `/api/health` 返 `ok` 和 Web UI 出得来，**但那只是个空壳**：没有下面三件，
> agent 无法探索、无法调工具、任务跑不起来。**全新部署一台可用节点，这三件必做**（一次踩过的坑：
> 新机只做到 §8 就以为完工，实际 bin 空、无 nuclei-templates/mcp-runtime、skills 未落地、LLM 没配，
> 任务全部空转）。

### 9.1 MCP 服务 / Agent 运行时

内置 MCP 画像（Nuclei / Subfinder / WebPath / OOB / Webshell）由 `mcp/install-mcp.sh` 安装并注册到
Postgres——**MCP 注册行存在库里，全新空库不会自带，必须跑装脚本**（详见 [`mcp/README.md`](mcp/README.md)）：

```bash
sudo -i; cd $BASEDIR
read -rsp 'WSARTEX PostgreSQL DSN: ' WSARTEX_PG_DSN; echo; export WSARTEX_PG_DSN
bash ./mcp/install-mcp.sh --run-user wsartex --oob-public-url 'http://YOUR_PUBLIC_HOST:18889'
unset WSARTEX_PG_DSN
systemctl restart wsartex        # 重启后启动期 MCP discovery 刷新工具缓存并逐个做 tools/list 健康检查
```

- 装脚本会装 Nuclei/Subfinder 二进制 + **nuclei 模板库**、注册 4 个 MCP 端点、建 `wsartex-oob-marker.service`，
  并把可见性授予 `auto`/`pentest`/`worker` 三类 agent。放行入站 TCP/18889(HTTP marker) 与 TCP/18890(TCP marker)。
- **browser MCP**（`npx @playwright/mcp --headless`）另需运行时依赖，全新机常缺：
  - **Node ≥ v22**（§3 的 v20 能构建前端，但 `@playwright/mcp` 要 v22+；实测 v18 直接不行）。
  - `npm i -g @playwright/mcp`，再 `npx playwright install chromium` 下浏览器。
  - **chromium 系统库**：新机常缺 `libatk-1.0.so.0` 等，跑 `npx playwright install-deps chromium`（apt 装齐），
    否则 `chromium.launch` 报 `error loading shared libraries`。
  - 以**服务用户**（如 `wsartex`）验证一次 `chromium.launch` 能起，缓存落在该用户 `~/.cache/ms-playwright`。
- ScopeSentry 为 http 传输、默认 `enabled=false`：**需要上游给 URL+token 才开**，否则保持关闭（不影响其余 MCP）。
- 验收：System → MCP 页每个 enabled server 显示最近一次连接检查成功、工具数 > 0；journal 无 MCP 连接报错。

### 9.2 Skills（技能库落地）— ⚠ 最容易漏、漏了生产就"没有 SKILL"

> **血的教训（2026-12-16 实测）**：生产机 skills 目录会悄悄和仓库 **drift**，而程序不会报错——
> `/api/health` 照样 `ok`、UI 照常出得来、任务也能建，只是 agent 探索时**无技能可用 / 技能不全**，
> 发现数和质量断崖。实测当时 `38.49.219.201` 只有 **9/21** 个 skill，`64.235.39.49` 有 **20/21**（缺
> `phpmanager-remote-mcp`）。**把"仓库 skills 全量落到运行时目录"当成每次部署/更新的必查项。**

**为什么会漏**:
- 交叉编译（§7）**只产二进制、不含 skills 树**;前端是内嵌的,skills **不是**。
- 前端热修的二进制热替换（`deploy_ui.py` / `deploy_detaillight.py` / §7 的 `scp wsartex.new`）
  **只换可执行文件,完全不碰 `$BASEDIR/skills`**。所以"二进制换上去了"≠"skills 到位了"。
- `start.py` 更新（§6.1）保留旧 `./skills`,**不会把仓库新增的 skill 补进去**(见 §「手动更新」说明"升级只换程序、`./skills` 保留")——新增/改名的 skill 必须手动同步。

**运行时目录**:`$BASEDIR/skills`(可用 `WSARTEX_SKILL_DIR` 覆盖,见 §5),属主=服务用户(`wsartex`)。

**同步命令(仓库 → 生产,每次部署后都跑一遍)**:
```bash
# $REPO/skills/ 为权威来源(git 跟踪)。--delete 让生产与仓库完全一致(会删掉生产上仓库没有的)。
# 首次拿不准时先不加 --delete,确认 diff 后再加。
rsync -a --delete $REPO/skills/ root@HOST:$BASEDIR/skills/
ssh root@HOST 'chown -R wsartex:wsartex '"$BASEDIR"'/skills'
systemctl restart wsartex   # skillDir 在启动时加载;同步后必须重启才生效
```

**校验(生产 skill 数 == 仓库 skill 数,且逐个对得上)**:
```bash
# 仓库期望集(当前 21 个):
#   ad-and-internal-identity api-recon artex-auth-rce authz-token-abuse credential-and-pivot-ops
#   deser-and-parser-chains internal-network-pentest iot-protocols modern-web-surface mqtt-iov
#   payload-quick-ref phpmanager-remote-mcp playwright-cli race-and-business-logic
#   recon-and-content-discovery report-generation satcom-recon scopesentry src-hunter-mcp
#   ssrf-and-server-side-chains web-injection-playbook
EXPECT=$(ls $REPO/skills | sort)
ACTUAL=$(ssh root@HOST 'ls '"$BASEDIR"'/skills' | sort)
diff <(echo "$EXPECT") <(echo "$ACTUAL") && echo "SKILLS OK" || echo "SKILLS DRIFT ↑(左=仓库缺/右=生产缺)"
# 每个 skill 目录至少要有 SKILL.md:
ssh root@HOST 'for d in '"$BASEDIR"'/skills/*/; do test -f "$d/SKILL.md" || echo "缺 SKILL.md: $d"; done'
```

- `src-hunter-mcp` Skill 靠 MCP 精确名 `Nuclei`/`Subfinder`/`WebPath`/`OOB` 解锁,故须先完成 §9.1。
- `phpmanager-remote-mcp` 路由到外部 webshell MCP(见 §「外部 MCP」),需配套 `mcp_servers` 里 `phpmanager-remote` 行存在并 enabled。
- 同理 **`$BASEDIR/packaging/tools-manifest.json`**(§8)在部分生产机上也缺失(如 64),导致工具钉版自检静默跳过;要让自检生效需把 `packaging/` 一并同步过去。

### 9.3 LLM 配置

LLM 不是**安装期**依赖，但**是上线前必配项**——不配 agent 无法探索。三种方式任一：

- `config.json` 填 `llm`（provider/model/base_url/key）；或
- 环境变量 `WSARTEX_LLM_PROVIDER` / `WSARTEX_LLM_MODEL` / `WSARTEX_LLM_BASE_URL`（+ key，按 provider）；或
- 启动后在 Web UI System → 模型设置里配并实测连通。

key 只落服务端，勿暴露浏览器。网关地址给错/被禁会返回 `disabled`/`mistyped`，上线前务必实发一条验证连通。

---

## 10. 代理栈（可选）

生产另可跑独立代理栈（mihomo 已内嵌进 wsartex；额外的 3X-UI / 多出口 VLESS-Reality / Clash 订阅为可选）。
不属 WSARTEX 启动必需，细节见仓库内运维记录，不在本 runbook 范围。

---

## 11. 验收清单

- [ ] `go version` = 1.26.3；`node -v` ≥ 20（browser MCP 需 ≥ v22）；`psql` 可连 `wsartex` 库且 `vector` 扩展在。
- [ ] 后端 `./cmd/wsartex` + `-tags embedui` 构建出 ELF，`version=vertex-<sha>`，前端已嵌。
- [ ] `/api/health` 版本正确；`/function/intranet/`、`/function/tasks/` = 200；authed API = 401。
- [ ] `$BASEDIR/packaging/tools-manifest.json` 就位；启动日志 `[tools] 清单自检` 中 penelope 为「sha256 一致」。
- [ ] penelope 冒烟通过（headless 常驻 + MCP + 反弹会话）。
- [ ] **(§9.1)** `mcp/install-mcp.sh` 已跑；System → MCP 各 enabled server 连接检查成功、工具数 > 0；browser MCP 可 `chromium.launch`。
- [ ] **(§9.2)** `$BASEDIR/skills` 已落地且属主为服务用户；**生产 skill 目录数 == 仓库数(当前 21)**，`diff` 无差异；每个目录含 `SKILL.md`；src-hunter 能解锁对应 MCP。(热替换二进制后**必查**,它不碰 skills。)
- [ ] **(§9.3)** LLM 已配并实测连通（非 `disabled`/`mistyped`）；agent 能发起探索。

---

## 12. 性能与运维基线（必读 → [OPS-PERFORMANCE.md](OPS-PERFORMANCE.md)）

“变慢 / 打开慢 / 优化”类工作，先读 **[OPS-PERFORMANCE.md](OPS-PERFORMANCE.md)**，按其中规范处理，不要凭感觉加机器/加内存。要点：

- **前端是内嵌的**：改 UI 必须重建二进制（`-tags embedui`，见 §6/§7），`deploy_ui.py` 走“备份→上传→替换→重启→健康检查→失败回滚”。
- **PostgreSQL 调优基线**（本库 wsartex 专用，可独立重启）：`shared_buffers`≈内存 25%、`effective_cache_size`≈60~70%、`work_mem` 适中、`jit=off`。`shared_buffers` 改动需重启；`ALTER SYSTEM` 勿放进单个 `-c`。
- **慢查询**：先 `EXPLAIN (ANALYZE, BUFFERS)` 定位，再决定索引类型（时间范围/低选择性用 **BRIN**，等值用 B-tree，线上 `CREATE INDEX CONCURRENTLY`）。聚合行数大的，用**应用层缓存**或**汇总表**，索引解决不了。
- **热点只读聚合接口**：加短 TTL 进程内缓存（范例 `server/commands.go` 的 `pgUsageStats`）。
- **Redis**：单机单进程**暂不启用**（进程内缓存更优）；仅当横向扩展为多副本时再接，接入骨架见文档 §5。
- **nginx**：`/_next/static` 已设 1 年 `immutable`，HTML 保持 `no-cache`（发版即时生效）。
- 回滚点与变更台账见文档 §7/§8。
