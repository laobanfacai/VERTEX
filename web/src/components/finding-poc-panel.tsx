"use client";

import * as React from "react";

import { AlertTriangleIcon, Check, Copy, Loader2Icon, TerminalIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type { FindingPoC, PoCVerifyResult } from "@/lib/types";
import { copyText } from "@/lib/utils";

const FORMATS: { id: string; label: string }[] = [
  { id: "curl", label: "curl" },
  { id: "python", label: "Python" },
  { id: "http", label: "HTTP 报文" },
];

const MODES: { id: string; label: string }[] = [
  { id: "verify", label: "验证" },
  { id: "destructive", label: "破坏性" },
];

export function FindingPoCPanel({ findingId }: { findingId: string }) {
  const [format, setFormat] = React.useState("curl");
  const [mode, setMode] = React.useState("verify");
  const [poc, setPoc] = React.useState<FindingPoC | null>(null);
  const [status, setStatus] = React.useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = React.useState("");
  const [copied, setCopied] = React.useState(false);

  const refresh = React.useCallback(() => {
    setStatus("loading");
    setError("");
    api
      .findingPoC(findingId, format, mode)
      .then((result) => {
        setPoc(result);
        setStatus("ready");
      })
      .catch((e) => {
        setError((e as Error).message);
        setStatus("error");
      });
  }, [findingId, format, mode]);

  React.useEffect(() => refresh(), [refresh]);

  const [verify, setVerify] = React.useState<PoCVerifyResult | null>(null);
  React.useEffect(() => {
    api
      .pocVerify(findingId)
      .then(setVerify)
      .catch(() => setVerify(null));
  }, [findingId]);

  const copy = async () => {
    if (poc && (await copyText(poc.source))) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } else {
      toast.error("复制失败");
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <TerminalIcon className="size-4 text-primary" />
            <h3 className="text-sm font-medium">复现脚本</h3>
          </div>
          <p className="text-xs text-muted-foreground">
            依据漏洞抓包证据生成可运行的复现脚本；无抓包时给出需人工补全的骨架。
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Segmented options={FORMATS} value={format} onChange={setFormat} />
          <Segmented
            options={MODES}
            value={mode}
            onChange={setMode}
            tone={mode === "destructive" ? "danger" : "default"}
          />
        </div>
      </div>

      {mode === "destructive" && (
        <div className="flex items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-600 dark:text-amber-400">
          <AlertTriangleIcon className="size-3.5 shrink-0" />
          破坏性模式可能对目标造成实际更改，仅在明确授权范围内运行。
        </div>
      )}

      {verify && (
        <div className="vx-glass rounded-xl border border-border/60 p-3">
          <div className="mb-2 flex items-center gap-2">
            <span className="text-xs font-medium text-foreground">自动就绪度核验</span>
            <span
              className={
                "rounded px-1.5 py-0.5 text-[10px] " +
                (verify.verdict === "ready"
                  ? "bg-emerald-500/15 text-emerald-500"
                  : verify.verdict === "partial"
                    ? "bg-amber-500/15 text-amber-500"
                    : "bg-red-500/15 text-red-400")
              }
            >
              {verify.verdict === "ready"
                ? "可自动复现"
                : verify.verdict === "partial"
                  ? "可尝试·有缺口"
                  : "需人工补全"}
            </span>
            <span className="ml-auto text-[11px] text-muted-foreground">
              {verify.passed}/{verify.total} 项通过
            </span>
          </div>
          <div className="space-y-1">
            {verify.checks.map((c, i) => (
              <div key={i} className="flex items-start gap-2 text-[11px]">
                <span className={c.pass ? "text-emerald-500" : "text-red-400"}>{c.pass ? "✓" : "✗"}</span>
                <span className="text-foreground/90">{c.name}</span>
                {!c.pass && c.hint && <span className="text-muted-foreground">— {c.hint}</span>}
              </div>
            ))}
          </div>
          <p className="mt-2 text-[10px] text-muted-foreground">{verify.note}</p>
        </div>
      )}

      {status === "error" && <p className="text-sm text-destructive">生成失败：{error}</p>}

      <div className="vx-glass overflow-hidden rounded-xl border border-border/60">
        <div className="flex items-center justify-between border-b border-border/60 px-3 py-2">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <span className="font-mono">{poc?.language ?? format}</span>
            {poc?.derived && (
              <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-600 dark:text-amber-400">
                推断骨架
              </span>
            )}
          </div>
          <Button size="sm" variant="ghost" className="h-7 gap-1.5 text-xs" onClick={copy} disabled={!poc}>
            {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
            复制
          </Button>
        </div>
        <div className="relative">
          {status === "loading" && (
            <div className="absolute inset-0 flex items-center justify-center bg-background/40">
              <Loader2Icon className="size-4 animate-spin text-muted-foreground" />
            </div>
          )}
          <pre className="max-h-[480px] overflow-auto px-4 py-3 font-mono text-xs leading-relaxed text-foreground/90">
            {poc?.source ?? ""}
          </pre>
        </div>
      </div>
    </div>
  );
}

function Segmented({
  options,
  value,
  onChange,
  tone = "default",
}: {
  options: { id: string; label: string }[];
  value: string;
  onChange: (v: string) => void;
  tone?: "default" | "danger";
}) {
  return (
    <div className="inline-flex rounded-md border border-border/60 p-0.5">
      {options.map((o) => {
        const active = o.id === value;
        const activeCls =
          tone === "danger" && active
            ? "bg-amber-500/20 text-amber-600 dark:text-amber-400"
            : "bg-muted text-foreground";
        return (
          <button
            key={o.id}
            type="button"
            onClick={() => onChange(o.id)}
            className={`rounded px-2.5 py-1 text-xs transition-colors ${
              active ? activeCls : "text-muted-foreground hover:text-foreground"
            }`}
          >
            {o.label}
          </button>
        );
      })}
    </div>
  );
}
