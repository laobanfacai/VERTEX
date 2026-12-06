# 合并说明：`codex/feature/subsystem-panels`

面向接手合并的 agent / 同事。本分支新增 6 个子系统并重做了「破甲」语义，
共 17 个提交、99 个文件、+9958 / -282。

## 快速判断

| 项 | 值 |
| --- | --- |
| 分支 | `codex/feature/subsystem-panels` |
| 基线 | `origin/main` @ `cd9dc32` |
| 关系 | **ahead 17 / behind 0** — 与 `main` 无分叉，可直接快进 |
| 合并方式 | `git merge --no-ff origin/codex/feature/subsystem-panels`（保留合并点，便于回溯） |
| 冲突风险 | 低。`main` 未动过，以下 4 个热点文件若被其它分支同时改过需人工确认 |

## 提交顺序（合并冲突时按此顺序理解上下文）

    c5514e7  feat(scope)  覆盖度视图补齐范围明细(含企业范围展开)
    3e4b216  feat(kb)      知识库极性/维度/核验状态 + 整理 agent + 多维筛选检索
    8b24310  feat(skill)   Skill 运行前预查(按意图点名可见 skill)
    2ec194f  feat(armor)   破甲预设层(方法论风格切换,与破甲档位正交)
    13d7f3f  feat(armor)   破甲重做为分档限制放宽 - 破限制而非换语气
    e4d2412  feat(gate)    伪装门控加固(epoch cookie / 并发安全 / 状态面板 / 轮换)
    662670f  feat(stage)   受管暂存(投递 / 暂存 / 过期统计)
    30a7db0  feat(tunnel)  隧道从 UI 创建(与 agent 工具共用同一部署实现)
    6d6702a  feat(presets) 快速启动栏 8 个预设绑定详细作业书模版
    73121fd  chore(app)    子系统装配 —— 路由表 / 前端类型 / API 客户端 / 设置页
    9a533b5  chore         ignore local dev helper scripts and run logs
    9e64b16  chore         drop stray commit message file
    2f4c92f  fix(tplrelax) 停止改写种子 JSON —— 种子是标准档的权威定义
    f118477  chore         忽略本机构建产物与一次性历史拆分脚本
    ce9ac05  style         gofmt 注释缩进

> `6ec242c` 曾把这 9 个特性混成一个提交，已在 `2f4c92f` 之前拆开。
> 原始混合提交保留在 tag `backup/pre-split-6ec242c`，可用于对照。

## 冲突热点（仅这 4 个文件被多个特性提交改过）

| 文件 | 冲突来源 | 处理建议 |
| --- | --- | --- |
| `server/server.go` | 路由注册 + settings 读写 | 全部保留即可（各特性挂的是不同端点）；若与其它分支冲突，按端点路径逐段合，别整块取舍 |
| `web/src/lib/api.ts` | 各子系统的 API 客户端声明 | 同上，按子系统分段合并 |
| `web/src/lib/types.ts` | 各子系统的 TS 类型 | 同上，按类型块合并 |
| `.gitignore` | 本地构建产物 / 辅助脚本 | 两边都保留即可 |

## 合并后必须做的验证

    $env:PATH = "C:\Program Files\Go\bin;C:\Program Files\PostgreSQL\16\bin;" + $env:PATH
    $env:GOFLAGS="-mod=vendor"; $env:GOPROXY="off"; $env:GOTOOLCHAIN="local"

    # 1) 测试库必须重建 —— 残留行会导致 llm_profiles_name_key 唯一键冲突
    $env:PGPASSWORD="wsartex_local_dev"
    psql -h 127.0.0.1 -U wsartex -d postgres -c "DROP DATABASE IF EXISTS wsartex_test;"
    psql -h 127.0.0.1 -U wsartex -d postgres -c "CREATE DATABASE wsartex_test;"
    $env:WSARTEX_PG_DSN="postgres://wsartex:wsartex_local_dev@127.0.0.1:5432/wsartex_test?sslmode=disable"
    go run ./cmd/dbtestinit -password "testpassword"

    # 2) 后端
    go build ./...
    go test ./... -count=1 -p 1     # 22 个包，全绿为通过

    # 3) 前端
    cd web; npx tsc --noEmit
    $env:NEXT_EXPORT="1"; npx next build

> **踩坑提醒**：`go test ./...` 必须**先重建测试库**。直接跑、或先跑部分包再跑全量，
> 都会因共享测试库的残留行报唯一键冲突（`llm_profiles_name_key`）与
> `in-CIDR ip company_id` 归属错乱 —— 那是测试环境残留，不是代码缺陷。

## 数据库迁移

本分支的 schema 变更都是**向后兼容的增量**：

- `db/schema.sql` 追加 `knowledge_docs` 的 5 个维度列（`component` / `language` / `tags` / `action` / `asset`）
  与 2 个索引，均为 `ADD COLUMN IF NOT EXISTS` / `CREATE INDEX IF NOT EXISTS`。
- `db/aux_tables.go` 新增按需创建的表名清单，让「工厂重置」能识别这些表。

应用启动时自动应用，无需手工迁移。**注意**：`INSERT ... ON CONFLICT DO NOTHING` 的播种语义意味着
内置模版（`task_templates`）只在首次播种时写入；升级已有部署不会覆盖你改过的模版正文。

## 功能开关（默认状态）

新子系统**默认关闭或不影响既有行为**，合并后不会改变现有工作流：

| 开关 | 默认 | 说明 |
| --- | --- | --- |
| 破甲档位 `armor_tier_active` | `standard` | 什么都不放宽。`relaxed` / `open` / `full` 需手动在设置页选择 |
| 破甲预设 `armor_preset_active` | `standard` | 只调方法论风格 |
| 知识库预查 `knowledge_preflight_enabled` | 关 | worker 开跑前按意图检索知识库 |
| Skill 预查 `skill_preflight_enabled` | 关 | worker 开跑前点名可见 skill |
| 流量捕获 / Agent 自动绑定 | 关 | 沿用既有默认 |

## 需要特别留意的两处语义

**1.「破甲」= 破限制，不是破硬边界。**

档位只放宽**平台施加的限制**（取数预算、人工审批、操作约束、内网横向预算、蜜罐单信号降级、工具可见性）。
写侧红线（删除 / 清空 / 覆盖业务数据、写入型注入自动化、真实资金执行、DoS）、内置 deny 拦截规则、
任务范围控制、门控隐匿**任何档位都照常生效**。这是平台红线「未写库」。

**2. 种子 JSON 是「标准档」的权威定义。**

`db/task_templates_seed.json` 定义了标准档的模版正文，档位切回 `standard` 时用它恢复。
**不要用 `cmd/tplrelax` 改写种子** —— 它早先会这么做，会把宽松正文固化成「标准」而使恢复失效
（`2f4c92f` 已修，并有 `db.TestSeedFileNeverRewrittenByTool` 钉住）。需要放宽档位时切档位，不要动种子。

## 本地运行

- 门控入口：`<host>:8787/g-<token>`（口令 = 路径去掉 `g-` 前缀；默认配置下两者同源）
- 未过门控的请求返回逐字节固定的假 nginx 欢迎页 —— **这是隐匿设计，不是故障**
- 后台：`admin` / `Vertex@2026`（本地开发默认口令，上线前请改）
- 控制台：`/function/tasks`；设置页：`/system/settings`

## 回退

    # 合并出问题时
    git revert -m 1 <merge-commit>        # 保留历史，生成一个反向提交
    # 或
    git reset --hard <merge-commit>^      # 未推送时使用

原混合提交 tag `backup/pre-split-6ec242c` 提供逐文件对照，
必要时可用 `git diff backup/pre-split-6ec242c <commit>` 定位某一特性的原始改动。
