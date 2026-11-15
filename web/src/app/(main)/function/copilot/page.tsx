"use client";

import * as React from "react";

import { Check, Copy, Terminal } from "lucide-react";
import { toast } from "sonner";

import { api } from "@/lib/api";
import type { CopilotSuggestion } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

const STAGES: { id: string; label: string }[] = [
  { id: "all", label: "全部" },
  { id: "recon", label: "信息收集" },
  { id: "privesc", label: "提权" },
  { id: "creds", label: "凭据搜集" },
  { id: "loot", label: "数据搜集" },
  { id: "persist", label: "持久化" },
  { id: "cleanup", label: "清理" },
];

const STAGE_LABEL: Record<string, string> = Object.fromEntries(STAGES.map((s) => [s.id, s.label]));

const RISK_TONE: Record<string, string> = {
  low: "bg-emerald-500/15 text-emerald-300",
  medium: "bg-amber-500/15 text-amber-300",
  high: "bg-rose-500/15 text-rose-300",
};

function CmdRow({ s }: { s: CopilotSuggestion }) {
  const [copied, setCopied] = React.useState(false);
  return (
    <div className="group flex items-start gap-3 border-b border-border/40 px-3 py-2.5 last:border-0 hover:bg-muted/30">
      <span className={cn("mt-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium", RISK_TONE[s.risk] ?? "bg-muted")}>
        {s.risk}
      </span>
      <div className="min-w-0 flex-1">
        <code className="block break-all font-mono text-xs text-foreground">{s.command}</code>
        <p className="mt-0.5 text-[11px] text-muted-foreground">{s.why}</p>
      </div>
      <button
        type="button"
        className="rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100"
        onClick={async () => {
          if (await copyText(s.command)) {
            setCopied(true);
            setTimeout(() => setCopied(false), 1200);
          }
        }}
      >
        {copied ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
      </button>
    </div>
  );
}

export default function CopilotPage() {
  const [os, setOs] = React.useState<"linux" | "windows">("linux");
  const [stage, setStage] = React.useState("all");
  const [items, setItems] = React.useState<CopilotSuggestion[]>([]);

  React.useEffect(() => {
    api
      .webshellCopilot(os, "all")
      .then((r) => setItems(r.suggestions))
      .catch((e) => toast.error(`加载失败：${(e as Error).message}`));
  }, [os]);

  const shown = stage === "all" ? items : items.filter((i) => i.stage === stage);
  const grouped = React.useMemo(() => {
    const m = new Map<string, CopilotSuggestion[]>();
    for (const s of shown) {
      const g = m.get(s.stage) ?? [];
      g.push(s);
      m.set(s.stage, g);
    }
    return [...m.entries()];
  }, [shown]);

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
            <Terminal className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">WebShell Copilot</h1>
            <p className="text-xs text-muted-foreground">
              拿到 shell 之后下一步打什么——按阶段整理的后渗透剧本，一键复制到命令框。
            </p>
          </div>
        </div>
        <div className="inline-flex rounded-md border border-border/60 p-0.5 text-xs">
          {(["linux", "windows"] as const).map((o) => (
            <button
              key={o}
              type="button"
              onClick={() => setOs(o)}
              className={cn(
                "rounded px-3 py-1",
                os === o
                  ? "bg-primary font-medium text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {o === "linux" ? "Linux" : "Windows"}
            </button>
          ))}
        </div>
      </div>

      <div className="flex flex-wrap gap-1">
        {STAGES.map((s) => (
          <button
            key={s.id}
            type="button"
            onClick={() => setStage(s.id)}
            className={cn(
              "rounded-md border px-2.5 py-1 text-xs transition-colors",
              stage === s.id
                ? "border-primary/50 bg-primary/10 text-primary"
                : "border-border/60 text-muted-foreground hover:text-foreground",
            )}
          >
            {s.label}
          </button>
        ))}
      </div>

      <div className="flex flex-col gap-4">
        {grouped.map(([g, rows]) => (
          <div key={g} className="vx-glass overflow-hidden rounded-xl border border-border/60">
            <div className="flex items-center justify-between border-b border-border/40 bg-muted/20 px-3 py-2">
              <span className="text-xs font-semibold">{STAGE_LABEL[g] ?? g}</span>
              <span className="text-[11px] text-muted-foreground">{rows.length} 条</span>
            </div>
            {rows.map((s, i) => (
              <CmdRow key={g + i} s={s} />
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
