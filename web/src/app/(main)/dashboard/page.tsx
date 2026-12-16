"use client";

import * as React from "react";

import Link from "next/link";

import { ArrowRight, ArrowUpRight, Check, ChevronRight, Plus } from "lucide-react";

import { HeaderRibbon } from "@/components/form-study/header-ribbon";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type {
  Activity as ActivityRecord,
  Finding,
  FindingStats,
  InterceptPending,
  Settings,
  Stats,
  SystemMetrics,
  Task,
  TokenTotal,
} from "@/lib/types";
import { cn } from "@/lib/utils";

const severityLabels: Record<string, string> = {
  critical: "严重",
  high: "高危",
  medium: "中危",
  low: "低危",
  info: "提示",
};

const assetLabels: Record<string, string> = {
  root_domain: "根域",
  subdomain: "子域",
  ip: "IP 地址",
  service: "服务",
  app: "应用",
  endpoint: "端点",
};

function relativeTime(value?: string | number) {
  if (!value) return "暂无记录";
  const timestamp = typeof value === "number" ? value * 1000 : Date.parse(value);
  if (!Number.isFinite(timestamp)) return "暂无记录";
  const seconds = Math.max(0, Math.floor((Date.now() - timestamp) / 1000));
  if (seconds < 60) return "刚刚";
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} 小时前`;
  return `${Math.floor(seconds / 86400)} 天前`;
}

function countLabel(value: number, unit: string) {
  return `${value.toLocaleString("zh-CN")} ${unit}`;
}

function formatBytes(value: number) {
  if (!value) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const tier = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return `${(value / 1024 ** tier).toFixed(tier > 1 ? 1 : 0)} ${units[tier]}`;
}

function formatTokens(value?: number) {
  if (!value) return "0";
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return value.toLocaleString("zh-CN");
}

/** Counts up to `value` once, on first paint; instant when motion is reduced. */
function useCountUp(value: number, enabled: boolean) {
  const [shown, setShown] = React.useState(value);
  const started = React.useRef(false);
  React.useEffect(() => {
    if (!enabled) return;
    if (started.current || typeof window === "undefined") {
      setShown(value);
      return;
    }
    started.current = true;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches || value === 0) {
      setShown(value);
      return;
    }
    let frame = 0;
    const t0 = performance.now();
    const duration = 900;
    const tick = (now: number) => {
      const p = Math.min(1, (now - t0) / duration);
      const eased = 1 - (1 - p) ** 4;
      setShown(Math.round(value * eased));
      if (p < 1) frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [value, enabled]);
  return shown;
}

function Readout({
  label,
  value,
  loading,
  tone,
  children,
  href,
  index,
}: {
  label: string;
  value: number;
  loading: boolean;
  tone?: "signal" | "alert";
  children?: React.ReactNode;
  href?: string;
  index: number;
}) {
  const shown = useCountUp(value, !loading);
  const content = (
    <>
      <span className="vx-readout__label">
        <span className="vx-readout__idx">{String(index).padStart(2, "0")}</span>
        {label}
        {href ? <ArrowUpRight className="vx-readout__go size-3.5" aria-hidden="true" /> : null}
      </span>
      <span className="vx-readout__value" aria-live="polite">
        {loading ? "—" : shown.toLocaleString("zh-CN")}
      </span>
      <span className="vx-readout__note">{children}</span>
    </>
  );
  const className = cn("vx-readout", tone && `is-${tone}`);
  return href ? (
    <Link href={href} className={className}>
      {content}
    </Link>
  ) : (
    <div className={className}>{content}</div>
  );
}

/* Deterministic 0..1 from a string, so blips never jump between polls. */
function hash01(input: string) {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return ((h >>> 0) % 10000) / 10000;
}

/**
 * The Vertex scope — the dashboard's single authored moment.
 * Spokes are asset types (length = share of the graph), blips are findings
 * placed by severity (critical sits closest to the core). A sweep passes over
 * it; every mark is real data, nothing is decoration.
 */
function VertexScope({
  assetRows,
  findings,
  totalAssets,
  total,
  live,
}: {
  assetRows: [string, number][];
  findings: Finding[];
  totalAssets: number;
  total: number;
  live: boolean;
}) {
  const size = 420;
  const c = size / 2;
  const rings = [44, 88, 132, 176];
  const max = Math.max(1, ...assetRows.map(([, n]) => n));
  const spokes = assetRows.map(([type, count], i) => {
    const angle = -Math.PI / 2 + (i / Math.max(1, assetRows.length)) * Math.PI * 2;
    const len = 52 + (count / max) * 118;
    const x = c + Math.cos(angle) * len;
    const y = c + Math.sin(angle) * len;
    const lx = c + Math.cos(angle) * 194;
    const ly = c + Math.sin(angle) * 194;
    return { type, count, angle, x, y, lx, ly, len };
  });
  const sevRadius: Record<string, [number, number]> = {
    critical: [26, 52],
    high: [56, 96],
    medium: [100, 136],
    low: [140, 168],
    info: [150, 172],
  };
  const blips = findings.slice(0, 40).map((f) => {
    const [r0, r1] = sevRadius[f.severity] ?? sevRadius.info;
    const a = hash01(f.id) * Math.PI * 2;
    const r = r0 + hash01(`${f.id}r`) * (r1 - r0);
    return { id: f.id, sev: f.severity, x: c + Math.cos(a) * r, y: c + Math.sin(a) * r };
  });

  return (
    <figure className="vx-scope" aria-label={`资产图谱 ${totalAssets} 个节点，${total} 条发现`}>
      <div className={cn("vx-scope__sweep", !live && "is-idle")} aria-hidden="true" />
      <svg viewBox={`0 0 ${size} ${size}`} className="vx-scope__svg" aria-hidden="true">
        {rings.map((r) => (
          <circle key={r} cx={c} cy={c} r={r} className="vx-scope__ring" />
        ))}
        <circle cx={c} cy={c} r={190} className="vx-scope__bezel" />
        {Array.from({ length: 72 }).map((_, i) => {
          const a = (i / 72) * Math.PI * 2;
          const long = i % 6 === 0;
          const r0 = long ? 182 : 186;
          return (
            <line
              // biome-ignore lint/suspicious/noArrayIndexKey: static tick marks
              key={i}
              x1={c + Math.cos(a) * r0}
              y1={c + Math.sin(a) * r0}
              x2={c + Math.cos(a) * 190}
              y2={c + Math.sin(a) * 190}
              className={long ? "vx-scope__tick is-long" : "vx-scope__tick"}
            />
          );
        })}
        <line x1={c - 190} y1={c} x2={c + 190} y2={c} className="vx-scope__axis" />
        <line x1={c} y1={c - 190} x2={c} y2={c + 190} className="vx-scope__axis" />

        {spokes.length > 1 && (
          <polygon points={spokes.map((s) => `${s.x},${s.y}`).join(" ")} className="vx-scope__hull" />
        )}
        {spokes.map((s, i) => (
          <g key={s.type} className="vx-scope__spoke" style={{ "--i": i } as React.CSSProperties}>
            <line x1={c} y1={c} x2={s.x} y2={s.y} pathLength={1} className="vx-scope__spoke-line" />
            <circle cx={s.x} cy={s.y} r={4} className="vx-scope__node" />
            <circle cx={s.x} cy={s.y} r={9} className="vx-scope__node-halo" />
          </g>
        ))}
        {blips.map((b, i) => (
          <circle
            key={b.id}
            cx={b.x}
            cy={b.y}
            r={b.sev === "critical" ? 4 : 3}
            className={`vx-scope__blip is-${b.sev}`}
            style={{ "--i": i } as React.CSSProperties}
          />
        ))}
        <circle cx={c} cy={c} r={14} className="vx-scope__core-halo" />
        <circle cx={c} cy={c} r={5} className="vx-scope__core" />
      </svg>
      {spokes.map((s) => (
        <span
          key={s.type}
          className="vx-scope__label"
          style={{ left: `${(s.lx / size) * 100}%`, top: `${(s.ly / size) * 100}%` }}
        >
          {assetLabels[s.type] ?? s.type}
          <b>{s.count}</b>
        </span>
      ))}
      <figcaption className="vx-scope__caption">
        <span>
          资产节点 <b>{totalAssets.toLocaleString("zh-CN")}</b>
        </span>
        <span className="vx-scope__legend" aria-hidden="true">
          {(["critical", "high", "medium", "low"] as const).map((s) => (
            <i key={s} className={`is-${s}`} />
          ))}
        </span>
        <span>
          发现 <b>{total}</b>
        </span>
      </figcaption>
    </figure>
  );
}

function Meter({ label, value, detail }: { label: string; value: number; detail: string }) {
  const pct = Math.max(0, Math.min(100, value));
  return (
    <div className="vx-meter" title={detail}>
      <span className="vx-meter__label">{label}</span>
      <span className="vx-meter__track" aria-hidden="true">
        <span className={cn(pct > 85 && "is-hot")} style={{ width: `${pct}%` }} />
      </span>
      <span className="vx-meter__value">{Math.round(pct)}%</span>
    </div>
  );
}

function TaskProgress({ task }: { task: Task }) {
  const total = task.goals_total ?? 0;
  const met = task.goals_met ?? 0;
  const percent = total > 0 ? Math.min(100, Math.round((met / total) * 100)) : null;
  return (
    <span className="vx-progress">
      <span className="vx-progress__track" aria-hidden="true">
        <span style={{ width: `${percent ?? 0}%` }} />
      </span>
      <span className="vx-progress__count">{percent === null ? "等待范围" : `${met}/${total}`}</span>
    </span>
  );
}

function EmptyPanel({
  title,
  detail,
  href,
  action,
}: {
  title: string;
  detail: string;
  href?: string;
  action?: string;
}) {
  return (
    <div className="vx-empty">
      <p className="vx-empty__title">{title}</p>
      <p className="vx-empty__detail">{detail}</p>
      {href && action && (
        <Link href={href} className="vx-link">
          {action}
          <ArrowRight className="size-3.5" />
        </Link>
      )}
    </div>
  );
}

function PanelHead({
  title,
  sub,
  href,
  label,
  children,
}: {
  title: string;
  sub: string;
  href?: string;
  label?: string;
  children?: React.ReactNode;
}) {
  return (
    <header className="vx-panel__head">
      <div>
        <h2>{title}</h2>
        <p>{sub}</p>
      </div>
      {children}
      {href && (
        <Link href={href} className="vx-icon-link" aria-label={label ?? title}>
          <ArrowUpRight className="size-4" />
        </Link>
      )}
    </header>
  );
}

export default function DashboardPage() {
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [findings, setFindings] = React.useState<Finding[]>([]);
  const [findingStats, setFindingStats] = React.useState<FindingStats | null>(null);
  const [stats, setStats] = React.useState<Stats | null>(null);
  const [settings, setSettings] = React.useState<Settings | null>(null);
  const [pending, setPending] = React.useState<InterceptPending[]>([]);
  const [activity, setActivity] = React.useState<ActivityRecord[]>([]);
  const [tokens, setTokens] = React.useState<TokenTotal | null>(null);
  const [assetCounts, setAssetCounts] = React.useState<Record<string, number>>({});
  const [loading, setLoading] = React.useState(true);
  const [updatedAt, setUpdatedAt] = React.useState<Date | null>(null);
  const [loadError, setLoadError] = React.useState(false);
  const [systemMetrics, setSystemMetrics] = React.useState<SystemMetrics | null>(null);

  React.useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .systemMetrics()
        .then((value) => {
          if (alive) setSystemMetrics(value);
        })
        .catch(() => {
          // Keep the last displayed values when the optional readout is unavailable.
        });
    void load();
    const timer = window.setInterval(load, 15_000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, []);

  React.useEffect(() => {
    let alive = true;
    let inFlight = false;

    const load = async () => {
      if (inFlight) return;
      inFlight = true;
      try {
        const [
          taskResult,
          findingResult,
          statsResult,
          settingsResult,
          pendingResult,
          activityResult,
          tokenResult,
          countsResult,
          findingStatsResult,
        ] = await Promise.all([
          api.tasks(),
          api.findings(),
          api.stats(),
          api.settings(),
          api.interceptPending(),
          api.activity(undefined, { limit: 10 }),
          api.tokenStats(),
          api.assetCounts(),
          api.findingStats(),
        ]);
        if (!alive) return;
        setTasks(taskResult.tasks);
        setFindings(findingResult);
        setFindingStats(findingStatsResult);
        setStats(statsResult);
        setSettings(settingsResult);
        setPending(pendingResult);
        setActivity(activityResult.items);
        setTokens(tokenResult.total ?? null);
        setAssetCounts(countsResult ?? {});
        setUpdatedAt(new Date());
        setLoadError(false);
      } catch {
        if (alive) setLoadError(true);
      } finally {
        inFlight = false;
        if (alive) setLoading(false);
      }
    };

    void load();
    const timer = window.setInterval(load, 12_000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, []);

  const activeTasks = React.useMemo(
    () => tasks.filter((task) => task.status === "running" || task.status === "queued"),
    [tasks],
  );
  const sortedTasks = React.useMemo(() => {
    const rank: Record<string, number> = {
      running: 0,
      queued: 1,
      paused: 2,
      created: 3,
      done: 4,
      failed: 5,
      timeout: 6,
    };
    return [...tasks].sort((a, b) => (rank[a.status] ?? 9) - (rank[b.status] ?? 9)).slice(0, 5);
  }, [tasks]);
  const recentFindings = React.useMemo(
    () => [...findings].sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts)).slice(0, 4),
    [findings],
  );
  const severityCounts = React.useMemo(() => {
    // 优先用服务端全表聚合(不受列表 500 条上限影响);拿不到时回退到已加载的发现列表。
    if (findingStats) {
      return {
        critical: findingStats.critical,
        high: findingStats.high,
        medium: findingStats.medium,
        low: findingStats.low,
        info: 0,
      } as Record<string, number>;
    }
    const result: Record<string, number> = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
    for (const finding of findings) result[finding.severity] = (result[finding.severity] ?? 0) + 1;
    return result;
  }, [findingStats, findings]);
  const assetRows = React.useMemo(
    () =>
      Object.entries(assetCounts)
        .filter(([, count]) => count > 0)
        .sort((a, b) => b[1] - a[1])
        .slice(0, 5),
    [assetCounts],
  );
  const assetMax = Math.max(1, ...assetRows.map(([, count]) => count));
  const totalAssets = stats?.assets ?? Object.values(assetCounts).reduce((sum, count) => sum + count, 0);
  const totalTokens = (tokens?.input_tokens ?? 0) + (tokens?.output_tokens ?? 0);
  const progressTasks = tasks.filter((task) => (task.goals_total ?? 0) > 0);
  const progressMet = progressTasks.reduce((sum, task) => sum + (task.goals_met ?? 0), 0);
  const progressTotal = progressTasks.reduce((sum, task) => sum + (task.goals_total ?? 0), 0);
  const progressPercent = progressTotal > 0 ? Math.round((progressMet / progressTotal) * 100) : 0;
  let syncMessage = `更新于 ${updatedAt?.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" }) ?? "刚刚"}`;
  if (loading) syncMessage = "正在同步";
  if (loadError) syncMessage = "数据暂不可用";

  let heroSummary = "从一份明确授权的测试范围开始，逐步构建可复核的证据链。";
  if (activeTasks.length > 0) {
    const pendingMessage = pending.length ? `${pending.length} 项决策` : "没有待处理审批";
    heroSummary = `${activeTasks.length} 项测试正在推进，${pendingMessage}等待你关注。`;
  } else if (tasks.length > 0) {
    heroSummary = "所有测试都已暂停或完成。复核资产与发现，决定下一步。";
  }

  const pausedCount = tasks.filter((task) => task.status === "paused").length;
  // 累计发现总数用服务端全表聚合(exact,不受列表 500 条上限影响)。
  const findingTotal = findingStats?.total ?? findings.length;
  const resourceRows = systemMetrics?.supported
    ? [
        { label: "CPU", value: systemMetrics.cpu.percent, detail: "容器使用率" },
        {
          label: "内存",
          value: systemMetrics.memory.percent,
          detail: `${formatBytes(systemMetrics.memory.used_bytes)} / ${formatBytes(systemMetrics.memory.total_bytes)}`,
        },
        {
          label: "磁盘",
          value: systemMetrics.data_disk.percent,
          detail: `${formatBytes(systemMetrics.data_disk.used_bytes)} / ${formatBytes(systemMetrics.data_disk.total_bytes)}`,
        },
      ]
    : [];

  return (
    <main id="main-content" className="vx-dash">
      <header className="vx-dash__head vx-reveal">
        <div className="vx-dash__title">
          <h1>局势总览</h1>
          <p>{heroSummary}</p>
        </div>
        <HeaderRibbon />
        <div className="vx-dash__actions">
          <span className="vx-sync" aria-live="polite">
            <span className={cn("vx-live", loadError && "is-error", loading && "is-idle")} />
            {syncMessage}
          </span>
          <Button asChild size="lg" className="vx-cta">
            <Link href="/function/tasks">
              <Plus className="size-4" />
              新建测试
            </Link>
          </Button>
        </div>
      </header>

      <section className="vx-instrument vx-reveal" style={{ "--i": 1 } as React.CSSProperties} aria-label="关键指标">
        <div className="vx-instrument__readouts">
          <Readout index={1} label="测试任务" value={tasks.length} loading={loading} tone="signal">
            <span className={cn("vx-live", activeTasks.length === 0 && "is-idle")} />
            {activeTasks.length} 项运行中 <span className="vx-sep">/</span> {pausedCount} 项暂停
          </Readout>
          <Readout index={2} label="累计发现" value={findingTotal} loading={loading} href="/function/findings">
            <span
              className="wsa-severity-ruler vx-ruler"
              role="img"
              aria-label={Object.entries(severityLabels)
                .map(([key, label]) => `${label} ${severityCounts[key] ?? 0}`)
                .join("，")}
            >
              {(["critical", "high", "medium", "low"] as const).map((severity) => (
                <span
                  key={severity}
                  className={`is-${severity}`}
                  style={{ flexGrow: Math.max(1, severityCounts[severity]) }}
                />
              ))}
            </span>
            <span className="vx-ruler__text">
              严重 {severityCounts.critical} <span className="vx-sep">·</span> 高危 {severityCounts.high}
            </span>
          </Readout>
          <Readout index={3} label="资产节点" value={totalAssets} loading={loading} href="/function/assets">
            {assetRows.length} 种类型 · 跨任务共享图谱
          </Readout>
          <Readout
            index={4}
            label="等待决策"
            value={pending.length}
            loading={loading}
            tone={pending.length > 0 ? "alert" : undefined}
            href="/system/intercept/approvals"
          >
            {pending.length > 0 ? "工具调用需要人工审阅" : "当前没有待处理审批"}
          </Readout>
        </div>

        <div className="vx-instrument__scope">
          <VertexScope
            assetRows={assetRows}
            findings={findings}
            totalAssets={totalAssets}
            total={findingTotal}
            live={activeTasks.length > 0}
          />
        </div>

        <footer className="vx-instrument__foot">
          <span className={cn("vx-flag", stats?.roe_enabled ? "is-ok" : "is-warn")}>
            <i aria-hidden="true" />
            {stats?.roe_enabled ? "授权规则已启用" : "授权规则待确认"}
          </span>
          <span className="vx-flag">
            <i aria-hidden="true" className={stats?.llm_configured ? "is-ok" : "is-warn"} />
            LLM {stats?.llm_configured ? "已就绪" : "待配置"}
          </span>
          <span className="vx-flag">
            <i aria-hidden="true" className={settings?.traffic_capture ? "is-ok" : "is-off"} />
            流量记录{settings?.traffic_capture ? "进行中" : "已关闭"}
          </span>
          {resourceRows.length > 0 && (
            <figure className="vx-instrument__meters" aria-label="服务器资源">
              {resourceRows.map((row) => (
                <Meter key={row.label} label={row.label} value={row.value} detail={row.detail} />
              ))}
            </figure>
          )}
          <span className="vx-instrument__tokens">
            LLM 用量 <b>{formatTokens(totalTokens)}</b> tokens
          </span>
        </footer>
      </section>

      <div className="vx-dash__grid vx-dash__grid--work">
        <section className="vx-panel vx-reveal" style={{ "--i": 2 } as React.CSSProperties}>
          <PanelHead title="正在推进" sub="任务状态与目标进度">
            <Link href="/function/tasks" className="vx-link">
              全部任务
              <ArrowRight className="size-3.5" />
            </Link>
          </PanelHead>
          {sortedTasks.length === 0 ? (
            <EmptyPanel
              title="还没有测试任务"
              detail="先定义目标和授权范围，再开始探索。"
              href="/function/tasks"
              action="创建第一项任务"
            />
          ) : (
            <ol className="vx-tasks">
              {sortedTasks.map((task, index) => {
                const live = task.status === "running";
                return (
                  <li key={task.id}>
                    <Link href={`/function/tasks/detail?id=${task.id}`} className={cn("vx-task", live && "is-live")}>
                      <span className="vx-task__idx" aria-hidden="true">
                        {live ? <span className="vx-live" /> : String(index + 1).padStart(2, "0")}
                      </span>
                      <span className="vx-task__main">
                        <span className="vx-task__title">{task.name || task.description}</span>
                        <span className="vx-task__meta">
                          <span className="font-mono">{task.id}</span>
                          <span aria-hidden="true">·</span>
                          <span>{relativeTime(task.last_activity_unix ?? task.created_unix)}</span>
                        </span>
                      </span>
                      <TaskProgress task={task} />
                      <StatusBadge domain="task" value={task.status} dot className="vx-task__badge" />
                      <ChevronRight className="vx-task__chev size-4" aria-hidden="true" />
                    </Link>
                  </li>
                );
              })}
            </ol>
          )}
          <footer className="vx-panel__foot vx-total">
            <span>总体目标进度</span>
            <span className="vx-total__track" aria-hidden="true">
              <span style={{ width: `${progressPercent}%` }} />
            </span>
            <b>{progressTotal > 0 ? `${progressMet} / ${progressTotal}` : "尚未定义目标"}</b>
            {tasks.length > sortedTasks.length && (
              <Link href="/function/tasks" className="vx-link">
                其余 {tasks.length - sortedTasks.length} 项
                <ArrowRight className="size-3.5" />
              </Link>
            )}
          </footer>
        </section>

        <aside
          className={cn("vx-panel vx-review vx-reveal", pending.length > 0 && "has-pending")}
          style={{ "--i": 3 } as React.CSSProperties}
        >
          <PanelHead title="人工审阅" sub="安全边界由你掌握">
            {pending.length > 0 && <span className="vx-count">{pending.length} 待处理</span>}
          </PanelHead>
          {pending.length > 0 ? (
            <>
              <ul className="vx-approvals">
                {pending.slice(0, 3).map((item) => (
                  <li key={item.id}>
                    <Link href="/system/intercept/approvals" className="vx-approval">
                      <span className="vx-approval__tool font-mono">{item.tool_name}</span>
                      <span className="vx-approval__meta">
                        {item.agent_name} · {relativeTime(item.created_at)}
                      </span>
                      <ArrowUpRight className="vx-approval__go size-4" aria-hidden="true" />
                    </Link>
                  </li>
                ))}
              </ul>
              <Button asChild variant="outline" className="vx-review__cta">
                <Link href="/system/intercept/approvals">
                  审阅待处理操作
                  <ArrowRight className="size-4" />
                </Link>
              </Button>
            </>
          ) : (
            <div className="vx-clear">
              <span className="vx-clear__mark" aria-hidden="true">
                <Check className="size-4" />
              </span>
              <div>
                <b>没有等待中的操作</b>
                <p>需要你决定的工具调用会显示在这里。</p>
              </div>
            </div>
          )}
          <dl className="vx-readiness">
            <div>
              <dt>LLM 配置</dt>
              <dd className={stats?.llm_configured ? "is-ok" : "is-warn"}>
                {stats?.llm_configured ? "已就绪" : "待配置"}
              </dd>
            </div>
            <div>
              <dt>授权规则</dt>
              <dd className={stats?.roe_enabled ? "is-ok" : "is-warn"}>{stats?.roe_enabled ? "已启用" : "需确认"}</dd>
            </div>
            <div>
              <dt>流量记录</dt>
              <dd className={settings?.traffic_capture ? "is-ok" : "is-off"}>
                {settings?.traffic_capture ? "正在记录" : "已关闭"}
              </dd>
            </div>
          </dl>
          <Link href="/system/settings" className="vx-panel__foot vx-link">
            系统设置
            <ChevronRight className="size-3.5" />
          </Link>
        </aside>
      </div>

      <div className="vx-dash__grid vx-dash__grid--three">
        <section className="vx-panel vx-reveal" style={{ "--i": 4 } as React.CSSProperties}>
          <PanelHead title="资产分布" sub="按节点类型 · 当前共享图谱" href="/function/assets" label="打开资产" />
          {assetRows.length === 0 ? (
            <EmptyPanel
              title="资产图谱为空"
              detail="资产会在授权任务中逐步归并。"
              href="/function/assets"
              action="查看资产"
            />
          ) : (
            <ul className="vx-bars">
              {assetRows.map(([type, count]) => (
                <li key={type} className="vx-bar">
                  <span className="vx-bar__label">{assetLabels[type] ?? type}</span>
                  <span className="vx-bar__track" aria-hidden="true">
                    <span style={{ width: `${Math.max(4, (count / assetMax) * 100)}%` }} />
                  </span>
                  <b className="vx-bar__count">{count}</b>
                </li>
              ))}
            </ul>
          )}
          <footer className="vx-panel__foot">
            <span>总计 {countLabel(totalAssets, "节点")}</span>
            <span>{assetRows.length} 种类型</span>
          </footer>
        </section>

        <section className="vx-panel vx-reveal" style={{ "--i": 5 } as React.CSSProperties}>
          <PanelHead title="最近发现" sub="按记录时间排序" href="/function/findings" label="查看全部发现" />
          {recentFindings.length === 0 ? (
            <EmptyPanel
              title="尚无确认发现"
              detail="确认的安全问题会出现在这里。"
              href="/function/findings"
              action="打开发现"
            />
          ) : (
            <ul className="vx-findings">
              {recentFindings.map((finding) => (
                <li key={finding.id}>
                  <Link href={`/function/findings/detail?id=${finding.id}`} className="vx-finding">
                    <span className={`vx-sev is-${finding.severity}`}>
                      {severityLabels[finding.severity] ?? finding.severity}
                    </span>
                    <span className="vx-finding__main">
                      <b>{finding.name || finding.vulnclass}</b>
                      <small>{finding.task_description || "未关联任务"}</small>
                    </span>
                    <time className="vx-finding__time">{relativeTime(finding.ts)}</time>
                  </Link>
                </li>
              ))}
            </ul>
          )}
          <Link href="/function/findings" className="vx-panel__foot vx-link">
            查看全部发现
            <ArrowRight className="size-3.5" />
          </Link>
        </section>

        <section className="vx-panel vx-reveal" style={{ "--i": 6 } as React.CSSProperties}>
          <PanelHead title="活动轨迹" sub="最近的任务与 Agent 活动">
            <span className="vx-sync is-small">
              <span className="vx-live" />
              实时
            </span>
          </PanelHead>
          {activity.length === 0 ? (
            <EmptyPanel
              title="等待第一条活动"
              detail="任务启动后，操作轨迹会持续记录。"
              href="/function/tasks"
              action="查看任务"
            />
          ) : (
            <ol className="vx-timeline">
              {activity.slice(0, 5).map((event, index) => (
                <li key={`${event.seq}-${event.ts}`} className={cn("vx-timeline__item", index === 0 && "is-current")}>
                  <div className="vx-timeline__row">
                    <b className="font-mono">{event.worker || "系统"}</b>
                    <time>{relativeTime(event.ts)}</time>
                  </div>
                  <p>{event.summary || event.kind}</p>
                </li>
              ))}
            </ol>
          )}
          <footer className="vx-panel__foot">
            <span>
              输入 {formatTokens(tokens?.input_tokens)} <span className="vx-sep">·</span> 输出{" "}
              {formatTokens(tokens?.output_tokens)}
            </span>
            <span>
              合计 <b className="vx-strong">{formatTokens(totalTokens)}</b>
            </span>
          </footer>
        </section>
      </div>

      <footer className="vx-dash__foot">
        <span>黑帽互联 · 授权范围内的安全测试</span>
        <Link href="/system/logs" className="vx-link">
          查看系统日志
          <ArrowUpRight className="size-3" />
        </Link>
      </footer>
    </main>
  );
}
