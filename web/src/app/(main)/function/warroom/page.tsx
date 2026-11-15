"use client";

import * as React from "react";

import Link from "next/link";

import { Activity, Cpu, HardDrive, MemoryStick, Radar, Users } from "lucide-react";

import { StatusBadge } from "@/components/status-badge";
import { api } from "@/lib/api";
import type { FindingStats, Stats, SystemMetrics, Task } from "@/lib/types";
import { cn } from "@/lib/utils";

const POLL_MS = 4000;

function relTime(unix?: number): string {
  if (!unix) return "—";
  const s = Math.max(0, Math.floor(Date.now() / 1000 - unix));
  if (s < 60) return `${s} 秒前`;
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`;
  if (s < 86400) return `${Math.floor(s / 3600)} 小时前`;
  return `${Math.floor(s / 86400)} 天前`;
}

const SEVS = [
  { key: "critical", label: "严重", cls: "text-rose-400", glow: "shadow-[0_0_24px_-6px] shadow-rose-500/40" },
  { key: "high", label: "高危", cls: "text-red-400", glow: "shadow-[0_0_24px_-6px] shadow-red-500/40" },
  { key: "medium", label: "中危", cls: "text-amber-400", glow: "shadow-[0_0_24px_-6px] shadow-amber-500/30" },
  { key: "low", label: "低危", cls: "text-slate-300", glow: "" },
] as const;

function CountUp({ value }: { value: number }) {
  const [shown, setShown] = React.useState(value);
  const prev = React.useRef(value);
  React.useEffect(() => {
    const from = prev.current;
    const to = value;
    prev.current = value;
    if (from === to) return;
    let raf = 0;
    const start = performance.now();
    const dur = 480;
    const tick = (t: number) => {
      const p = Math.min(1, (t - start) / dur);
      const e = 1 - (1 - p) * (1 - p);
      setShown(Math.round(from + (to - from) * e));
      if (p < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [value]);
  return <span className="tabular-nums">{shown}</span>;
}

function Gauge({
  icon: Icon,
  label,
  value,
}: {
  icon: React.ComponentType<{ className?: string }>;
  label: string;
  value?: number;
}) {
  const pct = Math.max(0, Math.min(100, value ?? 0));
  const hot = pct >= 85;
  const warm = pct >= 65;
  const color = hot ? "bg-rose-500" : warm ? "bg-amber-500" : "bg-emerald-500";
  return (
    <div className={cn("vx-glass rounded-xl border border-border/60 p-3", hot && "vx-breathe-glow")}>
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <Icon className="size-3.5" />
          {label}
        </span>
        <span className="font-mono tabular-nums text-foreground">{value == null ? "—" : `${pct.toFixed(0)}%`}</span>
      </div>
      <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-muted">
        <div
          className={cn("h-full rounded-full transition-[width] duration-700 ease-out", color)}
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  );
}

function statusTone(t: Task): { dot: string; live: boolean; label: string } {
  if (t.status === "running" && !t.paused)
    return { dot: "bg-emerald-500", live: true, label: t.stalled ? "运行中·停滞" : "运行中" };
  if (t.paused || t.status === "paused") return { dot: "bg-amber-500", live: false, label: "已暂停" };
  if (t.status === "queued") return { dot: "bg-blue-400", live: false, label: "排队中" };
  if (t.status === "failed" || t.status === "timeout")
    return { dot: "bg-rose-500", live: false, label: t.status === "timeout" ? "超时" : "失败" };
  if (t.status === "done") return { dot: "bg-slate-500", live: false, label: "已完成" };
  return { dot: "bg-slate-500", live: false, label: t.status };
}

function TaskCard({ t, index }: { t: Task; index: number }) {
  const tone = statusTone(t);
  const f = t.findings ?? { critical: 0, high: 0, medium: 0, low: 0 };
  const findingTotal = f.critical + f.high + f.medium + f.low;
  const goalsTotal = t.goals_total ?? 0;
  const goalsMet = t.goals_met ?? 0;
  const goalPct = goalsTotal > 0 ? Math.round((goalsMet / goalsTotal) * 100) : 0;
  return (
    <Link
      href={`/function/tasks/detail?id=${encodeURIComponent(t.id)}`}
      className="vx-glass vx-reveal group flex flex-col gap-3 rounded-xl border border-border/60 p-4 transition-colors hover:border-border"
      style={{ "--i": index } as React.CSSProperties}
    >
      <div className="flex items-start gap-2.5">
        <span className={cn("mt-1 size-2.5 shrink-0 rounded-full", tone.dot, tone.live && "vx-live")} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-semibold leading-snug" title={t.name || t.description}>
            {t.name || t.description || t.id}
          </p>
          <p className="mt-0.5 flex items-center gap-2 text-[11px] text-muted-foreground">
            <span>{tone.label}</span>
            <span>·</span>
            <span>{relTime(t.last_activity_unix)}</span>
          </p>
        </div>
        {(t.in_flight ?? 0) > 0 && (
          <span className="flex shrink-0 items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 text-[11px] font-medium text-emerald-400">
            <Users className="size-3" />
            {t.in_flight}
          </span>
        )}
      </div>

      {goalsTotal > 0 && (
        <div>
          <div className="flex items-center justify-between text-[11px] text-muted-foreground">
            <span>目标进度</span>
            <span className="tabular-nums">
              {goalsMet}/{goalsTotal}
            </span>
          </div>
          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-muted">
            <div
              className="h-full rounded-full bg-primary transition-[width] duration-700 ease-out"
              style={{ width: `${goalPct}%` }}
            />
          </div>
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        {findingTotal === 0 ? (
          <span className="text-[11px] text-muted-foreground">暂无漏洞</span>
        ) : (
          (["critical", "high", "medium", "low"] as const).map((lv) =>
            f[lv] > 0 ? (
              <span key={lv} className="inline-flex items-center gap-1">
                <StatusBadge domain="severity" value={lv} dot />
                <span className="text-[11px] tabular-nums text-muted-foreground">{f[lv]}</span>
              </span>
            ) : null,
          )
        )}
      </div>
    </Link>
  );
}

export default function WarRoomPage() {
  const [findings, setFindings] = React.useState<FindingStats | null>(null);
  const [stats, setStats] = React.useState<Stats | null>(null);
  const [metrics, setMetrics] = React.useState<SystemMetrics | null>(null);
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [updatedAt, setUpdatedAt] = React.useState(0);
  const [loaded, setLoaded] = React.useState(false);

  React.useEffect(() => {
    let cancelled = false;
    const load = async () => {
      if (typeof document !== "undefined" && document.hidden) return;
      const [fs, st, sm, tk] = await Promise.all([
        api.findingStats().catch(() => null),
        api.stats().catch(() => null),
        api.systemMetrics().catch(() => null),
        api.tasks().catch(() => ({ tasks: [], active: "" })),
      ]);
      if (cancelled) return;
      if (fs) setFindings(fs);
      if (st) setStats(st);
      setMetrics(sm);
      setTasks(tk.tasks ?? []);
      setUpdatedAt(Date.now());
      setLoaded(true);
    };
    load();
    const id = window.setInterval(load, POLL_MS);
    return () => {
      cancelled = true;
      window.clearInterval(id);
    };
  }, []);

  // tick to keep relative times fresh
  const [, force] = React.useReducer((n) => n + 1, 0);
  React.useEffect(() => {
    const id = window.setInterval(force, 1000);
    return () => window.clearInterval(id);
  }, []);

  const ordered = React.useMemo(() => {
    const rank = (t: Task) => {
      const s = statusTone(t);
      if (s.live) return 0;
      if (t.paused || t.status === "paused" || t.status === "queued") return 1;
      if (t.status === "done") return 3;
      return 2;
    };
    return [...tasks].sort((a, b) => rank(a) - rank(b) || (b.last_activity_unix ?? 0) - (a.last_activity_unix ?? 0));
  }, [tasks]);

  const liveCount = ordered.filter((t) => statusTone(t).live).length;
  const workerCount = ordered.reduce((n, t) => n + (t.in_flight ?? 0), 0);
  const fs = findings;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      {/* header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
            <Radar className="size-5" />
          </span>
          <div>
            <h1 className="flex items-center gap-2 text-lg font-semibold">
              作战室
              <span className="vx-live" />
            </h1>
            <p className="text-xs text-muted-foreground">
              {liveCount} 个任务作战中 · {workerCount} 个 Worker 在线
              {updatedAt ? ` · 更新于 ${relTime(Math.floor(updatedAt / 1000))}` : ""}
            </p>
          </div>
        </div>
        {stats?.engine_mode && <StatusBadge domain="engine" value={stats.engine_mode} dot />}
      </div>

      {/* severity readouts */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {SEVS.map((s, i) => (
          <div
            key={s.key}
            className={cn(
              "vx-glass vx-reveal rounded-xl border border-border/60 p-4",
              (fs?.[s.key] ?? 0) > 0 && s.glow,
            )}
            style={{ "--i": i } as React.CSSProperties}
          >
            <p className="text-xs text-muted-foreground">{s.label}</p>
            <p className={cn("mt-1 text-3xl font-semibold", s.cls)}>
              <CountUp value={fs?.[s.key] ?? 0} />
            </p>
          </div>
        ))}
      </div>

      {/* secondary + system */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-4">
        <div className="vx-glass rounded-xl border border-border/60 p-4">
          <p className="text-xs text-muted-foreground">已确认漏洞</p>
          <p className="mt-1 text-2xl font-semibold tabular-nums">
            <CountUp value={fs?.total ?? stats?.findings_confirmed ?? 0} />
          </p>
          <p className="mt-1 text-[11px] text-muted-foreground">
            待确认 {fs?.pending ?? 0} · 资产 {stats?.assets ?? 0}
          </p>
        </div>
        <Gauge icon={Cpu} label="CPU" value={metrics?.supported ? metrics?.cpu?.percent : undefined} />
        <Gauge icon={MemoryStick} label="内存" value={metrics?.supported ? metrics?.memory?.percent : undefined} />
        <Gauge icon={HardDrive} label="磁盘" value={metrics?.supported ? metrics?.disk?.percent : undefined} />
      </div>

      {/* operations grid */}
      <div className="flex items-center gap-2 pt-1">
        <Activity className="size-4 text-muted-foreground" />
        <h2 className="text-sm font-medium">作战态势</h2>
        <span className="text-xs text-muted-foreground">({ordered.length})</span>
      </div>
      {!loaded ? (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <div key={i} className="h-36 animate-pulse rounded-xl bg-muted/30" />
          ))}
        </div>
      ) : ordered.length === 0 ? (
        <div className="vx-glass flex flex-col items-center justify-center gap-2 rounded-xl border border-border/60 py-16 text-center">
          <Radar className="size-8 text-muted-foreground/40" />
          <p className="text-sm text-muted-foreground">当前没有任务</p>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
          {ordered.map((t, i) => (
            <TaskCard key={t.id} t={t} index={i} />
          ))}
        </div>
      )}
    </div>
  );
}
