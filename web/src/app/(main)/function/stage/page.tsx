"use client";

import * as React from "react";

import {
  CheckCircle2Icon,
  CopyIcon,
  FileUpIcon,
  HourglassIcon,
  PackageIcon,
  RefreshCwIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { StageEntry, StageStats } from "@/lib/types";
import { cn } from "@/lib/utils";

// 受管暂存(stage):worker 把生成好的工具/载荷投进平台暂存区,拿到一个随机
// token 的下载 URL 给目标机 curl/wget 拉取。目标机没有 JWT,所以走 /s/<token>/<name>。
//
// 边界(与后端 stage 包一致):
//   - 暂存只用于【向外投递工具】;战利品/凭据回流一律走会话读取 / evidence。
//   - 硬 TTL 到期自动销毁;one_shot 首次成功完整下载后即焚。
//   - "已被拉取"只说明目标取走了文件,不说明目标执行了它。

function fmtBytes(n: number): string {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

function fmtTime(iso: string): string {
  if (!iso) return "—";
  try {
    return new Date(iso).toLocaleString("zh-CN", {
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return iso;
  }
}

function remaining(iso: string): { text: string; expired: boolean; soon: boolean } {
  if (!iso) return { text: "—", expired: false, soon: false };
  const ms = new Date(iso).getTime() - Date.now();
  if (!Number.isFinite(ms)) return { text: "—", expired: false, soon: false };
  if (ms <= 0) return { text: "已过期", expired: true, soon: false };
  const mins = Math.floor(ms / 60000);
  if (mins < 1) return { text: "不足 1 分钟", expired: false, soon: true };
  if (mins < 60) return { text: `${mins} 分钟`, expired: false, soon: mins <= 5 };
  const hours = Math.floor(mins / 60);
  return { text: `${hours} 小时 ${mins % 60} 分`, expired: false, soon: false };
}

export default function StagePage() {
  const [entries, setEntries] = React.useState<StageEntry[]>([]);
  const [stats, setStats] = React.useState<StageStats | null>(null);
  const [taskFilter, setTaskFilter] = React.useState("");
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState("");

  // 新建投递:本地路径 → 暂存区,拿回可复制给目标机的 URL。
  const [path, setPath] = React.useState("");
  const [ttl, setTTL] = React.useState("15");
  const [oneShot, setOneShot] = React.useState(false);
  const [creating, setCreating] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const [list, st] = await Promise.all([api.stageEntries(taskFilter), api.stageStats()]);
      setEntries(list);
      setStats(st);
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取暂存台账失败");
    } finally {
      setLoading(false);
    }
  }, [taskFilter]);

  React.useEffect(() => {
    void load();
  }, [load]);

  // 有条目存活时轮询:目标机什么时候拉走了文件,人得看得见。
  React.useEffect(() => {
    if (entries.length === 0) return;
    const timer = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(timer);
  }, [entries.length, load]);

  const create = async () => {
    const p = path.trim();
    if (!p) {
      toast.error("填一个平台侧已有文件的绝对路径");
      return;
    }
    const n = Number(ttl);
    if (!Number.isFinite(n) || n <= 0) {
      toast.error("TTL 必须是正整数分钟");
      return;
    }
    setCreating(true);
    try {
      const e = await api.stageCreate({
        path: p,
        ttl_minutes: Math.min(120, Math.floor(n)),
        one_shot: oneShot,
        task_id: taskFilter || undefined,
      });
      toast.success("已投递到暂存区");
      setPath("");
      await load();
      // 复制 URL 方便直接粘给目标机
      try {
        await navigator.clipboard.writeText(e.url);
        toast.success("下载 URL 已复制到剪贴板");
      } catch {
        /* 剪贴板不可用时用户手动复制即可 */
      }
    } catch (e) {
      toast.error((e as Error)?.message || "投递失败");
    } finally {
      setCreating(false);
    }
  };

  const remove = async (e: StageEntry) => {
    if (!window.confirm(`销毁暂存条目 ${e.name}？目标机将无法再拉取。`)) return;
    try {
      await api.stageDelete(e.token);
      toast.success("已销毁");
      await load();
    } catch (err) {
      toast.error((err as Error)?.message || "销毁失败");
    }
  };

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("已复制");
    } catch {
      toast.error("复制失败，请手动选择");
    }
  };

  const statCards = [
    { label: "存活条目", value: stats?.entries ?? 0, icon: PackageIcon },
    { label: "占用空间", value: fmtBytes(stats?.bytes ?? 0), icon: FileUpIcon },
    { label: "已被拉取", value: stats?.downloaded ?? 0, icon: CheckCircle2Icon },
    { label: "已到期销毁", value: stats?.expired ?? 0, icon: HourglassIcon },
  ];

  return (
    <main className="space-y-6 p-4 lg:p-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <PackageIcon className="size-5 text-primary" />
            <h1 className="text-xl font-semibold">受管暂存</h1>
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            worker 把生成好的工具/载荷放进暂存区,拿到随机 token 的下载 URL 给目标机拉取。
            暂存只用于【向外投递工具】,战利品与凭据回流一律走会话读取。
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Input
            value={taskFilter}
            onChange={(e) => setTaskFilter(e.target.value.trim())}
            placeholder="按任务 ID 过滤"
            className="h-8 w-36 text-xs"
            aria-label="按任务 ID 过滤"
          />
          <Button variant="outline" size="sm" onClick={load} disabled={loading}>
            <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} /> 刷新
          </Button>
        </div>
      </header>

      {error && (
        <Card className="border-destructive/40 bg-destructive/5">
          <CardContent className="py-3 text-sm text-destructive">{error}</CardContent>
        </Card>
      )}

      {/* 概览 */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {statCards.map((s) => (
          <Card key={s.label}>
            <CardContent className="flex items-center justify-between py-3">
              <div>
                <div className="text-xs text-muted-foreground">{s.label}</div>
                <div className="mt-0.5 text-lg font-semibold tabular-nums">{s.value}</div>
              </div>
              <s.icon className="size-4 text-muted-foreground" />
            </CardContent>
          </Card>
        ))}
      </div>

      {/* 投递 */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <FileUpIcon className="size-4" /> 新建投递
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={path}
              onChange={(e) => setPath(e.target.value)}
              placeholder="平台侧文件绝对路径，如 D:\\payload\\tool.exe"
              className="min-w-[18rem] flex-1 font-mono text-xs"
              aria-label="文件路径"
            />
            <div className="flex items-center gap-1.5">
              <span className="text-xs text-muted-foreground">TTL</span>
              <Input
                value={ttl}
                onChange={(e) => setTTL(e.target.value)}
                className="w-16 text-xs"
                aria-label="TTL 分钟"
              />
              <span className="text-xs text-muted-foreground">分钟</span>
            </div>
            <div className="flex items-center gap-1.5">
              <Switch checked={oneShot} onCheckedChange={setOneShot} id="stage-oneshot" />
              <label htmlFor="stage-oneshot" className="text-xs text-muted-foreground">
                一次性即焚
              </label>
            </div>
            <Button size="sm" onClick={create} disabled={creating || !path.trim()}>
              投递
            </Button>
          </div>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            TTL 上限 120 分钟,到期自动销毁。一次性即焚 = 目标机首次完整下载后立刻销毁。
            投递后会把下载 URL 复制到剪贴板,目标机用 <code className="font-mono">curl/wget</code> 拉取。
          </p>
        </CardContent>
      </Card>

      {/* 台账 */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-base">
            投递台账
            <span className="tabular-nums text-xs font-normal text-muted-foreground">{entries.length}</span>
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          {entries.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted-foreground">
              暂存区是空的。worker 用 <code className="font-mono text-xs">stage_share</code>{" "}
              工具投递文件后会出现在这里。
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>文件</TableHead>
                  <TableHead>大小</TableHead>
                  <TableHead>剩余</TableHead>
                  <TableHead>拉取</TableHead>
                  <TableHead>下载 URL</TableHead>
                  <TableHead className="w-10" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {entries.map((e) => {
                  const rem = remaining(e.expires_at);
                  return (
                    <TableRow key={e.token}>
                      <TableCell className="max-w-[16rem]">
                        <div className="truncate font-mono text-xs" title={e.name}>
                          {e.name}
                        </div>
                        <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
                          <span className="font-mono">{e.token.slice(0, 8)}…</span>
                          {e.one_shot && <Badge variant="secondary" className="text-[9px]">即焚</Badge>}
                          {e.task_id && (
                            <span className="font-mono">task {e.task_id}</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="text-xs tabular-nums">{fmtBytes(e.size)}</TableCell>
                      <TableCell>
                        <span
                          className={cn(
                            "text-xs tabular-nums",
                            rem.expired
                              ? "text-destructive"
                              : rem.soon
                                ? "text-amber-600 dark:text-amber-400"
                                : "text-muted-foreground",
                          )}
                        >
                          {rem.text}
                        </span>
                      </TableCell>
                      <TableCell>
                        {e.hits > 0 ? (
                          <Badge
                            variant="secondary"
                            className="bg-emerald-500/15 text-[10px] text-emerald-700 dark:text-emerald-400"
                          >
                            {e.hits} 次 · {fmtBytes(e.bytes_served)}
                          </Badge>
                        ) : (
                          <span className="text-[11px] text-muted-foreground">未拉取</span>
                        )}
                      </TableCell>
                      <TableCell className="max-w-[18rem]">
                        <button
                          type="button"
                          onClick={() => copy(e.url)}
                          title="复制下载 URL"
                          className="inline-flex max-w-full items-center gap-1.5 rounded px-1 py-0.5 font-mono text-[10px] text-muted-foreground hover:bg-muted/50 hover:text-foreground"
                        >
                          <CopyIcon className="size-3 shrink-0" />
                          <span className="truncate">{e.url}</span>
                        </button>
                      </TableCell>
                      <TableCell>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => remove(e)}
                          aria-label={`销毁 ${e.name}`}
                        >
                          <Trash2Icon className="size-3.5 text-muted-foreground hover:text-destructive" />
                        </Button>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </main>
  );
}
