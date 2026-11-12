"use client";

import * as React from "react";

import { Loader2Icon, SparklesIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { Finding, FindingEnrichment } from "@/lib/types";

export function FindingEnrichmentPanel({ finding, readOnly = false }: { finding: Finding; readOnly?: boolean }) {
  const [enrichment, setEnrichment] = React.useState<FindingEnrichment | null>(null);
  const [status, setStatus] = React.useState("idle");
  const [error, setError] = React.useState("");

  const refresh = React.useCallback(() => {
    api
      .findingEnrichment(finding.id)
      .then((result) => setEnrichment(result.enrichment))
      .catch(() => undefined);
    api
      .findingEnrichmentStatus(finding.id)
      .then((result) => {
        setStatus(result.status);
        setError(result.error ?? "");
        if (result.enrichment) setEnrichment(result.enrichment as FindingEnrichment);
      })
      .catch(() => undefined);
  }, [finding.id]);

  React.useEffect(() => refresh(), [refresh]);
  React.useEffect(() => {
    if (status !== "analyzing") return;
    const timer = setInterval(refresh, 3000);
    return () => clearInterval(timer);
  }, [refresh, status]);

  async function analyze() {
    setError("");
    setStatus("analyzing");
    try {
      await api.enrichFinding(finding.id);
      toast.success("已开始 AI 漏洞分析");
      refresh();
    } catch (e) {
      setStatus("failed");
      setError((e as Error).message);
      toast.error(`启动分析失败：${(e as Error).message}`);
    }
  }

  const paragraphs = (label: string, items?: string[]) =>
    items?.length ? (
      <div className="space-y-1.5">
        <h4 className="text-xs font-medium text-muted-foreground">{label}</h4>
        <ul className="list-disc space-y-1 pl-5 text-sm leading-relaxed">
          {items.map((item, i) => <li key={`${i}-${item}`}>{item}</li>)}
        </ul>
      </div>
    ) : null;

  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between gap-3">
        <div className="space-y-1">
          <CardTitle className="text-sm">AI 漏洞分析</CardTitle>
          <CardDescription>结构化整理影响、风险、修复建议和 CVSS；原始证据保持不变。</CardDescription>
        </div>
        <Button size="sm" variant="outline" onClick={analyze} disabled={readOnly || status === "analyzing"}>
          {status === "analyzing" ? <Loader2Icon className="animate-spin" /> : <SparklesIcon />}
          {status === "analyzing" ? "分析中…" : enrichment ? "重新分析" : "开始分析"}
        </Button>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && <p className="text-sm text-destructive">{error}</p>}
        {enrichment ? (
          <>
            {enrichment.description?.length ? (
              <div className="space-y-1.5">
                <h4 className="text-xs font-medium text-muted-foreground">漏洞说明</h4>
                {enrichment.description.map((item, i) => <p key={i} className="text-sm leading-relaxed">{item}</p>)}
              </div>
            ) : null}
            {(enrichment.cvss_score > 0 || enrichment.cvss_vector) && (
              <div className="rounded-md border bg-muted/30 p-3 text-sm">
                <span className="font-medium">CVSS {enrichment.cvss_score ? enrichment.cvss_score.toFixed(1) : ""}</span>
                {enrichment.cvss_vector && <code className="ml-2 break-all text-xs text-muted-foreground">{enrichment.cvss_vector}</code>}
              </div>
            )}
            {paragraphs("风险分析", enrichment.risk_analysis)}
            {paragraphs("修复建议", enrichment.remediation)}
          </>
        ) : (
          <p className="text-sm text-muted-foreground">尚未生成结构化分析。确认漏洞后系统会自动尝试分析，也可手动启动。</p>
        )}
      </CardContent>
    </Card>
  );
}
