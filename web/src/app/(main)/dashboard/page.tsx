"use client";

import * as React from "react";

import Link from "next/link";

import {
  Activity as ActivityIcon,
  ArrowRight,
  ArrowUpRight,
  Check,
  ChevronRight,
  CircleAlert,
  Clock3,
  Compass,
  Database,
  Globe2,
  Network,
  Plus,
  ShieldCheck,
  Sparkles,
  Target,
} from "lucide-react";

import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type {
  Activity as ActivityRecord,
  Finding,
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

function ResourceStrip({ metrics }: { metrics: SystemMetrics | null }) {
  if (!metrics?.supported) return null;
  const rows = [
    { label: "CPU", value: metrics.cpu.percent, detail: "容器使用率" },
    { label: "内存", value: metrics.memory.percent, detail: `${formatBytes(metrics.memory.used_bytes)} / ${formatBytes(metrics.memory.total_bytes)}` },
    { label: "磁盘", value: metrics.data_disk.percent, detail: `${formatBytes(metrics.data_disk.used_bytes)} / ${formatBytes(metrics.data_disk.total_bytes)}` },
  ];
  return (
    <section aria-label="服务器资源" className="mb-5 grid grid-cols-1 gap-2 sm:grid-cols-3">
      {rows.map((row) => (
        <div key={row.label} className="rounded-xl border bg-card/80 px-4 py-3">
          <div className="flex items-center justify-between gap-3">
            <span className="text-xs font-medium text-muted-foreground">{row.label}</span>
            <span className="font-mono text-xs tabular-nums">{Math.round(row.value)}%</span>
          </div>
          <div className="mt-2 h-1 overflow-hidden rounded-full bg-muted">
            <span className="block h-full rounded-full bg-primary transition-[width] duration-500" style={{ width: `${Math.max(0, Math.min(100, row.value))}%` }} />
          </div>
          <p className="mt-1.5 truncate text-[11px] text-muted-foreground">{row.detail}</p>
        </div>
      ))}
    </section>
  );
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

function TaskProgress({ task }: { task: Task }) {
  const total = task.goals_total ?? 0;
  const met = task.goals_met ?? 0;
  const percent = total > 0 ? Math.min(100, Math.round((met / total) * 100)) : null;

  return (
    <div className="wsa-task-progress">
      <div className="wsa-task-progress__track" aria-hidden="true">
        <span style={{ width: `${percent ?? 0}%` }} />
      </div>
      <span className="wsa-task-progress__count tabular-nums">
        {percent === null ? "等待范围" : `${met} / ${total}`}
      </span>
    </div>
  );
}

function SignalMap() {
  return (
    <svg className="wsa-signal-map" viewBox="0 0 440 250" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="signal-line" x1="34" y1="18" x2="380" y2="224" gradientUnits="userSpaceOnUse">
          <stop stopColor="#A7DCC8" stopOpacity=".1" />
          <stop offset=".55" stopColor="#A7DCC8" stopOpacity=".8" />
          <stop offset="1" stopColor="#D2A85A" stopOpacity=".65" />
        </linearGradient>
        <radialGradient
          id="signal-halo"
          cx="0"
          cy="0"
          r="1"
          gradientTransform="matrix(96 0 0 96 258 122)"
          gradientUnits="userSpaceOnUse"
        >
          <stop stopColor="#73BBA8" stopOpacity=".22" />
          <stop offset="1" stopColor="#73BBA8" stopOpacity="0" />
        </radialGradient>
      </defs>
      <circle cx="258" cy="122" r="96" fill="url(#signal-halo)" />
      <path
        d="M24 190 100 144l69 32 89-54 60 26 87-83M56 68l86 41 53-73 63 86 62-67 84 24M101 144l41-35 27 67 47 38 42-92 60 26 23-73M195 36l-10 77 73 9 30-67M258 122l58 26 52 59M142 109l116 13 90-50M24 190l38-98 38 52 46-35"
        stroke="url(#signal-line)"
        strokeWidth="1.15"
      />
      <path
        d="m30 217 52-18 49 16 66-29 45 25 59-30 42 19 63-26"
        stroke="#A7DCC8"
        strokeOpacity=".2"
        strokeWidth=".8"
        strokeDasharray="2 7"
      />
      {[
        [24, 190, 3],
        [56, 68, 2.5],
        [100, 144, 4],
        [142, 109, 3],
        [169, 176, 3.5],
        [195, 36, 3],
        [258, 122, 7],
        [318, 148, 4],
        [342, 81, 3],
        [379, 207, 2.7],
        [405, 91, 3.5],
        [290, 55, 2.5],
      ].map(([cx, cy, r], index) => (
        <g key={`${cx}-${cy}`}>
          {index === 6 && <circle cx={cx} cy={cy} r="14" fill="#9AD6C0" fillOpacity=".12" />}
          <circle cx={cx} cy={cy} r={r} fill={index === 6 ? "#D8B66C" : "#B5E2D1"} />
          <circle cx={cx} cy={cy} r={r + 3} stroke="#B5E2D1" strokeOpacity={index === 6 ? ".45" : ".18"} />
        </g>
      ))}
      <path d="M258 106v32M242 122h32" stroke="#F2E6C8" strokeOpacity=".72" strokeWidth="1" />
      <circle cx="258" cy="122" r="3" fill="#F2E6C8" />
    </svg>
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
    <div className="wsa-empty">
      <span className="wsa-empty__mark">
        <Compass className="size-4" />
      </span>
      <div>
        <p className="font-medium text-foreground">{title}</p>
        <p className="mt-1 text-muted-foreground text-sm">{detail}</p>
      </div>
      {href && action && (
        <Link href={href} className="wsa-text-link">
          {action}
          <ArrowRight className="size-3.5" />
        </Link>
      )}
    </div>
  );
}

export default function DashboardPage() {
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [findings, setFindings] = React.useState<Finding[]>([]);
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
    const load = () => api.systemMetrics().then((value) => { if (alive) setSystemMetrics(value); }).catch(() => {});
    void load();
    const timer = window.setInterval(load, 15_000);
    return () => { alive = false; window.clearInterval(timer); };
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
        ] = await Promise.all([
          api.tasks(),
          api.findings(),
          api.stats(),
          api.settings(),
          api.interceptPending(),
          api.activity(undefined, { limit: 10 }),
          api.tokenStats(),
          api.assetCounts(),
        ]);
        if (!alive) return;
        setTasks(taskResult.tasks);
        setFindings(findingResult);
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
    const result: Record<string, number> = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
    for (const finding of findings) result[finding.severity] = (result[finding.severity] ?? 0) + 1;
    return result;
  }, [findings]);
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

  return (
    <main id="main-content" className="wsa-dashboard">
      <header className="wsa-page-heading">
        <div>
          <p className="wsa-kicker">
            <span className="wsa-kicker__line" />
            安全测试工作台
          </p>
          <h1>局势总览</h1>
          <p className="wsa-page-heading__sub">从测试边界，到每一条可追溯的线索。</p>
        </div>
        <div className="wsa-page-heading__actions">
          <span className="wsa-sync-state" aria-live="polite">
            <span className={cn("wsa-sync-state__dot", loadError && "is-error")} />
            {syncMessage}
          </span>
          <Button asChild className="wsa-primary-action">
            <Link href="/function/tasks">
              <Plus className="size-4" />
              新建测试
            </Link>
          </Button>
        </div>
      </header>

      <ResourceStrip metrics={systemMetrics} />

      <section className="wsa-hero" aria-labelledby="wsa-hero-title">
        <div className="wsa-hero__copy">
          <div className="wsa-hero__eyebrow">
            <span className="wsa-live-mark" />
            FIELD OPERATIONS <span>·</span> SCOPE FIRST
          </div>
          <h2 id="wsa-hero-title">
            让边界清晰，
            <br />
            <em>让线索连起来。</em>
          </h2>
          <p>{heroSummary}</p>
          <div className="wsa-hero__actions">
            <Button asChild className="wsa-hero__button">
              <Link href="/function/tasks">
                查看测试任务
                <ArrowRight className="size-4" />
              </Link>
            </Button>
            <Link href="/function/assets" className="wsa-hero__secondary">
              浏览资产图
              <ChevronRight className="size-4" />
            </Link>
          </div>
        </div>
        <div className="wsa-hero__map" aria-hidden="true">
          <SignalMap />
          <div className="wsa-map-legend">
            <span />
            <span />
            <span />
          </div>
          <div className="wsa-map-caption">
            <Network className="size-3.5" />
            资产图谱 <b>{countLabel(totalAssets, "节点")}</b>
          </div>
        </div>
        <div className="wsa-hero__foot">
          <span>
            <ShieldCheck className="size-3.5" />
            每项任务都应有明确授权范围
          </span>
          <span className="wsa-hero__foot-right">
            LOCAL INSTANCE <span>·</span> {stats?.roe_enabled ? "授权规则已启用" : "授权规则待确认"}
          </span>
        </div>
      </section>

      <section className="wsa-metrics" aria-label="关键指标">
        <article className="wsa-metric wsa-metric--focus">
          <div className="wsa-metric__top">
            <span className="wsa-metric__icon">
              <Target className="size-4" />
            </span>
            <span>测试任务</span>
          </div>
          <div className="wsa-metric__value">{loading ? "—" : tasks.length}</div>
          <div className="wsa-metric__note">
            <span className="wsa-status-dot is-running" />
            {activeTasks.length} 项正在运行 <span className="wsa-metric__divider">/</span>{" "}
            {tasks.filter((task) => task.status === "paused").length} 项暂停
          </div>
        </article>
        <article className="wsa-metric">
          <div className="wsa-metric__top">
            <span className="wsa-metric__icon wsa-metric__icon--amber">
              <CircleAlert className="size-4" />
            </span>
            <span>确认发现</span>
          </div>
          <div className="wsa-metric__value">{loading ? "—" : (stats?.findings_confirmed ?? findings.length)}</div>
          <div
            className="wsa-severity-ruler"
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
          </div>
          <div className="wsa-metric__note">
            严重 {severityCounts.critical} <span className="wsa-metric__divider">·</span> 高危 {severityCounts.high}
          </div>
        </article>
        <article className="wsa-metric">
          <div className="wsa-metric__top">
            <span className="wsa-metric__icon wsa-metric__icon--teal">
              <Database className="size-4" />
            </span>
            <span>资产节点</span>
          </div>
          <div className="wsa-metric__value">{loading ? "—" : totalAssets.toLocaleString("zh-CN")}</div>
          <div className="wsa-metric__note">跨任务共享的资产图谱</div>
        </article>
        <Link
          href="/system/intercept/approvals"
          className={cn("wsa-metric wsa-metric--approval", pending.length > 0 && "has-pending")}
        >
          <div className="wsa-metric__top">
            <span className="wsa-metric__icon wsa-metric__icon--approval">
              <ShieldCheck className="size-4" />
            </span>
            <span>等待决策</span>
            <ArrowUpRight className="wsa-metric__arrow size-4" />
          </div>
          <div className="wsa-metric__value">{loading ? "—" : pending.length}</div>
          <div className="wsa-metric__note">{pending.length > 0 ? "工具调用需要人工审阅" : "当前没有待处理审批"}</div>
        </Link>
      </section>

      <section className="wsa-section-head">
        <div>
          <h2>正在推进</h2>
          <p>任务状态与目标进度</p>
        </div>
        <Link href="/function/tasks" className="wsa-text-link">
          全部任务
          <ArrowRight className="size-3.5" />
        </Link>
      </section>

      <section className="wsa-work-grid">
        <div className="wsa-panel wsa-task-panel">
          {sortedTasks.length === 0 ? (
            <EmptyPanel
              title="还没有测试任务"
              detail="先定义目标和授权范围，再开始探索。"
              href="/function/tasks"
              action="创建第一项任务"
            />
          ) : (
            <div className="wsa-task-list">
              {sortedTasks.map((task, index) => (
                <Link key={task.id} href={`/function/tasks/detail?id=${task.id}`} className="wsa-task-row">
                  <span className={cn("wsa-task-index", index === 0 && task.status === "running" && "is-live")}>
                    {index === 0 && task.status === "running" ? (
                      <span className="wsa-task-index__pulse" />
                    ) : (
                      String(index + 1).padStart(2, "0")
                    )}
                  </span>
                  <span className="wsa-task-row__main">
                    <span className="wsa-task-row__title">{task.name || task.description}</span>
                    <span className="wsa-task-row__meta">
                      <span className="font-mono">{task.id}</span>
                      <span>·</span>
                      <span>{relativeTime(task.last_activity_unix ?? task.created_unix)}</span>
                    </span>
                  </span>
                  <span className="wsa-task-row__progress">
                    <TaskProgress task={task} />
                  </span>
                  <StatusBadge domain="task" value={task.status} dot className="wsa-task-row__badge" />
                  <ChevronRight className="wsa-task-row__chevron size-4" />
                </Link>
              ))}
              {tasks.length > sortedTasks.length && (
                <Link href="/function/tasks" className="wsa-list-tail">
                  查看剩余 {tasks.length - sortedTasks.length} 项任务
                  <ArrowRight className="size-3.5" />
                </Link>
              )}
            </div>
          )}
          <div className="wsa-progress-summary">
            <div className="wsa-progress-summary__label">
              <span>总体目标进度</span>
              <b>{progressTotal > 0 ? `${progressMet} / ${progressTotal}` : "尚未定义目标"}</b>
            </div>
            <div className="wsa-progress-summary__track">
              <span style={{ width: `${progressPercent}%` }} />
            </div>
          </div>
        </div>

        <aside className="wsa-panel wsa-oversight">
          <div className="wsa-panel__heading">
            <span className="wsa-panel__icon">
              <ShieldCheck className="size-4" />
            </span>
            <div>
              <h3>人工审阅</h3>
              <p>安全边界由你掌握</p>
            </div>
            {pending.length > 0 && <span className="wsa-count-pill">{pending.length} 待处理</span>}
          </div>
          {pending.length > 0 ? (
            <div className="wsa-approval-list">
              {pending.slice(0, 3).map((item) => (
                <Link key={item.id} href="/system/intercept/approvals" className="wsa-approval-row">
                  <span className="wsa-approval-row__icon">
                    <ActivityIcon className="size-4" />
                  </span>
                  <span className="wsa-approval-row__main">
                    <b>{item.tool_name}</b>
                    <small>
                      {item.agent_name} · {relativeTime(item.created_at)}
                    </small>
                  </span>
                  <ArrowUpRight className="size-4 shrink-0" />
                </Link>
              ))}
              <Link href="/system/intercept/approvals" className="wsa-oversight__cta">
                审阅待处理操作
                <ArrowRight className="size-3.5" />
              </Link>
            </div>
          ) : (
            <div className="wsa-review-clear">
              <span>
                <Check className="size-4" />
              </span>
              <div>
                <b>没有等待中的操作</b>
                <p>需要你决定的工具调用会显示在这里。</p>
              </div>
            </div>
          )}
          <div className="wsa-readiness">
            <div className="wsa-readiness__row">
              <span>
                <Sparkles className="size-3.5" />
                LLM 配置
              </span>
              <b className={stats?.llm_configured ? "is-ready" : "is-pending"}>
                {stats?.llm_configured ? "已就绪" : "待配置"}
              </b>
            </div>
            <div className="wsa-readiness__row">
              <span>
                <ShieldCheck className="size-3.5" />
                授权规则
              </span>
              <b className={stats?.roe_enabled ? "is-ready" : "is-pending"}>
                {stats?.roe_enabled ? "已启用" : "需确认"}
              </b>
            </div>
            <div className="wsa-readiness__row">
              <span>
                <ActivityIcon className="size-3.5" />
                流量记录
              </span>
              <b className={settings?.traffic_capture ? "is-ready" : "is-neutral"}>
                {settings?.traffic_capture ? "正在记录" : "已关闭"}
              </b>
            </div>
          </div>
          <Link href="/system/settings" className="wsa-oversight__settings">
            系统设置
            <ChevronRight className="size-3.5" />
          </Link>
        </aside>
      </section>

      <section className="wsa-insights-grid">
        <article className="wsa-panel wsa-insight-panel">
          <div className="wsa-panel__heading">
            <span className="wsa-panel__icon wsa-panel__icon--warm">
              <Globe2 className="size-4" />
            </span>
            <div>
              <h3>资产分布</h3>
              <p>按节点类型 · 当前共享图谱</p>
            </div>
            <Link href="/function/assets" className="wsa-icon-link" aria-label="打开资产">
              <ArrowUpRight className="size-4" />
            </Link>
          </div>
          {assetRows.length === 0 ? (
            <EmptyPanel
              title="资产图谱为空"
              detail="资产会在授权任务中逐步归并。"
              href="/function/assets"
              action="查看资产"
            />
          ) : (
            <div className="wsa-asset-bars">
              {assetRows.map(([type, count]) => (
                <div className="wsa-asset-bar" key={type}>
                  <span className="wsa-asset-bar__label">{assetLabels[type] ?? type}</span>
                  <span className="wsa-asset-bar__track">
                    <span style={{ width: `${Math.max(4, (count / assetMax) * 100)}%` }} />
                  </span>
                  <b className="wsa-asset-bar__count tabular-nums">{count}</b>
                </div>
              ))}
            </div>
          )}
          <div className="wsa-panel__foot">
            <span>
              <Network className="size-3.5" />
              总计 {countLabel(totalAssets, "节点")}
            </span>
            <span>{assetRows.length} 种类型</span>
          </div>
        </article>

        <article className="wsa-panel wsa-findings-panel">
          <div className="wsa-panel__heading">
            <span className="wsa-panel__icon wsa-panel__icon--alert">
              <CircleAlert className="size-4" />
            </span>
            <div>
              <h3>最近发现</h3>
              <p>按记录时间排序</p>
            </div>
            <Link href="/function/findings" className="wsa-icon-link" aria-label="查看全部发现">
              <ArrowUpRight className="size-4" />
            </Link>
          </div>
          {recentFindings.length === 0 ? (
            <EmptyPanel
              title="尚无确认发现"
              detail="确认的安全问题会出现在这里。"
              href="/function/findings"
              action="打开发现"
            />
          ) : (
            <div className="wsa-finding-list">
              {recentFindings.map((finding) => (
                <Link key={finding.id} href={`/function/findings/detail?id=${finding.id}`} className="wsa-finding-row">
                  <span className={`wsa-severity-mark is-${finding.severity}`} />
                  <span className="wsa-finding-row__main">
                    <b>{finding.name || finding.vulnclass}</b>
                    <small>{finding.task_description || "未关联任务"}</small>
                  </span>
                  <span className={`wsa-severity-label is-${finding.severity}`}>
                    {severityLabels[finding.severity] ?? finding.severity}
                  </span>
                  <span className="wsa-finding-row__time">{relativeTime(finding.ts)}</span>
                </Link>
              ))}
            </div>
          )}
          <Link href="/function/findings" className="wsa-panel__foot wsa-panel__foot--link">
            查看全部发现
            <ArrowRight className="size-3.5" />
          </Link>
        </article>

        <article className="wsa-panel wsa-activity-panel">
          <div className="wsa-panel__heading">
            <span className="wsa-panel__icon wsa-panel__icon--teal">
              <Clock3 className="size-4" />
            </span>
            <div>
              <h3>活动轨迹</h3>
              <p>最近的任务与 Agent 活动</p>
            </div>
            <span className="wsa-activity-live">
              <i />
              实时
            </span>
          </div>
          {activity.length === 0 ? (
            <EmptyPanel
              title="等待第一条活动"
              detail="任务启动后，操作轨迹会持续记录。"
              href="/function/tasks"
              action="查看任务"
            />
          ) : (
            <div className="wsa-timeline">
              {activity.slice(0, 5).map((event, index) => (
                <div className="wsa-timeline__item" key={`${event.seq}-${event.ts}`}>
                  <span className={cn("wsa-timeline__node", index === 0 && "is-current")} />
                  <div className="wsa-timeline__body">
                    <div>
                      <b>{event.worker || "系统"}</b>
                      <time>{relativeTime(event.ts)}</time>
                    </div>
                    <p>{event.summary || event.kind}</p>
                  </div>
                </div>
              ))}
            </div>
          )}
          <div className="wsa-token-receipt">
            <span>
              <Sparkles className="size-3.5" />
              LLM 用量
            </span>
            <b>
              {formatTokens(totalTokens)} <small>tokens</small>
            </b>
            <span className="wsa-token-receipt__detail">
              输入 {formatTokens(tokens?.input_tokens)} <i /> 输出 {formatTokens(tokens?.output_tokens)}
            </span>
          </div>
        </article>
      </section>

      <footer className="wsa-dashboard-footer">
        <span>
          <Compass className="size-3.5" />
          WSARTEX · 授权范围内的安全测试
        </span>
        <Link href="/system/logs">
          查看系统日志
          <ArrowUpRight className="size-3" />
        </Link>
      </footer>
    </main>
  );
}
