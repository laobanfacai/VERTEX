"use client";

import * as React from "react";

import { Bomb, Radar, Search, ShieldAlert, Swords, Timer } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import type { BlindPlanResult, CveMatchResult, PrivescResult, ReconPlanResult } from "@/lib/types";
import { cn } from "@/lib/utils";

type TabKey = "blind" | "recon" | "cve" | "privesc";
const TABS: { id: TabKey; title: string; icon: typeof Swords; hint: string }[] = [
  { id: "blind", title: "盲注规划", icon: Timer, hint: "B2 · 时间/布尔盲注二分提取计划" },
  { id: "recon", title: "侦察规划", icon: Radar, hint: "C1 · 被动+主动资产测绘清单" },
  { id: "cve", title: "指纹→CVE", icon: Search, hint: "C2 · 组件版本关联已知漏洞" },
  { id: "privesc", title: "提权清单", icon: ShieldAlert, hint: "D3 · Linux/Windows 枚举+向量" },
];

function Panel({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn("vx-glass rounded-xl border border-border/60 p-4", className)}>{children}</div>;
}

function BlindTab() {
  const [expr, setExpr] = React.useState("(SELECT password FROM users LIMIT 1)");
  const [type, setType] = React.useState("time");
  const [charset, setCharset] = React.useState("printable");
  const [res, setRes] = React.useState<BlindPlanResult | null>(null);
  const [busy, setBusy] = React.useState(false);
  const run = async () => {
    setBusy(true);
    try {
      setRes(await api.blindPlan({ expr, type, charset, max_len: 64 }));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <Input
          value={expr}
          onChange={(e) => setExpr(e.target.value)}
          className="font-mono text-sm"
          placeholder="目标表达式"
        />
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {["time", "boolean"].map((t) => (
            <button
              key={t}
              onClick={() => setType(t)}
              className={cn(
                "rounded-md border px-2.5 py-1 text-xs",
                type === t ? "border-primary/50 bg-primary/10 text-primary" : "border-border/60 text-muted-foreground",
              )}
            >
              {t === "time" ? "时间盲注" : "布尔盲注"}
            </button>
          ))}
          <span className="mx-1 h-4 w-px bg-border/60" />
          {["printable", "ascii", "hex", "digits"].map((c) => (
            <button
              key={c}
              onClick={() => setCharset(c)}
              className={cn(
                "rounded-md border px-2.5 py-1 text-xs",
                charset === c
                  ? "border-primary/50 bg-primary/10 text-primary"
                  : "border-border/60 text-muted-foreground",
              )}
            >
              {c}
            </button>
          ))}
          <Button size="sm" onClick={run} disabled={busy} className="ml-auto">
            {busy ? "规划中…" : "生成提取计划"}
          </Button>
        </div>
      </Panel>
      {res && (
        <Panel>
          <div className="flex flex-wrap gap-4 text-xs text-muted-foreground">
            <span>
              字符集区间{" "}
              <b className="text-foreground">
                [{res.charset_range.lo},{res.charset_range.hi}]
              </b>
            </span>
            <span>
              每字符约 <b className="text-foreground">{res.bits_per_char}</b> 次
            </span>
            <span>
              预估请求数 <b className="text-primary">{res.est_requests}</b>
            </span>
          </div>
          <div className="mt-3 space-y-2">
            {res.steps.map((s, i) => (
              <div
                key={i}
                className="vx-reveal rounded-lg border border-border/40 p-3"
                style={{ animationDelay: `${i * 60}ms` }}
              >
                <div className="mb-1 flex items-center gap-2 text-xs">
                  <span className="rounded bg-primary/10 px-1.5 py-0.5 text-primary">
                    {s.phase}
                    {s.index ? ` #${s.index}` : ""}
                  </span>
                </div>
                <code className="block break-all font-mono text-xs text-primary/90">{s.technique}</code>
                <p className="mt-1 text-[11px] text-muted-foreground">{s.oracle}</p>
              </div>
            ))}
          </div>
          <p className="mt-3 text-[11px] text-muted-foreground">{res.note}</p>
        </Panel>
      )}
    </div>
  );
}

function ReconTab() {
  const [domain, setDomain] = React.useState("example.com");
  const [res, setRes] = React.useState<ReconPlanResult | null>(null);
  const [busy, setBusy] = React.useState(false);
  const run = async () => {
    setBusy(true);
    try {
      setRes(await api.reconPlan(domain));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <div className="flex gap-2">
          <Input
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            className="font-mono text-sm"
            placeholder="根域名"
          />
          <Button size="sm" onClick={run} disabled={busy}>
            {busy ? "规划中…" : "生成侦察计划"}
          </Button>
        </div>
      </Panel>
      {res && (
        <Panel>
          <div className="space-y-2">
            {res.steps.map((s, i) => (
              <div
                key={i}
                className="vx-reveal flex items-start gap-3 rounded-lg border border-border/40 p-3"
                style={{ animationDelay: `${i * 50}ms` }}
              >
                <span
                  className={cn(
                    "mt-0.5 rounded px-1.5 py-0.5 text-[10px]",
                    s.phase === "passive" ? "bg-emerald-500/15 text-emerald-400" : "bg-amber-500/15 text-amber-400",
                  )}
                >
                  {s.phase === "passive" ? "被动" : "主动"}
                </span>
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">{s.name}</div>
                  <div className="text-[11px] text-muted-foreground">{s.goal}</div>
                  <code className="mt-0.5 block break-all font-mono text-[11px] text-primary/80">{s.technique}</code>
                </div>
              </div>
            ))}
          </div>
          <p className="mt-3 text-[11px] text-muted-foreground">{res.note}</p>
        </Panel>
      )}
    </div>
  );
}

function CveTab() {
  const [product, setProduct] = React.useState("log4j");
  const [version, setVersion] = React.useState("");
  const [res, setRes] = React.useState<CveMatchResult | null>(null);
  const [busy, setBusy] = React.useState(false);
  const run = async () => {
    setBusy(true);
    try {
      setRes(await api.cveMatch(product, version));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <div className="flex flex-wrap gap-2">
          <Input
            value={product}
            onChange={(e) => setProduct(e.target.value)}
            className="max-w-48 font-mono text-sm"
            placeholder="组件，如 log4j"
          />
          <Input
            value={version}
            onChange={(e) => setVersion(e.target.value)}
            className="max-w-40 font-mono text-sm"
            placeholder="版本（可选）"
          />
          <Button size="sm" onClick={run} disabled={busy}>
            {busy ? "匹配中…" : "匹配 CVE"}
          </Button>
        </div>
      </Panel>
      {res && (
        <Panel>
          <div className="mb-2 text-xs text-muted-foreground">
            命中 <b className="text-primary">{res.count}</b> 条
          </div>
          <div className="space-y-2">
            {res.matches.map((c, i) => (
              <div
                key={i}
                className="vx-reveal rounded-lg border border-border/40 p-3"
                style={{ animationDelay: `${i * 50}ms` }}
              >
                <div className="flex items-center gap-2">
                  <span className="font-mono text-xs font-semibold text-primary">{c.cve}</span>
                  <span
                    className={cn(
                      "rounded px-1.5 py-0.5 text-[10px]",
                      c.severity === "critical" ? "bg-red-500/15 text-red-400" : "bg-amber-500/15 text-amber-400",
                    )}
                  >
                    {c.severity}
                  </span>
                  <span className="text-xs text-foreground">{c.title}</span>
                </div>
                <div className="mt-1 text-[11px] text-muted-foreground">受影响：{c.affected}</div>
                <div className="mt-0.5 text-[11px] text-foreground/80">利用方向：{c.exploit}</div>
              </div>
            ))}
            {res.matches.length === 0 && (
              <div className="py-6 text-center text-xs text-muted-foreground">内置库未匹配到该组件</div>
            )}
          </div>
          <p className="mt-3 text-[11px] text-muted-foreground">{res.note}</p>
        </Panel>
      )}
    </div>
  );
}

function PrivescTab() {
  const [os, setOs] = React.useState("linux");
  const [res, setRes] = React.useState<PrivescResult | null>(null);
  const [busy, setBusy] = React.useState(false);
  const run = async () => {
    setBusy(true);
    try {
      setRes(await api.privescPlan(os));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <div className="flex gap-2">
          {["linux", "windows"].map((o) => (
            <button
              key={o}
              onClick={() => setOs(o)}
              className={cn(
                "rounded-md border px-2.5 py-1 text-xs",
                os === o ? "border-primary/50 bg-primary/10 text-primary" : "border-border/60 text-muted-foreground",
              )}
            >
              {o}
            </button>
          ))}
          <Button size="sm" onClick={run} disabled={busy} className="ml-auto">
            {busy ? "生成中…" : "生成提权清单"}
          </Button>
        </div>
      </Panel>
      {res && (
        <Panel>
          <div className="space-y-2">
            {res.items.map((it, i) => (
              <div
                key={i}
                className="vx-reveal rounded-lg border border-border/40 p-3"
                style={{ animationDelay: `${i * 40}ms` }}
              >
                <div className="mb-1 text-xs font-medium text-primary">{it.category}</div>
                <code className="block break-all font-mono text-[11px] text-foreground/90">{it.check}</code>
                <p className="mt-1 text-[11px] text-muted-foreground">{it.vector}</p>
              </div>
            ))}
          </div>
          <p className="mt-3 text-[11px] text-muted-foreground">{res.note}</p>
        </Panel>
      )}
    </div>
  );
}

export default function AttackLabPage() {
  const [tab, setTab] = React.useState<TabKey>("blind");
  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
          <Bomb className="size-5" />
        </span>
        <div>
          <h1 className="text-lg font-semibold">攻击工坊</h1>
          <p className="text-xs text-muted-foreground">
            盲注提取、资产侦察、CVE 关联、提权清单 —— 全本地确定性规划，不发包。仅限授权目标。
          </p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        {TABS.map((t) => {
          const Icon = t.icon;
          return (
            <button
              key={t.id}
              onClick={() => setTab(t.id)}
              className={cn(
                "flex items-center gap-2 rounded-lg border px-3 py-2 text-xs transition-colors",
                tab === t.id
                  ? "border-primary/50 bg-primary/10 text-primary"
                  : "border-border/60 text-muted-foreground hover:text-foreground",
              )}
            >
              <Icon className="size-4" />
              <span className="font-medium">{t.title}</span>
            </button>
          );
        })}
      </div>
      <p className="-mt-2 text-[11px] text-muted-foreground">{TABS.find((t) => t.id === tab)?.hint}</p>
      {tab === "blind" && <BlindTab />}
      {tab === "recon" && <ReconTab />}
      {tab === "cve" && <CveTab />}
      {tab === "privesc" && <PrivescTab />}
    </div>
  );
}
