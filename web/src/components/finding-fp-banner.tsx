"use client";

import * as React from "react";

import { AlertTriangleIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { api } from "@/lib/api";
import type { FPSuggestion } from "@/lib/types";

const CONFIDENCE: Record<string, { label: string; cls: string }> = {
  high: { label: "高", cls: "border-amber-500/50 text-amber-600 dark:text-amber-400" },
  medium: { label: "中", cls: "border-amber-400/40 text-amber-600/90 dark:text-amber-400/90" },
  low: { label: "低", cls: "border-border/60 text-muted-foreground" },
};

// 误报学习提示条：当前漏洞命中历史被判误报的签名时提醒操作者复核，不自动改状态。
export function FindingFPBanner({ findingId, status }: { findingId: string; status: string }) {
  const [sugg, setSugg] = React.useState<FPSuggestion | null>(null);

  React.useEffect(() => {
    // 已经终结的状态（误报/忽略/重复/已修复等）不再提示。
    if (["false_positive", "ignored", "duplicate", "fixed", "resolved"].includes(status)) {
      setSugg(null);
      return;
    }
    let alive = true;
    api
      .findingFPSuggestion(findingId)
      .then((r) => alive && setSugg(r))
      .catch(() => alive && setSugg(null));
    return () => {
      alive = false;
    };
  }, [findingId, status]);

  if (!sugg?.match) return null;
  const conf = CONFIDENCE[sugg.confidence ?? "low"] ?? CONFIDENCE.low;

  return (
    <div className="vx-glass vx-reveal flex items-start gap-3 rounded-xl border border-amber-500/40 bg-amber-500/5 px-4 py-3">
      <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-amber-500" />
      <div className="min-w-0 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium">疑似误报 · 建议复核</span>
          <Badge variant="outline" className={`text-[10px] font-normal ${conf.cls}`}>
            置信度 {conf.label}
          </Badge>
          <Badge variant="outline" className="text-[10px] font-normal text-muted-foreground">
            历史误报 {sugg.hits ?? 0} 次
          </Badge>
        </div>
        <p className="text-xs leading-relaxed text-muted-foreground">{sugg.note}</p>
        {sugg.sample_name && (
          <p className="text-xs text-muted-foreground">
            参考样本：<span className="text-foreground/80">{sugg.sample_name}</span>
          </p>
        )}
        {sugg.reason && (
          <p className="text-xs text-muted-foreground">
            判误原因：<span className="text-foreground/80">{sugg.reason}</span>
          </p>
        )}
      </div>
    </div>
  );
}
