"use client";

import * as React from "react";

import { Beaker, Check, Copy, Wand2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { PayloadVariant } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

const CONTEXTS = [
  { id: "auto", label: "自动" },
  { id: "url", label: "URL" },
  { id: "html", label: "HTML / XSS" },
  { id: "sql", label: "SQL" },
  { id: "shell", label: "命令行" },
  { id: "json", label: "JSON / JS" },
] as const;

const SAMPLES = ["' OR 1=1-- -", "<script>alert(1)</script>", "; cat /etc/passwd", "../../../../etc/passwd"];

function VariantRow({ v }: { v: PayloadVariant }) {
  const [copied, setCopied] = React.useState(false);
  const copy = async () => {
    if (await copyText(v.payload)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } else {
      toast.error("复制失败");
    }
  };
  return (
    <div className="group flex items-center gap-3 border-b border-border/40 px-3 py-2 last:border-0 hover:bg-muted/30">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="text-xs font-medium text-foreground">{v.technique}</span>
          {v.note && <span className="truncate text-[11px] text-muted-foreground">{v.note}</span>}
        </div>
        <code className="mt-0.5 block break-all font-mono text-xs text-primary/90">{v.payload}</code>
      </div>
      <Button
        size="icon"
        variant="ghost"
        className="size-7 shrink-0 opacity-0 transition-opacity group-hover:opacity-100"
        onClick={copy}
      >
        {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
      </Button>
    </div>
  );
}

export default function PayloadLabPage() {
  const [input, setInput] = React.useState("' OR 1=1-- -");
  const [ctx, setCtx] = React.useState<string>("auto");
  const [variants, setVariants] = React.useState<PayloadVariant[]>([]);
  const [busy, setBusy] = React.useState(false);
  const [ran, setRan] = React.useState(false);

  const run = React.useCallback(async () => {
    const payload = input.trim();
    if (!payload) {
      toast.error("请输入 payload");
      return;
    }
    setBusy(true);
    try {
      const r = await api.payloadMutate(payload, ctx === "auto" ? undefined : ctx);
      setVariants(r.variants ?? []);
      setRan(true);
    } catch (e) {
      toast.error(`变异失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }, [input, ctx]);

  const groups = React.useMemo(() => {
    const m = new Map<string, PayloadVariant[]>();
    for (const v of variants) {
      const g = m.get(v.group) ?? [];
      g.push(v);
      m.set(v.group, g);
    }
    return [...m.entries()];
  }, [variants]);

  const copyAll = async () => {
    if (variants.length === 0) return;
    if (await copyText(variants.map((v) => v.payload).join("\n"))) toast.success(`已复制 ${variants.length} 条`);
    else toast.error("复制失败");
  };

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
            <Beaker className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">Payload 实验室</h1>
            <p className="text-xs text-muted-foreground">
              把一条 payload 变异成一组绕过变体 —— 编码、大小写、空白、注释，全本地确定性生成。
            </p>
          </div>
        </div>
      </div>

      {/* input */}
      <div className="vx-glass rounded-xl border border-border/60 p-4">
        <Textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="输入原始 payload，例如  ' OR 1=1-- -"
          className="min-h-20 resize-y font-mono text-sm"
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === "Enter") run();
          }}
        />
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <div className="flex flex-wrap gap-1">
            {CONTEXTS.map((c) => (
              <button
                key={c.id}
                type="button"
                onClick={() => setCtx(c.id)}
                className={cn(
                  "rounded-md border px-2.5 py-1 text-xs transition-colors",
                  ctx === c.id
                    ? "border-primary/50 bg-primary/10 text-primary"
                    : "border-border/60 text-muted-foreground hover:text-foreground",
                )}
              >
                {c.label}
              </button>
            ))}
          </div>
          <div className="ml-auto flex items-center gap-2">
            {variants.length > 0 && (
              <Button variant="outline" size="sm" onClick={copyAll}>
                <Copy className="size-3.5" /> 复制全部
              </Button>
            )}
            <Button size="sm" onClick={run} disabled={busy}>
              <Wand2 className={cn("size-3.5", busy && "animate-spin")} /> 变异
            </Button>
          </div>
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
          <span>示例：</span>
          {SAMPLES.map((s) => (
            <button
              key={s}
              type="button"
              onClick={() => setInput(s)}
              className="rounded border border-border/50 px-1.5 py-0.5 font-mono hover:border-border hover:text-foreground"
            >
              {s}
            </button>
          ))}
        </div>
      </div>

      {/* output */}
      {ran && variants.length === 0 ? (
        <div className="vx-glass flex flex-col items-center justify-center gap-2 rounded-xl border border-border/60 py-12 text-center">
          <Beaker className="size-8 text-muted-foreground/40" />
          <p className="text-sm text-muted-foreground">没有生成变体</p>
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          {groups.map(([group, items], gi) => (
            <div
              key={group}
              className="vx-glass vx-reveal overflow-hidden rounded-xl border border-border/60"
              style={{ "--i": gi } as React.CSSProperties}
            >
              <div className="flex items-center justify-between border-b border-border/60 px-3 py-2">
                <h3 className="text-sm font-medium">{group}</h3>
                <span className="text-[11px] text-muted-foreground">{items.length} 条</span>
              </div>
              <div>
                {items.map((v, i) => (
                  <VariantRow key={`${v.technique}-${i}`} v={v} />
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
