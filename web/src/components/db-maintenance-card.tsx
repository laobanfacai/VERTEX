"use client";

import { useCallback, useEffect, useState } from "react";

import { DatabaseIcon, LoaderCircleIcon, RefreshCwIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { api } from "@/lib/api";
import type { DbCompactResult, DbMaintenanceStats } from "@/lib/types";

function formatBytes(bytes: number): string {
  if (!bytes || bytes < 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value < 10 && unit > 0 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`;
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} 毫秒`;
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds} 秒`;
  const minutes = Math.floor(seconds / 60);
  const rem = seconds % 60;
  return rem ? `${minutes} 分 ${rem} 秒` : `${minutes} 分`;
}

export function DbMaintenanceCard({ disabled }: { disabled: boolean }) {
  const [stats, setStats] = useState<DbMaintenanceStats | null>(null);
  const [loading, setLoading] = useState(false);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<DbCompactResult | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setStats(await api.dbStats());
    } catch (e) {
      toast.error(`读取数据库状态失败：${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const deadTotal = (stats?.tables ?? []).reduce((sum, t) => sum + t.dead_tuples, 0);
  const blockers = stats?.compact_blockers ?? [];
  const vacuumBusy = stats?.vacuum_running ?? false;
  const compactBlocked = blockers.length > 0 || vacuumBusy;
  const blockedReason = blockers.length
    ? `有 ${blockers.length} 个任务正在运行或排队，压缩会阻塞引擎写入，请先暂停：${blockers
        .slice(0, 5)
        .map((b) => b.name)
        .join("、")}${blockers.length > 5 ? " 等" : ""}`
    : vacuumBusy
      ? "删除任务后的后台清理正在进行，请稍后再压缩。"
      : "";

  async function compact() {
    if (busy) return;
    setBusy(true);
    setResult(null);
    try {
      const r = await api.dbCompact();
      setResult(r);
      toast.success(`压缩完成，释放 ${formatBytes(r.freed_bytes)}`);
      void load();
    } catch (e) {
      toast.error(`压缩失败：${(e as Error).message}`);
      void load();
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Card className="mb-4 break-inside-avoid md:mb-6">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <DatabaseIcon className="size-4" />
            数据库维护
          </CardTitle>
          <CardDescription>
            删除任务后会自动在后台运行一次普通 VACUUM，把空间标为库内可复用（文件不缩小）。
            「压缩数据库」会对最大的几张表执行 VACUUM FULL，把磁盘空间真正还给系统；它会对这些表加排他锁，
            所以只能在没有任务运行或排队时执行（服务端强制）。
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-center gap-x-6 gap-y-1 text-sm">
            <span className="text-muted-foreground">
              数据库总大小：
              <span className="ml-1 font-medium text-foreground">
                {stats ? formatBytes(stats.database_bytes) : "—"}
              </span>
            </span>
            <span className="text-muted-foreground">
              可回收死元组：
              <span className="ml-1 font-medium text-foreground">{stats ? deadTotal.toLocaleString() : "—"}</span>
            </span>
          </div>

          {stats?.tables && stats.tables.length > 0 && (
            <div className="overflow-hidden rounded-md border">
              <table className="w-full text-sm">
                <thead className="bg-muted/50 text-muted-foreground">
                  <tr>
                    <th className="px-3 py-2 text-left font-medium">表</th>
                    <th className="px-3 py-2 text-right font-medium">占用</th>
                    <th className="px-3 py-2 text-right font-medium">活行</th>
                    <th className="px-3 py-2 text-right font-medium">死元组</th>
                  </tr>
                </thead>
                <tbody>
                  {stats.tables.slice(0, 8).map((t) => (
                    <tr key={t.name} className="border-t">
                      <td className="px-3 py-1.5 font-mono text-xs">{t.name}</td>
                      <td className="px-3 py-1.5 text-right tabular-nums">{formatBytes(t.total_bytes)}</td>
                      <td className="px-3 py-1.5 text-right tabular-nums">{t.live_tuples.toLocaleString()}</td>
                      <td className="px-3 py-1.5 text-right tabular-nums">{t.dead_tuples.toLocaleString()}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {compactBlocked && (
            <p
              role="status"
              className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-600 dark:text-amber-400"
            >
              {blockedReason}
            </p>
          )}

          <div className="flex items-center gap-2">
            <Button variant="outline" disabled={disabled || loading} onClick={() => void load()}>
              <RefreshCwIcon className={`size-4 ${loading ? "animate-spin" : ""}`} />
              刷新
            </Button>
            <Button
              disabled={disabled || busy || compactBlocked}
              title={compactBlocked ? blockedReason : undefined}
              onClick={() => {
                setResult(null);
                setOpen(true);
              }}
            >
              压缩数据库
            </Button>
          </div>
        </CardContent>
      </Card>

      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!busy) setOpen(next);
        }}
      >
        <DialogContent
          className="sm:max-w-lg"
          onInteractOutside={(e) => {
            if (busy) e.preventDefault();
          }}
          onEscapeKeyDown={(e) => {
            if (busy) e.preventDefault();
          }}
        >
          <DialogHeader>
            <DialogTitle>压缩数据库（VACUUM FULL）</DialogTitle>
            <DialogDescription>
              将对 activity、llm_records、findings 等大表执行 VACUUM FULL，把磁盘空间还给系统。
              期间这些表会被加排他锁，因此有任务运行或排队时服务端会拒绝执行；耗时取决于需要重写的存量数据，2.5 GB
              的表在 NVMe 上大约几十秒到几分钟。过程中请勿关闭页面。
            </DialogDescription>
          </DialogHeader>

          {busy && (
            <p role="status" className="flex items-center gap-2 text-sm">
              <LoaderCircleIcon className="size-4 animate-spin" />
              正在压缩，请勿关闭页面…
            </p>
          )}
          {result && !busy && (
            <div className="rounded-md border bg-muted/40 p-3 text-sm">
              <p>
                释放空间 <span className="font-medium">{formatBytes(result.freed_bytes)}</span>（
                {formatBytes(result.before_bytes)} → {formatBytes(result.after_bytes)}）
              </p>
              <p className="text-muted-foreground">耗时 {formatDuration(result.duration_ms)}</p>
            </div>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" disabled={busy} onClick={() => setOpen(false)}>
              {result ? "关闭" : "取消"}
            </Button>
            {!result && (
              <Button type="button" disabled={busy || compactBlocked} onClick={() => void compact()}>
                开始压缩
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
