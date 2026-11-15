"use client";

import * as React from "react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type {
  AssetClaim,
  AttackGraphResult,
  AttackMitreResult,
  AuthzSurfaceResult,
  BoardEntry,
  Hypothesis,
  LateralResult,
  LootItem,
  PersistenceMark,
  TargetScopeRule,
} from "@/lib/types";
import { cn } from "@/lib/utils";

type Sub = "graph" | "hypotheses" | "loot" | "board" | "lateral" | "authz" | "mitre" | "scope" | "persistence";

const SUBS: { id: Sub; title: string; tag: string }[] = [
  { id: "graph", title: "血缘图", tag: "A1" },
  { id: "hypotheses", title: "假设账本", tag: "A3" },
  { id: "loot", title: "战利品库", tag: "D1" },
  { id: "board", title: "协同黑板", tag: "A2" },
  { id: "lateral", title: "横向移动", tag: "D2" },
  { id: "authz", title: "越权面", tag: "C3" },
  { id: "mitre", title: "ATT&CK", tag: "E1" },
  { id: "scope", title: "范围防护", tag: "E2" },
  { id: "persistence", title: "持久化", tag: "D4" },
];

function Card({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn("vx-glass rounded-xl border border-border/60 p-4", className)}>{children}</div>;
}
function Sev({ s }: { s?: string }) {
  const c =
    s === "critical"
      ? "bg-red-500/15 text-red-400"
      : s === "high"
        ? "bg-orange-500/15 text-orange-400"
        : s === "medium"
          ? "bg-amber-500/15 text-amber-400"
          : "bg-sky-500/15 text-sky-400";
  if (!s) return null;
  return <span className={cn("rounded px-1.5 py-0.5 text-[10px]", c)}>{s}</span>;
}

function GraphSub({ taskId }: { taskId: string }) {
  const [d, setD] = React.useState<AttackGraphResult | null>(null);
  React.useEffect(() => {
    api
      .attackGraph(taskId)
      .then(setD)
      .catch(() => setD(null));
  }, [taskId]);
  if (!d) return <div className="py-8 text-center text-xs text-muted-foreground">加载中…</div>;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-4 text-xs text-muted-foreground">
        <span>
          节点 <b className="text-foreground">{d.node_count}</b>
        </span>
        <span>
          边 <b className="text-foreground">{d.edge_count}</b>
        </span>
        <span>
          合流点（多因才触发） <b className="text-primary">{d.confluences}</b>
        </span>
      </div>
      <div className="space-y-2">
        {d.nodes.map((n, i) => (
          <div
            key={n.id}
            className="vx-reveal flex items-center gap-2 rounded-lg border border-border/40 p-2.5"
            style={{ animationDelay: `${i * 40}ms` }}
          >
            <span
              className={cn(
                "rounded px-1.5 py-0.5 text-[10px]",
                n.is_finding ? "bg-primary/15 text-primary" : "bg-muted text-muted-foreground",
              )}
            >
              {n.kind}
            </span>
            <span className="min-w-0 flex-1 truncate text-xs text-foreground">{n.title}</span>
            <Sev s={n.severity} />
            {n.confluence && (
              <span className="rounded bg-fuchsia-500/15 px-1.5 py-0.5 text-[10px] text-fuchsia-400">
                合流·入度{n.in_degree}
              </span>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

function HypothesesSub({ taskId }: { taskId: string }) {
  const [items, setItems] = React.useState<Hypothesis[]>([]);
  const [busy, setBusy] = React.useState(false);
  const load = React.useCallback(() => {
    api
      .taskHypotheses(taskId)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]));
  }, [taskId]);
  React.useEffect(load, [load]);
  const gen = async () => {
    setBusy(true);
    try {
      const r = await api.hypothesesGenerate(taskId);
      setItems(r.items);
      toast.success(`新增 ${r.added} 条假设`);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-3">
      <div className="flex justify-end">
        <Button size="sm" onClick={gen} disabled={busy}>
          {busy ? "生成中…" : "从发现生成假设"}
        </Button>
      </div>
      {items.map((h, i) => (
        <div
          key={h.id}
          className="vx-reveal rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <div className="flex items-center gap-2">
            <span
              className={cn(
                "rounded px-1.5 py-0.5 text-[10px]",
                h.status === "confirmed"
                  ? "bg-emerald-500/15 text-emerald-400"
                  : h.status === "refuted"
                    ? "bg-red-500/15 text-red-400"
                    : h.status === "validating"
                      ? "bg-amber-500/15 text-amber-400"
                      : "bg-muted text-muted-foreground",
              )}
            >
              {h.status}
            </span>
            <span className="text-xs font-medium text-foreground">{h.statement}</span>
            <span className="ml-auto rounded bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary">
              价值{h.value_score}/成本{h.cost_score}
            </span>
          </div>
          <p className="mt-1 text-[11px] text-muted-foreground">{h.rationale}</p>
        </div>
      ))}
      {items.length === 0 && (
        <div className="py-6 text-center text-xs text-muted-foreground">暂无假设，点右上角从发现生成</div>
      )}
    </div>
  );
}

function LootSub({ taskId }: { taskId: string }) {
  const [items, setItems] = React.useState<LootItem[]>([]);
  React.useEffect(() => {
    api
      .taskLoot(taskId)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]));
  }, [taskId]);
  return (
    <div className="space-y-2">
      {items.map((l, i) => (
        <div
          key={l.id}
          className="vx-reveal flex items-center gap-3 rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-400">{l.kind}</span>
          <div className="min-w-0 flex-1">
            <div className="truncate text-xs text-foreground">{l.label}</div>
            <code className="font-mono text-[11px] text-muted-foreground">{l.value_preview}</code>
          </div>
          {l.scope_asset && <span className="text-[10px] text-muted-foreground">{l.scope_asset}</span>}
        </div>
      ))}
      {items.length === 0 && <div className="py-6 text-center text-xs text-muted-foreground">战利品库为空</div>}
    </div>
  );
}

function BoardSub({ taskId }: { taskId: string }) {
  const [entries, setEntries] = React.useState<BoardEntry[]>([]);
  const [claims, setClaims] = React.useState<AssetClaim[]>([]);
  React.useEffect(() => {
    api
      .taskBoard(taskId)
      .then((r) => {
        setEntries(r.entries);
        setClaims(r.claims);
      })
      .catch(() => {});
  }, [taskId]);
  return (
    <div className="grid gap-3 md:grid-cols-2">
      <Card>
        <div className="mb-2 text-xs font-semibold text-foreground">资产认领锁</div>
        <div className="space-y-1.5">
          {claims.map((c) => (
            <div key={c.id} className="flex items-center gap-2 text-xs">
              <span
                className={cn(
                  "rounded px-1.5 py-0.5 text-[10px]",
                  c.status === "claimed"
                    ? "bg-emerald-500/15 text-emerald-400"
                    : c.status === "done"
                      ? "bg-sky-500/15 text-sky-400"
                      : "bg-muted text-muted-foreground",
                )}
              >
                {c.status}
              </span>
              <code className="font-mono text-[11px] text-foreground">{c.asset_key}</code>
              <span className="ml-auto text-[10px] text-muted-foreground">{c.claimed_by}</span>
            </div>
          ))}
          {claims.length === 0 && <div className="text-[11px] text-muted-foreground">无认领</div>}
        </div>
      </Card>
      <Card>
        <div className="mb-2 text-xs font-semibold text-foreground">共享黑板</div>
        <div className="space-y-1.5">
          {entries.map((e) => (
            <div key={e.id} className="text-xs">
              <span className="rounded bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary">{e.lane}</span>
              <span className="ml-1.5 text-foreground">{e.key}</span>
              <span className="ml-1.5 text-muted-foreground">{e.value}</span>
            </div>
          ))}
          {entries.length === 0 && <div className="text-[11px] text-muted-foreground">黑板为空</div>}
        </div>
      </Card>
    </div>
  );
}

function LateralSub({ taskId }: { taskId: string }) {
  const [d, setD] = React.useState<LateralResult | null>(null);
  React.useEffect(() => {
    api
      .taskLateral(taskId)
      .then(setD)
      .catch(() => setD(null));
  }, [taskId]);
  if (!d) return <div className="py-8 text-center text-xs text-muted-foreground">加载中…</div>;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-4 text-xs text-muted-foreground">
        <span>
          可复用凭据 <b className="text-foreground">{d.cred_count}</b>
        </span>
        <span>
          已知主机 <b className="text-foreground">{d.host_count}</b>
        </span>
        <span>
          支点漏洞 <b className="text-primary">{d.pivot_findings.length}</b>
        </span>
      </div>
      {d.steps.map((s, i) => (
        <div
          key={i}
          className="vx-reveal rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 50}ms` }}
        >
          <div className="text-xs font-medium text-primary">{s.phase}</div>
          <div className="text-xs text-foreground">{s.action}</div>
          <div className="mt-0.5 text-[11px] text-muted-foreground">
            依据：{s.basis} · {s.technique}
          </div>
        </div>
      ))}
    </div>
  );
}

function AuthzSub({ taskId }: { taskId: string }) {
  const [d, setD] = React.useState<AuthzSurfaceResult | null>(null);
  React.useEffect(() => {
    api
      .authzSurface(taskId)
      .then(setD)
      .catch(() => setD(null));
  }, [taskId]);
  if (!d) return <div className="py-8 text-center text-xs text-muted-foreground">加载中…</div>;
  return (
    <div className="space-y-2">
      {d.endpoints.map((e, i) => (
        <div
          key={i}
          className="vx-reveal rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <code className="block break-all font-mono text-[11px] text-primary/90">{e.url}</code>
          <div className="mt-1 flex flex-wrap gap-1">
            {e.id_tokens.map((t, j) => (
              <span key={j} className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                {t}
              </span>
            ))}
          </div>
          <ul className="mt-1.5 space-y-0.5">
            {e.tests.map((t, j) => (
              <li key={j} className="text-[11px] text-muted-foreground">
                · {t}
              </li>
            ))}
          </ul>
        </div>
      ))}
      {d.endpoints.length === 0 && (
        <div className="py-6 text-center text-xs text-muted-foreground">证据中未抽取到带对象 id 的端点</div>
      )}
    </div>
  );
}

function MitreSub({ taskId }: { taskId: string }) {
  const [d, setD] = React.useState<AttackMitreResult | null>(null);
  React.useEffect(() => {
    api
      .attackMitre(taskId)
      .then(setD)
      .catch(() => setD(null));
  }, [taskId]);
  if (!d) return <div className="py-8 text-center text-xs text-muted-foreground">加载中…</div>;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap gap-1.5">
        {d.tactics.map((t) => (
          <span key={t.tactic} className="rounded bg-primary/10 px-2 py-0.5 text-[11px] text-primary">
            {t.tactic} · {t.count}
          </span>
        ))}
      </div>
      {d.items.map((it, i) => (
        <div
          key={i}
          className="vx-reveal rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <div className="flex items-center gap-2">
            <span className="text-xs font-medium text-foreground">{it.name}</span>
            <Sev s={it.severity} />
          </div>
          <div className="mt-1 flex flex-wrap gap-1">
            {it.tags.map((t, j) => (
              <span key={j} className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                {t.technique_id} {t.technique}
              </span>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

function ScopeSub({ taskId }: { taskId: string }) {
  const [rules, setRules] = React.useState<TargetScopeRule[]>([]);
  React.useEffect(() => {
    api
      .taskTargetScope(taskId)
      .then((r) => setRules(r.rules))
      .catch(() => setRules([]));
  }, [taskId]);
  return (
    <div className="space-y-2">
      {rules.map((r, i) => (
        <div
          key={r.id}
          className="vx-reveal flex items-center gap-3 rounded-lg border border-border/40 p-2.5"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <span
            className={cn(
              "rounded px-1.5 py-0.5 text-[10px]",
              r.kind === "allow" ? "bg-emerald-500/15 text-emerald-400" : "bg-red-500/15 text-red-400",
            )}
          >
            {r.kind === "allow" ? "白名单" : "黑名单"}
          </span>
          <code className="font-mono text-xs text-foreground">{r.pattern}</code>
          {r.note && <span className="ml-auto text-[10px] text-muted-foreground">{r.note}</span>}
        </div>
      ))}
      {rules.length === 0 && (
        <div className="py-6 text-center text-xs text-muted-foreground">
          未设置范围规则（引擎发包前应校验目标在范围内）
        </div>
      )}
    </div>
  );
}

function PersistenceSub({ taskId }: { taskId: string }) {
  const [marks, setMarks] = React.useState<PersistenceMark[]>([]);
  React.useEffect(() => {
    api
      .taskPersistence(taskId)
      .then((r) => setMarks(r.marks))
      .catch(() => setMarks([]));
  }, [taskId]);
  return (
    <div className="space-y-2">
      {marks.map((m, i) => (
        <div
          key={m.id}
          className="vx-reveal rounded-lg border border-border/40 p-3"
          style={{ animationDelay: `${i * 40}ms` }}
        >
          <div className="flex items-center gap-2">
            <span
              className={cn(
                "rounded px-1.5 py-0.5 text-[10px]",
                m.status === "active" ? "bg-amber-500/15 text-amber-400" : "bg-emerald-500/15 text-emerald-400",
              )}
            >
              {m.status === "active" ? "待清理" : "已清理"}
            </span>
            <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">{m.kind}</span>
            <span className="text-xs text-foreground">{m.host}</span>
          </div>
          <code className="mt-1 block break-all font-mono text-[11px] text-primary/80">{m.location}</code>
          {m.cleanup && <div className="mt-0.5 text-[11px] text-muted-foreground">清理：{m.cleanup}</div>}
        </div>
      ))}
      {marks.length === 0 && (
        <div className="py-6 text-center text-xs text-muted-foreground">
          无持久化登记（授权测试植入后应在此登记以便交付前清理）
        </div>
      )}
    </div>
  );
}

export function AttackIntelTab({ taskId }: { taskId: string }) {
  const [sub, setSub] = React.useState<Sub>("graph");
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-1.5">
        {SUBS.map((s) => (
          <button
            key={s.id}
            onClick={() => setSub(s.id)}
            className={cn(
              "flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs transition-colors",
              sub === s.id
                ? "border-primary/50 bg-primary/10 text-primary"
                : "border-border/60 text-muted-foreground hover:text-foreground",
            )}
          >
            <span className="rounded bg-muted px-1 py-0.5 text-[9px] text-muted-foreground">{s.tag}</span>
            {s.title}
          </button>
        ))}
      </div>
      {sub === "graph" && <GraphSub taskId={taskId} />}
      {sub === "hypotheses" && <HypothesesSub taskId={taskId} />}
      {sub === "loot" && <LootSub taskId={taskId} />}
      {sub === "board" && <BoardSub taskId={taskId} />}
      {sub === "lateral" && <LateralSub taskId={taskId} />}
      {sub === "authz" && <AuthzSub taskId={taskId} />}
      {sub === "mitre" && <MitreSub taskId={taskId} />}
      {sub === "scope" && <ScopeSub taskId={taskId} />}
      {sub === "persistence" && <PersistenceSub taskId={taskId} />}
    </div>
  );
}
