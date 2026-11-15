"use client";

import * as React from "react";

import { Bug, ChevronRight, Compass, Crosshair, FlaskConical, Target } from "lucide-react";

import { StatusBadge } from "@/components/status-badge";
import { Card, CardContent } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { AttackPath, AttackStep } from "@/lib/types";
import { cn } from "@/lib/utils";

const kindMeta: Record<
  string,
  { label: string; icon: React.ComponentType<{ className?: string }>; dot: string; ring: string }
> = {
  goal: { label: "目标", icon: Target, dot: "bg-emerald-500", ring: "ring-emerald-500/30" },
  fact: { label: "事实", icon: FlaskConical, dot: "bg-amber-500", ring: "ring-amber-500/30" },
  intent: { label: "意图", icon: Compass, dot: "bg-blue-500", ring: "ring-blue-500/30" },
  finding: { label: "漏洞", icon: Bug, dot: "bg-rose-500", ring: "ring-rose-500/30" },
  begin: { label: "起点", icon: Target, dot: "bg-slate-500", ring: "ring-slate-500/30" },
};

function metaFor(kind: string) {
  return kindMeta[kind] ?? { label: kind, icon: Compass, dot: "bg-slate-400", ring: "ring-slate-400/30" };
}

function AssetChip({ label }: { label: string }) {
  return (
    <span className="inline-flex max-w-[22rem] items-center gap-1 truncate rounded-md border border-border/60 bg-muted/50 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
      {label}
    </span>
  );
}

function Step({ step, last, index }: { step: AttackStep; last: boolean; index: number }) {
  const meta = metaFor(step.kind);
  const Icon = meta.icon;
  return (
    <li className="vx-reveal relative flex gap-3 pb-5 last:pb-0" style={{ "--i": index } as React.CSSProperties}>
      {/* connector */}
      {!last && (
        <span
          aria-hidden
          className="absolute left-[15px] top-8 bottom-0 w-px bg-gradient-to-b from-border to-transparent"
        />
      )}
      {/* node dot */}
      <span
        className={cn(
          "relative z-10 mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-full text-white shadow-sm ring-4",
          meta.dot,
          meta.ring,
        )}
      >
        <Icon className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[11px] font-medium text-muted-foreground">{meta.label}</span>
          {step.kind === "finding" && step.severity && <StatusBadge domain="severity" value={step.severity} dot />}
          {step.state && step.kind !== "finding" && <StatusBadge domain="intent" value={step.state} />}
        </div>
        <p
          className={cn(
            "mt-0.5 break-words text-sm leading-snug",
            step.kind === "finding" ? "font-semibold text-foreground" : "text-foreground/90",
          )}
        >
          {step.title || "—"}
        </p>
        {step.assets && step.assets.length > 0 && (
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {step.assets.map((a) => (
              <AssetChip key={a.id} label={a.label} />
            ))}
          </div>
        )}
      </div>
    </li>
  );
}

function PathCard({ path, index }: { path: AttackPath; index: number }) {
  return (
    <Card className="vx-glass vx-reveal overflow-hidden" style={{ "--i": index } as React.CSSProperties}>
      <CardContent className="p-0">
        {/* header */}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-border/60 px-4 py-3">
          <StatusBadge domain="severity" value={path.severity} dot />
          <h3 className="min-w-0 flex-1 truncate text-sm font-semibold" title={path.name}>
            {path.name}
          </h3>
          {path.vulnclass && (
            <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
              {path.vulnclass}
            </span>
          )}
          <span className="text-[11px] text-muted-foreground">{path.step_count} 步</span>
        </div>
        {/* entry → target lane */}
        {(path.entry_asset || path.target_asset) && (
          <div className="flex flex-wrap items-center gap-2 border-b border-border/40 bg-muted/20 px-4 py-2 text-[11px] text-muted-foreground">
            <Crosshair className="size-3.5" />
            {path.entry_asset ? <AssetChip label={path.entry_asset.label} /> : <span>入口未标注</span>}
            <ChevronRight className="size-3.5 opacity-60" />
            {path.target_asset ? (
              <AssetChip label={path.target_asset.label} />
            ) : (
              <span className="font-mono">{path.name}</span>
            )}
          </div>
        )}
        {/* chain */}
        <ol className="px-4 py-4">
          {path.steps.map((s, i) => (
            <Step key={s.id} step={s} index={i} last={i === path.steps.length - 1} />
          ))}
        </ol>
      </CardContent>
    </Card>
  );
}

export function AttackPathsTab({ taskId }: { taskId: string }) {
  const [paths, setPaths] = React.useState<AttackPath[]>([]);
  const [loaded, setLoaded] = React.useState(false);

  React.useEffect(() => {
    let cancelled = false;
    setLoaded(false);
    api
      .attackPaths(taskId)
      .then((r) => {
        if (cancelled) return;
        setPaths(r.paths ?? []);
      })
      .catch(() => {
        if (!cancelled) setPaths([]);
      })
      .finally(() => {
        if (!cancelled) setLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  if (loaded && paths.length === 0) {
    return (
      <Card>
        <CardContent className="flex flex-col items-center justify-center gap-2 py-16 text-center">
          <Bug className="size-8 text-muted-foreground/40" />
          <p className="text-sm text-muted-foreground">暂无攻击路径</p>
          <p className="max-w-sm text-xs text-muted-foreground/70">
            任务确认漏洞后，这里会把每个漏洞从入口资产到落点的推理链路还原成一条 kill-chain。
          </p>
        </CardContent>
      </Card>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      {!loaded
        ? Array.from({ length: 2 }).map((_, i) => (
            <Card key={i}>
              <CardContent className="h-48 animate-pulse bg-muted/30" />
            </Card>
          ))
        : paths.map((p, i) => <PathCard key={p.finding_id} path={p} index={i} />)}
    </div>
  );
}
