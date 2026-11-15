"use client";

import * as React from "react";

import { BookOpenIcon, Check, Copy, Loader2Icon, SparklesIcon } from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type { FindingAdvice, KnowledgeHit } from "@/lib/types";
import { copyText } from "@/lib/utils";

const MODE_LABEL: Record<string, string> = {
  semantic: "语义检索",
  keyword: "关键词兜底",
  empty: "暂无命中",
};

export function FindingAdvicePanel({ findingId }: { findingId: string }) {
  const [advice, setAdvice] = React.useState<FindingAdvice | null>(null);
  const [status, setStatus] = React.useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = React.useState("");

  const refresh = React.useCallback(() => {
    setStatus("loading");
    setError("");
    api
      .findingAdvice(findingId)
      .then((result) => {
        setAdvice(result);
        setStatus("ready");
      })
      .catch((e) => {
        setError((e as Error).message);
        setStatus("error");
      });
  }, [findingId]);

  React.useEffect(() => refresh(), [refresh]);

  const hits = advice?.hits ?? [];

  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <SparklesIcon className="size-4 text-primary" />
            <h3 className="text-sm font-medium">修复建议</h3>
            {advice && (
              <Badge variant="outline" className="text-[10px] font-normal text-muted-foreground">
                {MODE_LABEL[advice.mode] ?? advice.mode}
              </Badge>
            )}
          </div>
          <p className="text-xs text-muted-foreground">依据漏洞特征自动检索知识库，给出最相关的修复参考与处置建议。</p>
        </div>
        <Button size="sm" variant="outline" onClick={refresh} disabled={status === "loading"}>
          {status === "loading" ? <Loader2Icon className="animate-spin" /> : <SparklesIcon />}
          {status === "loading" ? "检索中…" : "重新检索"}
        </Button>
      </div>

      {status === "error" && <p className="text-sm text-destructive">检索失败：{error}</p>}

      {status === "ready" && hits.length === 0 && (
        <div className="vx-glass flex flex-col items-center justify-center gap-2 rounded-xl border border-border/60 py-12 text-center">
          <BookOpenIcon className="size-8 text-muted-foreground/40" />
          <p className="text-sm text-muted-foreground">知识库中暂无相关参考，可在「知识库」页补充文档。</p>
        </div>
      )}

      <div className="flex flex-col gap-3">
        {hits.map((hit, i) => (
          <AdviceCard key={`${hit.doc_id}-${i}`} hit={hit} index={i} />
        ))}
      </div>
    </div>
  );
}

function AdviceCard({ hit, index }: { hit: KnowledgeHit; index: number }) {
  const [copied, setCopied] = React.useState(false);
  const copy = async () => {
    if (await copyText(hit.content)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } else {
      toast.error("复制失败");
    }
  };

  return (
    <div
      className="vx-glass vx-reveal overflow-hidden rounded-xl border border-border/60"
      style={{ "--i": index } as React.CSSProperties}
    >
      <div className="flex items-center justify-between gap-3 border-b border-border/60 px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="truncate text-sm font-medium">{hit.title}</span>
          {hit.category && (
            <Badge variant="secondary" className="shrink-0 text-[10px] font-normal">
              {hit.category}
            </Badge>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Badge variant="outline" className="text-[10px] font-normal text-muted-foreground">
            相关度 {(hit.score * 100).toFixed(0)}%
          </Badge>
          <Button size="icon" variant="ghost" className="size-7" onClick={copy}>
            {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
          </Button>
        </div>
      </div>
      <div className="px-3 py-2.5 text-sm leading-relaxed">
        <Markdown text={hit.content} />
      </div>
    </div>
  );
}
