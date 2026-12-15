# 性能与运维基线（Performance & Ops Baseline）

> 给**后期 Agent / 运维**的权威文档：进入本仓库做任何“变慢了 / 打开慢 / 优化”类工作，先读本文件，按这里的规范处理，不要凭感觉加机器或加内存掩盖问题。
> 适用拓扑：**单机、Go 单体后端（内嵌 Next.js 前端）+ 专用 PostgreSQL**，每台机器 `wsartex` 为单进程。前端是 `//go:embed`（改前端必须重建二进制，见 §A）。

---

## 1. 已应用的线上基线（2026-12-15 起，38.49.219.201 已生效）

四类问题 + 对应修复，全部有备份/回滚（见 §6）：

| 层 | 问题 | 修复 |
|---|---|---|
| nginx | `/_next/static` 只缓存 60s → 每次打开几乎重下 ~2MB JS，Cloudflare 按 DYNAMIC 不缓存 | `/_next/static` 改 `Cache-Control: public, max-age=31536000, immutable` + gzip（文件名带内容哈希，永不冲突）。**HTML 保持 `no-cache`**，保证发版即时生效 |
| PostgreSQL | 出厂 `shared_buffers=128MB`（库 26GB）→ 查询基本走冷磁盘 | 见 §2 的调优基线 |
| 索引/查询 | `llm_usage`(237 万行) 时间范围聚合全表扫 | `llm_usage(ts)` 加 **BRIN** 索引；`ANALYZE` 热表 |
| 应用层 | 顶部 `HeaderStats` 每次打开 + 每 30s 拉 `/api/tokens/usage?days=365`，对整条 ledger 全表聚合两次(~1.7s) | `pgUsageStats` 加 **60s 进程内 TTL 缓存**（见 §4 模式） |

---

## 2. PostgreSQL 调优基线

本库为 **wsartex 专用**（magpie 等用各自的库），可独立重启。按机器内存设置（下为 32GB 机的取值）：

```sql
ALTER SYSTEM SET shared_buffers       = '8GB';   -- ≈ 内存 25%
ALTER SYSTEM SET effective_cache_size = '20GB';  -- ≈ 内存 60~70%（仅规划器提示，不占内存）
ALTER SYSTEM SET work_mem             = '48MB';  -- 单排序/哈希节点上限，注意并发×节点数
ALTER SYSTEM SET maintenance_work_mem = '1GB';
ALTER SYSTEM SET random_page_cost     = '1.1';   -- SSD
ALTER SYSTEM SET effective_io_concurrency = '200';
ALTER SYSTEM SET jit                  = 'off';   -- OLTP/仪表盘为主，JIT 预热得不偿失
```

注意事项：
- `shared_buffers` 改动**需重启** `postgresql@<ver>-main`；其余 reload 即可。重启前确认连接池空闲、无进行中关键探索。
- `ALTER SYSTEM` 不能放进事务块：用 `psql -f 文件` 或多个 `-c`，不要把多条拼进一个 `-c`。
- 以 `postgres` 超级用户执行（应用角色 `wsartex` 无权）：`sudo -u postgres psql -f tune.sql`。

---

## 3. 索引与慢查询规范（Agent 必读）

发现某表 `seq_scan` 高（`pg_stat_user_tables` 里 `seq_tup_read` 很大）时，按序处理，**不要盲目加索引**：

1. 用 `EXPLAIN (ANALYZE, BUFFERS)` 跑真实查询，确认是否 Seq Scan、读了多少行/缓冲。
2. 到源码（`db/*.go`）找该表的热点查询，看 `WHERE` / `ORDER BY` 的列。
3. 选择索引类型：
   - **等值/高选择性** → B-tree（如 `task_id`、`exploration_id`，多数已有）。
   - **时间范围、追加写、低选择性（命中占比大）** → **BRIN**（极小，跳过旧块）。B-tree 对“命中 30%+”的范围查询往往没用甚至更慢。
   - 注意 `COALESCE(col,'')=$1` 这类写法会**让普通列索引失效**，需表达式索引或改写。
4. 线上加索引一律 `CREATE INDEX CONCURRENTLY`（不锁表）；删除用 `DROP INDEX CONCURRENTLY`。
5. 聚合行数本身就大的查询（如 `llm_usage` 7 天 ~80 万行），索引解决不了 CPU 聚合成本 → 用**应用层缓存（§4）**或**汇总表（§5）**，不要指望加内存。

---

## 4. 应用层缓存模式（热点只读聚合接口）

判定：**只读 + 全局（与用户/任务无关）+ 结果变化慢 + 被高频轮询** 的聚合接口，就加短 TTL 进程内缓存。
线上范例 `server/commands.go` 的 `pgUsageStats`（键为 `days`，TTL 60s，带 `X-Cache: hit/miss`）：

```go
type usageStatsEntry struct { at time.Time; body []byte }
var (
    usageStatsMu    sync.Mutex
    usageStatsCache = map[int]usageStatsEntry{}
)
const usageStatsTTL = 60 * time.Second
// 命中则直接写缓存的 JSON body；未命中则聚合→json.Marshal→存入→返回。
```

规范：
- 只缓存**全局**结果；按用户/任务区分的结果不要放全局缓存（或把区分键纳入 cache key）。
- TTL 取“可接受的滞后”——累计型指标 60s 无感；实时性强的别缓存。
- 缓存的是“昂贵且重复”的计算，不是所有接口。

---

## 5. 关于 Redis（结论 + 接入方法）

**结论：当前不启用 Redis。** 在“单机单进程”拓扑下，进程内缓存**严格优于** Redis：

- 进程内：零网络跳、无额外服务、命中即内存读；单进程内天然 100% 共享。
- Redis：每次读多一跳、要多运维一个服务与一个依赖；**好处只有**“多副本共享缓存 / 跨进程 / 重启后仍命中”。
- wsartex 每机**一个进程**，且两台机（hack / hack2）各自独立库、数据不同 → 跨机共享也无意义。
- 因此现在接 Redis 只会**更慢**、徒增运维面。

**何时该上 Redis**：当 `wsartex` 开始**横向扩展为多副本**（同一库、负载均衡）时。那时把 §4 的进程内缓存换成 Redis 后端即可。接入骨架（届时再 `go get github.com/redis/go-redis/v9` 并 vendor）：

```go
// 用环境变量 WSARTEX_REDIS_URL 开关；未配置则回退进程内缓存。
type ResultCache interface {
    Get(ctx context.Context, key string) ([]byte, bool)
    Set(ctx context.Context, key string, val []byte, ttl time.Duration)
}
// memCache{}：当前实现（map + sync.Mutex + 过期戳）。
// redisCache{rdb *redis.Client}：Get=rdb.Get；Set=rdb.Set(key,val,ttl)。
// 键约定：wsartex:usage:days=<n> 等带业务前缀；TTL 同 §4。
func newResultCache() ResultCache {
    if u := os.Getenv("WSARTEX_REDIS_URL"); u != "" { /* return redisCache */ }
    return &memCache{}
}
```

> 维持“缓存接口化”的设计意图：将来切 Redis 是**换后端 + 配 env**，不动业务代码。

---

## 6. 后续可选优化（roadmap，按性价比排序）

1. **`llm_usage` 日度汇总表**：用触发器/定时增量维护 `(profile, day)` 汇总，让**缓存未命中时也快**，彻底消除 237 万行实时聚合。性价比最高的结构性优化。
2. **启用 `pg_stat_statements`**（需 `shared_preload_libraries` + 重启）：持续观测真实慢查询，替代“猜”。
3. **大表时间分区**：`activity`(16GB)、`llm_usage` 按月分区，便于冷数据归档与扫描裁剪。
4. **前端**：`HeaderStats` 轮询间隔/窗口（`days=365`）可调小；非首屏必要的聚合延后加载。
5. **静态资源**：确认 Cloudflare 对 `/_next/static` 已 `cf-cache-status: HIT`（origin 已给 immutable，边缘应自动缓存）。

---

## 7. 回滚与备份位置（38.49.219.201）

- 程序二进制：`/opt/wsartex/wsartex.bak-<ts>`（每次 `deploy_ui.py` 自动备份；2026-12-15 基线前一版为 `wsartex.bak-20261215-063646`）。
- PostgreSQL 配置：`/root/wsartex-perf-backup-20261215/postgresql.auto.conf.bak`（回滚：覆盖回 `postgresql.auto.conf` 后重启）。
- nginx：`/root/wsartex-perf-backup-20261215/`；回滚删除 `extension/hack.open-traffic.com/zz-next-immutable.conf` 后 `nginx -t && nginx -s reload`。

## 8. 变更台账

| 日期 | 机器 | 版本戳 | 变更 |
|---|---|---|---|
| 2026-12-15 | 38.49.219.201 (hack) | `perf-usagecache-20261215-0636` | UI 下拉配色修复 + §1 全部四项 |
| 待办 | 64.235.39.49 (hack2) | — | 同步 UI 修复 + §1/§2 调优（待执行） |
