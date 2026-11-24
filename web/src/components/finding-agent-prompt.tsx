"use client";

import * as React from "react";

import { ChevronDownIcon, SparklesIcon } from "lucide-react";

import { CopyButton } from "@/components/copy-button";
import { Card, CardContent } from "@/components/ui/card";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { Finding } from "@/lib/types";

const SEVERITY_ZH: Record<string, string> = {
  critical: "严重",
  high: "高危",
  medium: "中危",
  low: "低危",
  info: "信息",
};

// capRunes 按「字符数」截断，和后端 buildFindingAgentPrompt 的口径保持一致，
// 避免把体积很大的 report / evidence 整个塞进提示词导致不可用。
function capRunes(value: string | null | undefined, max: number): string {
  const s = (value ?? "").trim();
  const chars = Array.from(s);
  if (chars.length > max) {
    return `${chars.slice(0, max).join("")}\n…（内容较长，此处已截断，请以完整细节为准）`;
  }
  return s;
}

// buildAgentPrompt 与后端 server/finding_share.go buildFindingAgentPrompt 的模板保持一致。
// shareUrl 存在时追加只读链接，让 agent 能抓到完整的请求/响应原文。
function buildAgentPrompt(finding: Finding, shareUrl?: string): string {
  const title = finding.name?.trim() || finding.vulnclass?.trim() || `Finding #${finding.id}`;
  const sev = (finding.severity ?? "").trim().toLowerCase();
  const sevZH = SEVERITY_ZH[sev] || finding.severity || "";
  const trafficCount = finding.traffic_count ?? 0;

  const lines: string[] = [];
  lines.push(
    "你是一名资深渗透测试与漏洞分析助手。请接手下面这条漏洞，继续读取并深入分析它：核实真实可利用性，产出可直接执行的利用链 / PoC，并给出修复建议。",
    "",
    "== 漏洞 ==",
    `标题：${title}`,
    `严重等级：${sevZH}`,
  );
  if (finding.vulnclass?.trim()) lines.push(`类别：${finding.vulnclass.trim()}`);
  if (finding.status?.trim()) lines.push(`状态：${finding.status.trim()}`);
  lines.push(`漏洞 ID：#${finding.id}`);

  const summary = capRunes(finding.summary, 2000);
  if (summary) lines.push("", "== 概述 ==", summary);
  const evidence = capRunes(finding.evidence, 4000);
  if (evidence) lines.push("", "== 证据 / PoC ==", evidence);
  const report = capRunes(finding.report, 8000);
  if (report) lines.push("", "== 详细报告 ==", report);

  if (trafficCount > 0) {
    lines.push(
      "",
      "== 关联流量 ==",
      shareUrl
        ? `本漏洞关联 ${trafficCount} 条流量证据，完整的请求与响应原文见此只读链接（可直接抓取）：${shareUrl}`
        : `本漏洞关联 ${trafficCount} 条流量证据（请求 / 响应原文），请结合这些原文一并分析。`,
    );
  }

  lines.push(
    "",
    "== 你的任务 ==",
    "1. 复核该漏洞是否真实可利用，指出触发前置条件、受影响范围与业务影响。",
    "2. 给出可直接执行的利用步骤 / PoC（含具体请求、参数与预期响应）。",
    "3. 评估可否借此横向移动、提升权限或扩大数据可达面，并给出下一步探测方向。",
    "4. 给出修复建议与复测验证方法。",
    "请用中文输出，结论先行，再给依据与步骤。",
  );
  return lines.join("\n");
}

// FindingAgentPrompt —— 可一键复制、带展开/收起动效的「Agent 分析提示词」文本框。
// 复制后可直接丢给任意 agent / LLM，让它接手继续分析该漏洞。
export function FindingAgentPrompt({ finding }: { finding: Finding }) {
  const [open, setOpen] = React.useState(false);
  const [shareUrl, setShareUrl] = React.useState<string | undefined>(undefined);

  const findingKey = finding.finding_id ?? finding.id;

  // 若该漏洞已存在只读分享链接，把它拼进提示词，让 agent 能抓到完整原文。best-effort。
  React.useEffect(() => {
    let alive = true;
    if (!findingKey) return;
    api
      .findingShare(String(findingKey))
      .then((s) => {
        if (!alive || !s?.shared) return;
        const origin = typeof window !== "undefined" ? window.location.origin : "";
        setShareUrl(s.path ? origin + s.path : (s.url ?? undefined));
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [findingKey]);

  const prompt = React.useMemo(() => buildAgentPrompt(finding, shareUrl), [finding, shareUrl]);

  return (
    <Card className="border-emerald-500/20 bg-emerald-500/[0.03]">
      <CardContent className="p-4">
        <div className="flex items-start justify-between gap-3">
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            aria-expanded={open}
            className="group flex min-w-0 items-start gap-2.5 text-left"
          >
            <span className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-lg bg-emerald-500/10 text-emerald-400">
              <SparklesIcon className="size-4" />
            </span>
            <span className="min-w-0">
              <span className="flex items-center gap-1.5 text-sm font-semibold">
                Agent 分析提示词
                <ChevronDownIcon
                  className={cn("size-4 text-muted-foreground transition-transform duration-300", open && "rotate-180")}
                />
              </span>
              <span className="mt-0.5 block text-xs text-muted-foreground">
                一键复制后丢给任意 agent / LLM，让它继续读取并深入分析此漏洞
              </span>
            </span>
          </button>
          <CopyButton text={prompt} successMessage="已复制提示词" label="复制" className="h-7 shrink-0" />
        </div>

        {/* 展开/收起动效：grid-rows 0fr↔1fr，高度平滑过渡，尊重 reduced-motion。 */}
        <div
          className={cn(
            "grid transition-[grid-template-rows] duration-300 ease-out motion-reduce:transition-none",
            open ? "grid-rows-[1fr]" : "grid-rows-[0fr]",
          )}
        >
          <div className="min-h-0 overflow-hidden">
            <pre className="mt-3 max-h-[440px] overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-xs whitespace-pre-wrap">
              {prompt}
            </pre>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
