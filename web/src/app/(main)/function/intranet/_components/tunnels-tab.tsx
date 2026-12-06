"use client";

import * as React from "react";

import { Loader2Icon, PlusIcon, RefreshCwIcon, UnplugIcon } from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { ShellSession, TunnelInfo } from "@/lib/types";
import { cn } from "@/lib/utils";

import { fmtTime } from "./format";

function StateBadge({ state }: { state: string }) {
  const cls =
    state === "alive"
      ? "text-emerald-600"
      : state === "error"
        ? "text-red-600 dark:text-red-400"
        : "text-muted-foreground";
  const dot = state === "alive" ? "bg-emerald-500" : state === "error" ? "bg-red-500" : "bg-neutral-400";
  const label = state === "alive" ? "存活" : state === "error" ? "失败" : state === "stopped" ? "已停" : state || "—";
  return (
    <Badge variant={state === "alive" ? "secondary" : "outline"} className={cn("gap-1.5 text-xs", cls)}>
      <span className={cn("size-1.5 rounded-full", dot)} />
      {label}
    </Badge>
  );
}

// 隧道台账：状态颜色区分，存活隧道可二次确认后回收（teardown）。
export function TunnelsTab({
  tunnels,
  sessions,
  loading,
  onRefresh,
  taskId,
}: {
  tunnels: TunnelInfo[];
  sessions: ShellSession[];
  loading: boolean;
  onRefresh: () => void;
  taskId?: number;
}) {
  const [pendingTeardown, setPendingTeardown] = React.useState<TunnelInfo | null>(null);
  const [tearingDown, setTearingDown] = React.useState(false);
  const [creating, setCreating] = React.useState(false);
  const [sessionId, setSessionId] = React.useState("");
  const [kind, setKind] = React.useState<"socks" | "portfwd">("socks");
  const [adapter, setAdapter] = React.useState<"auto" | "chisel" | "suo5">("auto");
  const [target, setTarget] = React.useState("");

  // 只有存活会话能承载隧道(隧道要经它回连)。
  const usableSessions = React.useMemo(
    () => sessions.filter((s) => s.status === "alive"),
    [sessions],
  );

  const create = async () => {
    const sid = Number(sessionId);
    if (!sid) {
      toast.error("先选一个立足点会话");
      return;
    }
    if (kind === "portfwd" && !target.trim()) {
      toast.error("端口转发需要填目标 host:port");
      return;
    }
    setCreating(true);
    try {
      const out = await api.createTunnel({
        session_id: sid,
        kind,
        adapter,
        target: kind === "portfwd" ? target.trim() : undefined,
        task_id: taskId,
      });
      toast.success(`隧道 #${out.tunnel_id} 已建立（${out.adapter}）`);
      if (out.roe_warning) toast.warning(out.roe_warning);
      setTarget("");
      onRefresh();
    } catch (e) {
      toast.error((e as Error)?.message || "建隧道失败");
    } finally {
      setCreating(false);
    }
  };

  const confirmTeardown = () => {
    const target = pendingTeardown;
    if (!target) return;
    setTearingDown(true);
    api
      .teardownTunnel(target.id)
      .then(() => {
        toast.success(`隧道 #${target.id} 已回收`);
        setPendingTeardown(null);
        onRefresh();
      })
      .catch((e: unknown) => toast.error(e instanceof Error ? e.message : "回收失败"))
      .finally(() => setTearingDown(false));
  };

  return (
    <>
      {/* 建隧道 */}
      <Card className="mb-2 py-0">
        <CardContent className="flex flex-wrap items-center gap-2 py-3">
          <span className="text-xs font-medium text-muted-foreground">建隧道</span>
          <Select value={sessionId} onValueChange={setSessionId}>
            <SelectTrigger size="sm" className="w-56" aria-label="立足点会话">
              <SelectValue
                placeholder={usableSessions.length ? "选择立足点会话" : "没有存活会话"}
              />
            </SelectTrigger>
            <SelectContent>
              {usableSessions.map((s) => (
                <SelectItem key={s.id} value={String(s.id)}>
                  #{s.id} · {s.kind} · {s.host_asset_id || "—"}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={kind} onValueChange={(v) => setKind(v as "socks" | "portfwd")}>
            <SelectTrigger size="sm" className="w-32" aria-label="隧道类型">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="socks">socks5 反向代理</SelectItem>
              <SelectItem value="portfwd">单端口转发</SelectItem>
            </SelectContent>
          </Select>
          <Select value={adapter} onValueChange={(v) => setAdapter(v as "auto" | "chisel" | "suo5")}>
            <SelectTrigger size="sm" className="w-36" aria-label="适配器">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="auto">自动选型</SelectItem>
              <SelectItem value="chisel">chisel</SelectItem>
              <SelectItem value="suo5">suo5（无出网）</SelectItem>
            </SelectContent>
          </Select>
          {kind === "portfwd" && (
            <Input
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder="内网目标 host:port，如 10.0.0.8:3306"
              className="h-8 w-64 font-mono text-xs"
              aria-label="转发目标"
            />
          )}
          <Button size="sm" onClick={create} disabled={creating || !sessionId}>
            {creating ? <Loader2Icon className="size-3.5 animate-spin" /> : <PlusIcon className="size-3.5" />}
            建立
          </Button>
          <Button variant="outline" size="sm" onClick={onRefresh} disabled={loading}>
            <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
            刷新
          </Button>
        </CardContent>
      </Card>

      <div className="flex items-center justify-end gap-2 px-1 pb-2">
      </div>
      <Card className="flex min-h-0 flex-1 flex-col overflow-hidden py-0">
        <div className="min-h-0 flex-1 overflow-auto">
          <Table>
            <TableHeader className="sticky top-0 z-10 bg-card">
              <TableRow>
                <TableHead className="w-[70px]">ID</TableHead>
                <TableHead className="w-[90px]">任务</TableHead>
                <TableHead className="w-[110px]">类型</TableHead>
                <TableHead className="w-[90px]">状态</TableHead>
                <TableHead className="w-[180px]">入口</TableHead>
                <TableHead>目标</TableHead>
                <TableHead className="w-[110px]">经会话</TableHead>
                <TableHead className="w-[140px]">最近探活</TableHead>
                <TableHead className="w-[160px]">错误</TableHead>
                <TableHead className="w-[90px]">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading && tunnels.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={10} className="py-12 text-center">
                    <Loader2Icon className="mx-auto h-5 w-5 animate-spin text-muted-foreground" />
                  </TableCell>
                </TableRow>
              ) : tunnels.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={10} className="py-12 text-center text-sm text-muted-foreground">
                    暂无隧道
                  </TableCell>
                </TableRow>
              ) : (
                tunnels.map((t) => {
                  // 后端字段是 listen_host/listen_port/target_host/target_port。
                  const entry = t.listen_host ? `${t.listen_host}:${t.listen_port}` : "—";
                  const target = t.target_host ? `${t.target_host}:${t.target_port}` : "—";
                  return (
                    <TableRow key={t.id}>
                      <TableCell className="font-mono text-xs text-muted-foreground">#{t.id}</TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {t.task_id ? `#${t.task_id}` : "—"}
                      </TableCell>
                      <TableCell>
                        <Badge variant="secondary" className="font-mono text-xs">
                          {t.kind || "-"}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <StateBadge state={t.state} />
                      </TableCell>
                      <TableCell className="max-w-0">
                        <code className="block truncate font-mono text-xs" title={entry}>
                          {entry}
                        </code>
                      </TableCell>
                      <TableCell className="max-w-0">
                        <code className="block truncate font-mono text-xs" title={target}>
                          {target}
                        </code>
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {t.via_session_id ? `#${t.via_session_id}` : "—"}
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground tabular-nums">
                        {fmtTime(t.last_check)}
                      </TableCell>
                      <TableCell className="max-w-0">
                        <span
                          className={cn(
                            "block truncate text-xs",
                            t.error ? "text-red-600 dark:text-red-400" : "text-muted-foreground",
                          )}
                          title={t.error ?? ""}
                        >
                          {t.error || "—"}
                        </span>
                      </TableCell>
                      <TableCell>
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1"
                          disabled={t.state !== "alive"}
                          title={t.state === "alive" ? "回收该隧道" : "仅存活隧道可回收"}
                          onClick={() => setPendingTeardown(t)}
                        >
                          <UnplugIcon className="size-3.5" />
                          回收
                        </Button>
                      </TableCell>
                    </TableRow>
                  );
                })
              )}
            </TableBody>
          </Table>
        </div>
      </Card>

      <AlertDialog open={pendingTeardown !== null} onOpenChange={(o) => !o && setPendingTeardown(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>回收隧道 #{pendingTeardown?.id}？</AlertDialogTitle>
            <AlertDialogDescription>
              将拆除 {pendingTeardown?.kind} 隧道（入口{" "}
              {pendingTeardown?.listen_host ? `${pendingTeardown.listen_host}:${pendingTeardown.listen_port}` : "—"}
              ），正在经它代理的连接会立即中断。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={tearingDown}>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={tearingDown}
              onClick={(e) => {
                e.preventDefault();
                confirmTeardown();
              }}
            >
              {tearingDown ? "回收中…" : "确认回收"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
