"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import {
  ArrowLeftIcon,
  ArrowUpRightIcon,
  CopyIcon,
  ExternalLinkIcon,
  RefreshCwIcon,
  Share2Icon,
  ShieldAlertIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { CopyButton } from "@/components/copy-button";
import { FindingRetestPanel } from "@/components/finding-retest-panel";
import { FindingEnrichmentPanel } from "@/components/finding-enrichment-panel";
import { FindingTrafficPanel } from "@/components/finding-traffic-panel";
import { FindingEvidencePanel } from "@/components/finding-evidence-panel";
import { Markdown } from "@/components/markdown";
import { StatusBadge } from "@/components/status-badge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { statusMeta } from "@/lib/status";
import type {
  Finding,
  FindingMergeCandidate,
  FindingStatus,
  FindingTokenCost,
  FindingUpdate,
  Severity,
  TaskShare,
} from "@/lib/types";

import { FindingAgentPrompt } from "@/components/finding-agent-prompt";
import { FindingAdvicePanel } from "@/components/finding-advice-panel";
import { FindingPoCPanel } from "@/components/finding-poc-panel";
import { FindingFPBanner } from "@/components/finding-fp-banner";
import { FindingLineageView } from "./lineage";

const SEVERITIES: Severity[] = ["critical", "high", "medium", "low"];
const FINDING_STATUSES: FindingStatus[] = [
  "pending",
  "in_progress",
  "confirmed",
  "resolved",
  "fixed",
  "false_positive",
  "ignored",
  "duplicate",
  "risk_accepted",
];

function fmtTime(ts: string) {
  return new Date(ts).toLocaleString("zh-CN");
}

// FieldRow is one label/value line in the right-hand status panel.
function FieldRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 py-2.5">
      <span className="shrink-0 pt-0.5 text-xs text-muted-foreground">{label}</span>
      <div className="flex min-w-0 flex-col items-end gap-1 text-right text-sm">{children}</div>
    </div>
  );
}

function FindingUpdatesPanel({ findingId }: { findingId: string }) {
  const [items, setItems] = React.useState<FindingUpdate[]>([]);
  const [loaded, setLoaded] = React.useState(false);
  React.useEffect(() => {
    let active = true;
    api
      .findingUpdates(findingId)
      .then((rows) => {
        if (active) setItems(rows);
      })
      .catch(() => {
        if (active) setItems([]);
      })
      .finally(() => {
        if (active) setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [findingId]);
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-sm">发现与证据时间线</CardTitle>
      </CardHeader>
      <CardContent>
        {!loaded ? (
          <p className="text-sm text-muted-foreground">正在读取记录…</p>
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground">暂无历史记录。</p>
        ) : (
          <ol className="space-y-4">
            {items.map((item) => (
              <li key={item.id} className="border-l-2 border-border pl-4">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                  <Badge variant="outline">
                    {item.kind === "initial" ? "首次发现" : item.kind === "manual_merge" ? "人工合并来源" : "补充证据"}
                  </Badge>
                  <span>{fmtTime(item.created_at)}</span>
                  {item.worker && <span>记录者：{item.worker}</span>}
                  {item.source_finding_id && <span>来源漏洞 #{item.source_finding_id}</span>}
                  {item.intent_id && <span>意图 #{item.intent_id}</span>}
                </div>
                {item.summary && <p className="mt-2 text-sm font-medium">{item.summary}</p>}
                {item.evidence && (
                  <pre className="mt-2 max-h-56 overflow-auto rounded-md bg-muted p-3 font-mono text-xs whitespace-pre-wrap">
                    {item.evidence}
                  </pre>
                )}
                {(item.asset_ids.length > 0 || item.traffic_ids.length > 0) && (
                  <p className="mt-2 text-xs text-muted-foreground">
                    {item.asset_ids.length > 0 && `资产 ${item.asset_ids.map((id) => `#${id}`).join(", ")}`}
                    {item.asset_ids.length > 0 && item.traffic_ids.length > 0 && " · "}
                    {item.traffic_ids.length > 0 && `关联流量 ${item.traffic_ids.length} 条`}
                  </p>
                )}
              </li>
            ))}
          </ol>
        )}
      </CardContent>
    </Card>
  );
}

function FindingTokenCostPanel({ findingId }: { findingId: string }) {
  const [cost, setCost] = React.useState<FindingTokenCost | null>(null);
  const [note, setNote] = React.useState("");
  const [error, setError] = React.useState("");
  const [loaded, setLoaded] = React.useState(false);
  React.useEffect(() => {
    let active = true;
    api
      .findingTokenCosts(findingId)
      .then((result) => {
        if (active) {
          setCost(result.cost);
          setNote(result.note);
        }
      })
      .catch(() => {
        if (active) {
          setCost(null);
          setError("加载 Token 归因统计失败。");
        }
      })
      .finally(() => {
        if (active) setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, [findingId]);
  const fmt = (value: number) => Math.round(value).toLocaleString("zh-CN");
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-sm">漏洞发现成本（Token）</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {!loaded ? (
          <p className="text-sm text-muted-foreground">正在汇总意图用量…</p>
        ) : error ? (
          <p className="text-sm text-destructive">{error}</p>
        ) : !cost || cost.intent_count === 0 ? (
          <p className="text-sm text-muted-foreground">暂无可归因到发现意图的用量记录。</p>
        ) : (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div>
              <div className="text-xs text-muted-foreground">总计</div>
              <div className="font-mono text-sm tabular-nums">{fmt(cost.input_tokens + cost.output_tokens)}</div>
            </div>
            <div>
              <div className="text-xs text-muted-foreground">输入</div>
              <div className="font-mono text-sm tabular-nums">{fmt(cost.input_tokens)}</div>
            </div>
            <div>
              <div className="text-xs text-muted-foreground">输出</div>
              <div className="font-mono text-sm tabular-nums">{fmt(cost.output_tokens)}</div>
            </div>
            <div>
              <div className="text-xs text-muted-foreground">缓存读取（输入子集）</div>
              <div className="font-mono text-sm tabular-nums">{fmt(cost.cache_read_tokens)}</div>
            </div>
          </div>
        )}
        {note && <p className="text-xs text-muted-foreground">{note}</p>}
      </CardContent>
    </Card>
  );
}

function FindingMergePanel({ findingId, onMerged }: { findingId: string; onMerged: () => void }) {
  const [items, setItems] = React.useState<FindingMergeCandidate[]>([]);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [reason, setReason] = React.useState("");
  const [loaded, setLoaded] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const load = React.useCallback(() => {
    setLoaded(false);
    api
      .findingMergeCandidates(findingId)
      .then((rows) => setItems(rows))
      .catch(() => setItems([]))
      .finally(() => setLoaded(true));
  }, [findingId]);
  React.useEffect(() => {
    load();
  }, [load]);
  const merge = async () => {
    if (selected.size === 0 || saving) return;
    setSaving(true);
    try {
      await api.mergeFindings(findingId, Array.from(selected), reason.trim());
      toast.success(`已将 ${selected.size} 条记录并入当前漏洞，源记录保留为重复项`);
      setSelected(new Set());
      setReason("");
      onMerged();
      load();
    } catch (error) {
      toast.error("合并失败：" + (error as Error).message);
    } finally {
      setSaving(false);
    }
  };
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-sm">疑似重复记录</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {!loaded ? (
          <p className="text-sm text-muted-foreground">正在检查同任务记录…</p>
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground">没有找到需要人工复核的候选项。</p>
        ) : (
          <>
            <p className="text-xs text-muted-foreground">
              系统只按名称/类别或类别/资产交集提出建议；请核对后手动选择。源记录会保留并标记为“重复”，证据和流量迁移到当前漏洞。
            </p>
            <div className="space-y-2">
              {items.map(({ finding: candidate, reason: matchReason }) => (
                <label key={candidate.id} className="flex cursor-pointer items-start gap-3 rounded-md border p-3">
                  <Checkbox
                    checked={selected.has(candidate.id)}
                    onCheckedChange={(checked) =>
                      setSelected((prev) => {
                        const next = new Set(prev);
                        if (checked === true) next.add(candidate.id);
                        else next.delete(candidate.id);
                        return next;
                      })
                    }
                  />
                  <span className="min-w-0 flex-1">
                    <span className="flex flex-wrap items-center gap-2 text-sm font-medium">
                      {candidate.name || candidate.vulnclass}
                      <Badge variant="outline">#{candidate.id}</Badge>
                      <StatusBadge domain="severity" value={candidate.severity} />
                    </span>
                    <span className="mt-1 block text-xs text-muted-foreground">
                      {matchReason} · {candidate.summary || "（无摘要）"}
                    </span>
                  </span>
                </label>
              ))}
            </div>
            <Textarea
              value={reason}
              onChange={(event) => setReason(event.target.value)}
              placeholder="合并理由（可选），会保存在证据时间线中"
              rows={2}
            />
            <Button variant="outline" onClick={merge} disabled={selected.size === 0 || saving}>
              {saving ? "正在合并…" : `将所选 ${selected.size} 条并入当前漏洞`}
            </Button>
          </>
        )}
      </CardContent>
    </Card>
  );
}

// 单漏洞只读分享：生成一个带 token 的公开链接，打开即展示该漏洞完整细节
// （概述 / 证据 / 详细报告 / 每条关联流量的请求与响应原文）。链接只读、仅此一条、可撤销。
function FindingShareControl({ findingId }: { findingId: string }) {
  const [open, setOpen] = React.useState(false);
  const [share, setShare] = React.useState<TaskShare | null>(null);
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    if (!open || !findingId) return;
    api
      .findingShare(findingId)
      .then(setShare)
      .catch((e) => toast.error(`读取分享状态失败：${(e as Error).message}`));
  }, [open, findingId]);

  async function mint() {
    setBusy(true);
    try {
      setShare(await api.findingShareCreate(findingId));
      toast.success("已生成分享链接");
    } catch (e) {
      toast.error(`生成失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }
  async function revoke() {
    setBusy(true);
    try {
      setShare(await api.findingShareRevoke(findingId));
      toast.success("链接已撤销");
    } catch (e) {
      toast.error(`撤销失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }
  async function copy(text?: string) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      toast.success("已复制");
    } catch {
      toast.error("复制失败，请手动选择");
    }
  }

  // 后端看到的 Host 常是反代回源地址，拼出的绝对 URL 不可达；用浏览器真实 origin + 根相对 path。
  const shareOrigin = typeof window !== "undefined" ? window.location.origin : "";
  const viewUrl = share?.path ? shareOrigin + share.path : (share?.url ?? "");

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="outline" className="h-7">
          <Share2Icon /> 分享
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>分享此漏洞</DialogTitle>
          <DialogDescription>
            生成一个只读公开链接，任何拿到链接的人打开即可查看该漏洞的完整细节：概述、证据、详细报告，以及每条关联流量的
            <strong>请求与响应原文</strong>。链接仅限这一条漏洞、可随时撤销。
          </DialogDescription>
        </DialogHeader>
        {share?.shared ? (
          <div className="flex flex-col gap-4">
            <div className="flex items-center gap-2">
              <Input readOnly value={viewUrl} onFocus={(e) => e.currentTarget.select()} />
              <Button size="icon-sm" variant="outline" onClick={() => copy(viewUrl)} aria-label="复制链接">
                <CopyIcon />
              </Button>
              <Button asChild size="icon-sm" variant="outline" aria-label="打开链接">
                <a href={viewUrl} target="_blank" rel="noreferrer">
                  <ExternalLinkIcon />
                </a>
              </Button>
            </div>
            <div className="flex items-center justify-end gap-2">
              <Button size="sm" variant="outline" onClick={() => void mint()} disabled={busy}>
                <RefreshCwIcon /> 轮换
              </Button>
              <Button size="sm" variant="destructive" onClick={() => void revoke()} disabled={busy}>
                <Trash2Icon /> 撤销
              </Button>
            </div>
          </div>
        ) : (
          <DialogFooter>
            <Button onClick={() => void mint()} disabled={busy}>
              {busy ? <Spinner /> : <Share2Icon />} 生成链接
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}

function FindingDetailInner() {
  const searchParams = useSearchParams();
  const id = searchParams.get("id") ?? "";
  const contextTaskId = searchParams.get("context_task") ?? "";
  const [finding, setFinding] = React.useState<Finding | null>(null);
  const [loaded, setLoaded] = React.useState(false);
  const [tab, setTab] = React.useState("overview");
  const [timelineRevision, setTimelineRevision] = React.useState(0);

  const load = React.useCallback(() => {
    if (!id) {
      setLoaded(true);
      return;
    }
    api
      .getFinding(id, contextTaskId || undefined)
      .then((f) => setFinding(f))
      .catch(() => setFinding(null))
      .finally(() => setLoaded(true));
  }, [contextTaskId, id]);
  React.useEffect(() => {
    load();
  }, [load]);

  const changeSeverity = React.useCallback(
    async (next: Severity) => {
      if (!finding || finding.inherited || next === finding.severity) return;
      const prev = finding.severity;
      setFinding({ ...finding, severity: next });
      try {
        const updated = await api.setFindingSeverity(id, next);
        setFinding(updated);
        toast.success(`严重等级已改为「${statusMeta("severity", next).label}」`);
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, severity: prev } : cur));
        toast.error("更新失败：" + (e as Error).message);
      }
    },
    [finding, id],
  );

  const changeStatus = React.useCallback(
    async (next: FindingStatus) => {
      if (!finding || finding.inherited || next === finding.status) return;
      const prev = finding.status;
      setFinding({ ...finding, status: next });
      try {
        const updated = await api.setFindingStatus(id, next);
        setFinding(updated);
        toast.success(`处理状态已改为「${statusMeta("finding", next).label}」`);
      } catch (e) {
        setFinding((cur) => (cur ? { ...cur, status: prev } : cur));
        toast.error("更新失败：" + (e as Error).message);
      }
    },
    [finding, id],
  );

  if (!finding) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-10 text-center">
        <p className="text-muted-foreground">{loaded ? `未找到发现 ${id}` : "加载中…"}</p>
        {loaded && (
          <Button asChild variant="outline">
            <Link href="/function/findings">
              <ArrowLeftIcon /> 返回发现列表
            </Link>
          </Button>
        )}
      </div>
    );
  }

  const title = finding.name || finding.vulnclass || "未分类";

  return (
    <Tabs value={tab} onValueChange={setTab} className="flex flex-1 flex-col gap-0">
      {/* share-control-anchor */}
      {/* Sticky header */}
      <header className="sticky top-0 z-10 flex flex-col gap-2 border-b bg-background/95 px-4 py-2.5 backdrop-blur lg:px-6">
        <div className="flex flex-wrap items-center gap-2">
          <SidebarTrigger className="-ml-1" />
          <Button asChild variant="ghost" size="icon" className="size-7">
            <Link href="/function/findings">
              <ArrowLeftIcon />
            </Link>
          </Button>
          <ShieldAlertIcon className="size-4 text-muted-foreground" />
          <h1 className="max-w-md truncate text-sm font-semibold" title={title}>
            {title}
          </h1>
          <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">#{finding.id}</code>
          <Separator orientation="vertical" className="mx-1 h-4" />
          <StatusBadge domain="severity" value={finding.severity} dot />
          <StatusBadge domain="finding" value={finding.status} dot />
          {finding.inherited && finding.source_task_id && (
            <Badge variant="outline">来源任务 #{finding.source_task_id} · 只读</Badge>
          )}
          {finding.status === "duplicate" && finding.merged_into_id && (
            <Button asChild size="sm" variant="outline" className="h-7">
              <Link href={`/function/findings/detail?id=${finding.merged_into_id}`}>
                已合并至漏洞 #{finding.merged_into_id}
              </Link>
            </Button>
          )}
          <div className="ml-auto">
            <FindingShareControl findingId={finding.finding_id ?? finding.id} />
          </div>
        </div>
        <TabsList>
          <TabsTrigger value="overview">概览</TabsTrigger>
          <TabsTrigger value="lineage">链路图</TabsTrigger>
          <TabsTrigger value="advice">修复建议</TabsTrigger>
          <TabsTrigger value="poc">复现脚本</TabsTrigger>
        </TabsList>
      </header>

      {/* Tab content */}
      <div className="flex-1 p-4 lg:p-6">
        {/* 概览：左（摘要 + 证据）/ 右（状态区） */}
        <TabsContent value="overview" className="mt-0">
          <div className="grid gap-4 lg:grid-cols-3">
            {/* 左栏 */}
            <div className="flex flex-col gap-4 lg:col-span-2">
              {!finding.inherited && <FindingFPBanner findingId={id} status={finding.status} />}
              <FindingAgentPrompt finding={finding} />
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">摘要</CardTitle>
                </CardHeader>
                <CardContent>
                  <p className="text-sm leading-relaxed whitespace-pre-wrap">{finding.summary || "（无摘要）"}</p>
                </CardContent>
              </Card>
              <FindingRetestPanel key={id} findingId={id} readOnly={finding.inherited} onCompleted={load} />
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">证据 / PoC</CardTitle>
                </CardHeader>
                <CardContent>
                  {finding.evidence ? (
                    <pre className="max-h-[46vh] overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-xs whitespace-pre-wrap">
                      {finding.evidence}
                    </pre>
                  ) : (
                    <p className="text-sm text-muted-foreground">（无证据）</p>
                  )}
                </CardContent>
              </Card>
              <FindingTokenCostPanel findingId={finding.finding_id || finding.id} />
              <FindingUpdatesPanel
                key={`updates-${id}-${timelineRevision}`}
                findingId={finding.finding_id ?? finding.id}
              />
              {!finding.inherited && finding.task_id && finding.status !== "duplicate" && (
                <FindingMergePanel
                  key={`merge-${id}`}
                  findingId={finding.finding_id ?? finding.id}
                  onMerged={() => {
                    load();
                    setTimelineRevision((n) => n + 1);
                  }}
                />
              )}
              <FindingEvidencePanel key={`evidence-${id}`} findingId={id} readOnly={finding.inherited} />
              <FindingTrafficPanel
                key={id}
                findingId={id}
                contextTask={contextTaskId || undefined}
                readOnly={finding.inherited}
                onChanged={load}
              />
              <FindingEnrichmentPanel key={`enrichment-${id}`} finding={finding} readOnly={finding.inherited} />
              {/* 证据下方：详细报告(Markdown 渲染) */}
              <Card>
                <CardHeader className="flex-row items-center justify-between">
                  <CardTitle className="text-sm">详细报告</CardTitle>
                  {finding.report && <CopyButton text={finding.report} successMessage="已复制详细报告" />}
                </CardHeader>
                <CardContent>
                  {finding.report_stale ? (
                    <Alert>
                      <AlertDescription>流量证据已变更，详细报告待更新。</AlertDescription>
                    </Alert>
                  ) : null}
                  {finding.report ? (
                    <Markdown text={finding.report} />
                  ) : (
                    <p className="text-sm text-muted-foreground">暂无详细报告。</p>
                  )}
                </CardContent>
              </Card>
            </div>

            {/* 右栏：状态区 */}
            <Card className="h-fit lg:sticky lg:top-24">
              <CardHeader>
                <CardTitle className="text-sm">状态</CardTitle>
              </CardHeader>
              <CardContent className="divide-y">
                {/* 漏洞 ID */}
                <FieldRow label="漏洞 ID">
                  <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
                    #{finding.id}
                  </code>
                </FieldRow>

                {/* 严重等级 */}
                <FieldRow label="严重等级">
                  {finding.inherited ? (
                    <StatusBadge domain="severity" value={finding.severity} dot />
                  ) : (
                    <Select value={finding.severity} onValueChange={(v) => changeSeverity(v as Severity)}>
                      <SelectTrigger size="sm" className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0">
                        <StatusBadge domain="severity" value={finding.severity} dot />
                      </SelectTrigger>
                      <SelectContent position="popper" align="end">
                        <SelectGroup>
                          {SEVERITIES.map((sv) => (
                            <SelectItem key={sv} value={sv}>
                              {statusMeta("severity", sv).label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  )}
                </FieldRow>

                {/* 处理状态 */}
                <FieldRow label="处理状态">
                  {finding.inherited ? (
                    <StatusBadge domain="finding" value={finding.status} dot />
                  ) : (
                    <Select value={finding.status} onValueChange={(v) => changeStatus(v as FindingStatus)}>
                      <SelectTrigger size="sm" className="h-7 w-auto border-none px-1 shadow-none focus-visible:ring-0">
                        <StatusBadge domain="finding" value={finding.status} dot />
                      </SelectTrigger>
                      <SelectContent position="popper" align="end">
                        <SelectGroup>
                          {FINDING_STATUSES.map((st) => (
                            <SelectItem key={st} value={st}>
                              {statusMeta("finding", st).label}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  )}
                </FieldRow>

                {/* 漏洞类型 */}
                <FieldRow label="漏洞类型">
                  {finding.vulnclass ? (
                    <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{finding.vulnclass}</code>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>

                {/* 涉及资产 */}
                <FieldRow label="涉及资产">
                  {finding.assets && finding.assets.length > 0 ? (
                    <div className="flex flex-wrap justify-end gap-1">
                      {finding.assets.map((a) => (
                        <code
                          key={a.id}
                          className="max-w-[16rem] truncate rounded bg-muted px-1.5 py-0.5 font-mono text-xs"
                          title={`${a.type} · ${a.label}`}
                        >
                          {a.label}
                        </code>
                      ))}
                    </div>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </FieldRow>

                {/* 所属任务 */}
                <FieldRow label="所属任务">
                  {finding.task_id ? (
                    <Link
                      href={`/function/tasks/detail?id=${finding.task_id}`}
                      className="inline-flex max-w-[16rem] items-center gap-1 text-primary hover:underline"
                      title={finding.task_description}
                    >
                      <span className="truncate">{finding.task_description || `#${finding.task_id}`}</span>
                      <ArrowUpRightIcon className="size-3 shrink-0" />
                    </Link>
                  ) : (
                    <span className="text-muted-foreground">—（任务已删除）</span>
                  )}
                </FieldRow>

                {/* 发现时间 */}
                <FieldRow label="发现时间">
                  <span className="tabular-nums">{fmtTime(finding.ts)}</span>
                </FieldRow>
              </CardContent>
            </Card>
          </div>
        </TabsContent>

        {/* 链路图：从任务初始节点回溯到本漏洞节点的攻击链路 */}
        <TabsContent value="lineage" className="mt-0">
          <FindingLineageView findingId={finding.id} />
        </TabsContent>

        {/* 修复建议：RAG 联动，自动从知识库拉相关 playbook */}
        <TabsContent value="advice" className="mt-0">
          <FindingAdvicePanel findingId={finding.id} />
        </TabsContent>
        <TabsContent value="poc" className="mt-0">
          <FindingPoCPanel findingId={finding.id} />
        </TabsContent>
      </div>
    </Tabs>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function FindingDetailPage() {
  return (
    <React.Suspense fallback={null}>
      <FindingDetailInner />
    </React.Suspense>
  );
}
