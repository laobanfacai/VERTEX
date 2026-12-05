"use client";

import * as React from "react";

import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { api } from "@/lib/api";
import type { SystemMetrics, UsageStats } from "@/lib/types";
import { cn } from "@/lib/utils";

// 头部资源与成本面板。顶栏常驻一条压缩统计条：左半为系统资源(CPU/内存/磁盘)，
// 右半为累计用量(Token/调用/缓存命中率)。数据全部走既有只读接口，不改后端：
//   - GET /api/system/metrics   → 容器 CPU/内存/磁盘实时占用
//   - GET /api/tokens/usage     → llm_usage 账本按 profile 聚合(累计，非单任务)
// 悬停展开明细卡。窄屏(<xl)隐藏，避免顶栏溢出。

function formatBytes(value: number): string {
  if (!value) return "—";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const tier = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return `${(value / 1024 ** tier).toFixed(tier > 1 ? 1 : 0)} ${units[tier]}`;
}

function formatCount(value: number): string {
  if (!value) return "0";
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return value.toLocaleString("zh-CN");
}

// 占用率阈值配色：<70 正常(柔和)，70-89 警示(黄)，≥90 危险(红)。
function loadTone(percent: number): string {
  if (percent >= 90) return "text-[color:var(--vx-danger,#f87171)]";
  if (percent >= 70) return "text-[color:var(--vx-warn,#f5c451)]";
  return "text-foreground";
}

type UsageRollup = {
  tokens: number; // input + output 累计
  calls: number;
  cacheRead: number;
  cacheHitRate: number; // cache_read / (cache_read + input)
};

function rollup(stats: UsageStats | null): UsageRollup | null {
  if (!stats) return null;
  let input = 0;
  let output = 0;
  let cacheRead = 0;
  let calls = 0;
  for (const p of stats.by_profile ?? []) {
    input += p.input_tokens ?? 0;
    output += p.output_tokens ?? 0;
    cacheRead += p.cache_read_tokens ?? 0;
    calls += p.calls ?? 0;
  }
  const denom = cacheRead + input;
  return {
    tokens: input + output,
    calls,
    cacheRead,
    cacheHitRate: denom > 0 ? (cacheRead / denom) * 100 : 0,
  };
}

function Stat({ label, value, tone }: { label: string; value: string; tone?: string }) {
  return (
    <span className="flex items-baseline gap-1 leading-none">
      <span className="text-muted-foreground text-[10px] font-medium tracking-wide uppercase">{label}</span>
      <span className={cn("text-xs font-semibold tabular-nums", tone)}>{value}</span>
    </span>
  );
}

export function HeaderStats() {
  const [metrics, setMetrics] = React.useState<SystemMetrics | null>(null);
  const [usage, setUsage] = React.useState<UsageStats | null>(null);

  React.useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .systemMetrics()
        .then((v) => {
          if (alive) setMetrics(v);
        })
        .catch(() => {});
    void load();
    const timer = window.setInterval(load, 15_000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, []);

  React.useEffect(() => {
    let alive = true;
    const load = () =>
      api
        .usageStats(365)
        .then((v) => {
          if (alive) setUsage(v);
        })
        .catch(() => {});
    void load();
    const timer = window.setInterval(load, 30_000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, []);

  const use = React.useMemo(() => rollup(usage), [usage]);
  const supported = metrics?.supported;

  // 资源或用量任一就绪即可渲染；都没有时不占位。
  if (!supported && !use) return null;

  return (
    <HoverCard openDelay={120} closeDelay={80}>
      <HoverCardTrigger asChild>
        <button
          type="button"
          aria-label="资源与成本"
          className={cn(
            "vx-header-stats hidden items-center gap-3 rounded-full border px-3 py-1.5 xl:flex",
            "border-[color:var(--border)]/60 bg-[color:var(--card)]/40 backdrop-blur",
            "transition-colors hover:border-[color:var(--border)]",
          )}
        >
          {supported && (
            <span className="flex items-center gap-3">
              <Stat label="CPU" value={`${Math.round(metrics!.cpu.percent)}%`} tone={loadTone(metrics!.cpu.percent)} />
              <Stat
                label="内存"
                value={`${Math.round(metrics!.memory.percent)}%`}
                tone={loadTone(metrics!.memory.percent)}
              />
              <Stat
                label="磁盘"
                value={`${Math.round(metrics!.data_disk.percent || metrics!.disk.percent)}%`}
                tone={loadTone(metrics!.data_disk.percent || metrics!.disk.percent)}
              />
            </span>
          )}
          {supported && use && <span className="h-3 w-px bg-[color:var(--border)]/70" aria-hidden="true" />}
          {use && (
            <span className="flex items-center gap-3">
              <Stat label="Token" value={formatCount(use.tokens)} />
              <Stat label="调用" value={formatCount(use.calls)} />
              <Stat label="缓存" value={`${use.cacheHitRate.toFixed(0)}%`} />
            </span>
          )}
        </button>
      </HoverCardTrigger>
      <HoverCardContent align="end" className="w-72">
        <div className="grid gap-3 text-sm">
          {supported && (
            <div className="grid gap-2">
              <div className="text-muted-foreground text-xs font-medium tracking-wide uppercase">系统资源</div>
              <ResourceRow
                label="CPU"
                percent={metrics!.cpu.percent}
                detail={metrics!.container_metrics ? "容器使用率" : "主机使用率"}
              />
              <ResourceRow
                label="内存"
                percent={metrics!.memory.percent}
                detail={`${formatBytes(metrics!.memory.used_bytes)} / ${formatBytes(metrics!.memory.total_bytes)}`}
              />
              <ResourceRow
                label="磁盘"
                percent={metrics!.data_disk.percent || metrics!.disk.percent}
                detail={`${formatBytes(metrics!.data_disk.used_bytes || metrics!.disk.used_bytes)} / ${formatBytes(
                  metrics!.data_disk.total_bytes || metrics!.disk.total_bytes,
                )}`}
              />
            </div>
          )}
          {use && (
            <div className="grid gap-2">
              <div className="text-muted-foreground text-xs font-medium tracking-wide uppercase">累计用量</div>
              <DetailRow label="Token（输入+输出）" value={formatCount(use.tokens)} />
              <DetailRow label="LLM 调用次数" value={formatCount(use.calls)} />
              <DetailRow label="缓存读取 Token" value={formatCount(use.cacheRead)} />
              <DetailRow label="缓存命中率" value={`${use.cacheHitRate.toFixed(1)}%`} />
            </div>
          )}
          <p className="text-muted-foreground text-[11px] leading-relaxed">
            用量为 llm_usage 账本全量累计，每 30 秒刷新；资源为容器实时占用，每 15 秒刷新。
          </p>
        </div>
      </HoverCardContent>
    </HoverCard>
  );
}

function ResourceRow({ label, percent, detail }: { label: string; percent: number; detail: string }) {
  const pct = Math.max(0, Math.min(100, percent));
  return (
    <div className="grid gap-1">
      <div className="flex items-center justify-between">
        <span className="font-medium">{label}</span>
        <span className={cn("tabular-nums", loadTone(percent))}>{Math.round(percent)}%</span>
      </div>
      <div className="bg-muted h-1.5 overflow-hidden rounded-full">
        <div
          className={cn(
            "h-full rounded-full transition-[width] duration-500",
            percent >= 90
              ? "bg-[color:var(--vx-danger,#f87171)]"
              : percent >= 70
                ? "bg-[color:var(--vx-warn,#f5c451)]"
                : "bg-[color:var(--primary)]",
          )}
          style={{ width: `${pct}%` }}
        />
      </div>
      <span className="text-muted-foreground text-[11px]">{detail}</span>
    </div>
  );
}

function DetailRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-semibold tabular-nums">{value}</span>
    </div>
  );
}
