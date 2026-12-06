"use client";

import * as React from "react";

import { BugIcon } from "lucide-react";

import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

// 蜜罐虚标(UI 侧的「疑似蜜罐」标记):后端 honeydetect 静态签名命中后把
// honeypot_score/honeypot_evidence 落到 assets 表,资产 API 下发后由这里渲染。
//
// 处置档与 agent 侧 honeypotConfidence 保持一致:
//   >=0.9 → high   (高置信:红色)
//   >=0.6 → medium (中置信:琥珀色)
// 单信号只降级交互(被动/只读),不投递/不爆破/不利用;双信号才封锁方向。

export type HoneypotConfidence = "high" | "medium" | "low";

export function honeypotConfidence(score: number): HoneypotConfidence | null {
  if (!score || score <= 0) return null;
  if (score >= 0.9) return "high";
  if (score >= 0.6) return "medium";
  return "low";
}

const TONE: Record<HoneypotConfidence, string> = {
  high: "bg-red-500/15 text-red-700 dark:text-red-400",
  medium: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  low: "bg-slate-500/15 text-slate-600 dark:text-slate-400",
};

const LABEL: Record<HoneypotConfidence, string> = {
  high: "疑似蜜罐·高",
  medium: "疑似蜜罐·中",
  low: "疑似蜜罐·低",
};

export function HoneypotBadge({
  score,
  evidence,
  className,
}: {
  score?: number;
  evidence?: string[];
  className?: string;
}) {
  const conf = honeypotConfidence(score ?? 0);
  if (!conf) return null;
  const hits = (evidence ?? []).filter(Boolean);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          className={cn(
            "inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-semibold leading-none whitespace-nowrap",
            TONE[conf],
            className,
          )}
        >
          <BugIcon className="size-3" />
          {LABEL[conf]}
          <span className="tabular-nums opacity-70">{(score ?? 0).toFixed(2)}</span>
        </span>
      </TooltipTrigger>
      <TooltipContent side="top" className="max-w-xs flex-col items-start gap-1">
        <span className="font-semibold">静态签名命中(单信号)</span>
        <span>处置:降级交互 — 仅被动/只读观察,不投递载荷、不爆破、不利用。</span>
        {hits.length > 0 && (
          <span className="font-mono text-[10px] opacity-80">{hits.join("; ")}</span>
        )}
      </TooltipContent>
    </Tooltip>
  );
}
