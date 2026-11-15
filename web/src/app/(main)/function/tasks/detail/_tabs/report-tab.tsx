"use client";

import * as React from "react";

import { CheckIcon, CopyIcon, DownloadIcon, FileTextIcon, Loader2Icon, SparklesIcon } from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import { copyText } from "@/lib/utils";
import type { ReportJob } from "@/lib/types";

export function ReportTab({ taskId }: { taskId: string }) {
  const [report, setReport] = React.useState<string>("");
  const [loading, setLoading] = React.useState(true);
  const [copied, setCopied] = React.useState(false);
  const [job, setJob] = React.useState<ReportJob>({ status: "idle" });
  const [audience, setAudience] = React.useState<"tech" | "exec">("tech");

  React.useEffect(() => {
    let active = true;
    setLoading(true);
    api
      .report(taskId, audience)
      .then((text) => active && setReport(text))
      .catch(() => active && setReport(""))
      .finally(() => active && setLoading(false));
    return () => {
      active = false;
    };
  }, [taskId, audience]);

  React.useEffect(() => {
    let active = true;
    api
      .reportStatus(taskId)
      .then((value) => active && setJob(value))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [taskId]);

  React.useEffect(() => {
    if (job.status !== "generating") return;
    const timer = setInterval(() => {
      api
        .reportStatus(taskId)
        .then((value) => {
          setJob(value);
          if (value.status === "failed") toast.error(`报告生成失败：${value.error ?? "未知错误"}`);
        })
        .catch(() => undefined);
    }, 5000);
    return () => clearInterval(timer);
  }, [job.status, taskId]);

  async function copy() {
    if (!report) return;
    if (await copyText(report)) {
      setCopied(true);
      toast.success("已复制 Markdown");
      setTimeout(() => setCopied(false), 1500);
    } else {
      toast.error("复制失败，请手动选择文本复制");
    }
  }

  async function generate() {
    setJob({ status: "generating" });
    try {
      setJob(await api.reportGenerate(taskId));
      toast.success("已开始生成交付报告");
    } catch (e) {
      const message = (e as Error).message;
      setJob({ status: "failed", error: message });
      toast.error(`报告生成失败：${message}`);
    }
  }

  async function download() {
    try {
      await api.reportDownload(taskId);
    } catch (e) {
      toast.error(`下载失败：${(e as Error).message}`);
    }
  }

  const generating = job.status === "generating";
  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <CardTitle className="flex items-center gap-2 text-sm">
            <FileTextIcon className="size-4" /> 渗透测试报告
          </CardTitle>
          <div className="inline-flex rounded-md border border-border/60 p-0.5 text-xs">
            {(
              [
                { id: "tech", label: "技术版" },
                { id: "exec", label: "管理层版" },
              ] as const
            ).map((o) => (
              <button
                key={o.id}
                type="button"
                onClick={() => setAudience(o.id)}
                className={
                  audience === o.id
                    ? "rounded bg-primary px-2.5 py-1 font-medium text-primary-foreground"
                    : "rounded px-2.5 py-1 text-muted-foreground hover:text-foreground"
                }
              >
                {o.label}
              </button>
            ))}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {job.status === "done" && (
            <Button size="sm" variant="outline" onClick={download}>
              <DownloadIcon /> 下载 DOCX
            </Button>
          )}
          <Button size="sm" onClick={generate} disabled={generating}>
            {generating ? <Loader2Icon className="animate-spin" /> : <SparklesIcon />}
            {generating ? "正在生成…" : job.status === "done" ? "重新生成 DOCX" : "生成交付 DOCX"}
          </Button>
          {report && (
            <Button size="sm" variant="outline" onClick={copy}>
              {copied ? <CheckIcon /> : <CopyIcon />} 复制 Markdown
            </Button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-xs text-muted-foreground">
          预览可在「技术版」（含复现与证据）与「管理层版」（风险优先、无技术细节）间切换。DOCX
          会整理任务范围、漏洞摘要、复现过程和证据，生成后可下载或从系统报告库管理。
        </p>
        {loading ? (
          <div className="flex flex-col items-center justify-center gap-2 rounded-md border border-dashed py-16 text-sm text-muted-foreground">
            <FileTextIcon className="size-8 opacity-40" /> 加载中…
          </div>
        ) : report ? (
          <div className="max-h-[60vh] overflow-auto rounded-md border bg-muted/20 p-4">
            <Markdown text={report} />
          </div>
        ) : (
          <div className="flex flex-col items-center justify-center gap-2 rounded-md border border-dashed py-16 text-sm text-muted-foreground">
            <FileTextIcon className="size-8 opacity-40" /> 暂无报告
          </div>
        )}
      </CardContent>
    </Card>
  );
}
