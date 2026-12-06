"use client";

import * as React from "react";

import {
  ActivityIcon,
  BugIcon,
  ChevronRightIcon,
  CpuIcon,
  PlayIcon,
  RadioTowerIcon,
  RefreshCwIcon,
  SendIcon,
  ServerIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { C2Client, C2Task } from "@/lib/types";
import { cn } from "@/lib/utils";

// C2 控制台:被控端台账 + 指令队列 + 结果回传。
//
// 与「TCP 监听器」页的分工:监听器只收连接留预览;C2 是有状态的指挥通道
// (注册 → 轮询取指令 → 回传结果)。两个页面的语义不同,不要混用。
//
// 安全边界:平台不发放植入体,只提供通道。被控端用 client_id + key 认证;
// 下发的指令一律走平台既有拦截规则与范围控制。

const STATE_TONE: Record<string, string> = {
  active: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
  stale: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  dead: "bg-slate-500/15 text-slate-600 dark:text-slate-400",
};

const TASK_TONE: Record<string, string> = {
  queued: "bg-slate-500/15 text-slate-600 dark:text-slate-400",
  running: "bg-blue-500/15 text-blue-700 dark:text-blue-400",
  succeeded: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
  failed: "bg-red-500/15 text-red-700 dark:text-red-400",
};

const STATE_LABEL: Record<string, string> = {
  active: "在线",
  stale: "心跳超时",
  dead: "已失联",
};

const TASK_LABEL: Record<string, string> = {
  queued: "排队中",
  running: "执行中",
  succeeded: "已完成",
  failed: "失败",
};

export default function C2Page() {
  const [clients, setClients] = React.useState<C2Client[]>([]);
  const [tasks, setTasks] = React.useState<C2Task[]>([]);
  const [selected, setSelected] = React.useState<string>("");
  const [command, setCommand] = React.useState("");
  const [args, setArgs] = React.useState("");
  const [loading, setLoading] = React.useState(false);
  const [sending, setSending] = React.useState(false);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      const [c, t] = await Promise.all([api.c2Clients(), api.c2Tasks()]);
      setClients(c);
      setTasks(t);
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取 C2 台账失败");
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  // 有客户端在时才轮询;全离线时停掉,省得空转。
  React.useEffect(() => {
    if (!clients.some((c) => c.state !== "dead")) return;
    const timer = window.setInterval(() => void load(), 3000);
    return () => window.clearInterval(timer);
  }, [clients, load]);

  React.useEffect(() => {
    if (!selected && clients.length > 0) setSelected(clients[0].id);
  }, [clients, selected]);

  const active = clients.find((c) => c.id === selected);

  const send = async () => {
    if (!selected) {
      toast.error("先选一个被控端");
      return;
    }
    const cmd = command.trim();
    if (!cmd) {
      toast.error("命令不能为空");
      return;
    }
    setSending(true);
    try {
      const argList = args
        .split("\n")
        .map((s) => s.trim())
        .filter(Boolean);
      await api.c2SendTask(selected, cmd, argList);
      toast.success("指令已入队，被控端下次轮询时取走");
      setCommand("");
      setArgs("");
      await load();
    } catch (e) {
      toast.error((e as Error)?.message || "下发失败");
    } finally {
      setSending(false);
    }
  };

  const removeClient = async (c: C2Client) => {
    if (!window.confirm(`移除被控端 ${c.id}？该端点的队列与指令台账会一并清除。`)) return;
    try {
      await api.c2RemoveClient(c.id);
      toast.success("已移除");
      if (selected === c.id) setSelected("");
      await load();
    } catch (e) {
      toast.error((e as Error)?.message || "移除失败");
    }
  };

  const clientTasks = selected ? tasks.filter((t) => t.client_id === selected) : tasks;

  return (
    <main className="space-y-6 p-4 lg:p-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <RadioTowerIcon className="size-5 text-primary" />
            <h1 className="text-xl font-semibold">C2 控制台</h1>
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            有状态的指挥通道:被控端注册后周期轮询取指令、执行并回传结果。平台不发放植入体,
            也不放宽既有的审批、拦截与范围控制。
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={load} disabled={loading}>
          <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} /> 刷新
        </Button>
      </header>

      {error && (
        <Card className="border-destructive/40 bg-destructive/5">
          <CardContent className="py-3 text-sm text-destructive">{error}</CardContent>
        </Card>
      )}

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        {/* 被控端台账 */}
        <Card>
          <CardHeader className="flex flex-row items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2 text-base">
              <ServerIcon className="size-4" /> 被控端
              <span className="tabular-nums text-xs font-normal text-muted-foreground">{clients.length}</span>
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {clients.length === 0 ? (
              <p className="py-8 text-center text-sm text-muted-foreground">
                还没有被控端。让植入体向 <code className="font-mono text-xs">/c2/register</code> 注册即可。
              </p>
            ) : (
              clients.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => setSelected(c.id)}
                  className={cn(
                    "w-full rounded-lg border p-3 text-left transition-colors",
                    selected === c.id ? "border-primary/60 bg-primary/5" : "hover:bg-muted/40",
                  )}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-xs font-medium">{c.id}</span>
                    <Badge variant="secondary" className={cn("text-[10px]", STATE_TONE[c.state])}>
                      {STATE_LABEL[c.state] ?? c.state}
                    </Badge>
                  </div>
                  <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
                    <span className="inline-flex items-center gap-1">
                      <CpuIcon className="size-3" />
                      {c.os || "?"}/{c.arch || "?"}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <ActivityIcon className="size-3" />
                      {c.tasks_done}/{c.tasks_total}
                    </span>
                    {c.host && <span className="font-mono">{c.host}</span>}
                  </div>
                </button>
              ))
            )}
          </CardContent>
        </Card>

        {/* 指令下发 + 台账 */}
        <div className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-base">
                <SendIcon className="size-4" /> 下发指令
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="flex items-center gap-2">
                <span className="text-xs text-muted-foreground">目标</span>
                <Select value={selected} onValueChange={setSelected}>
                  <SelectTrigger size="sm" className="flex-1">
                    <SelectValue placeholder={clients.length ? "选择被控端" : "暂无被控端"} />
                  </SelectTrigger>
                  <SelectContent>
                    {clients.map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.id} · {STATE_LABEL[c.state] ?? c.state}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {active && (
                  <Button variant="ghost" size="icon-sm" onClick={() => removeClient(active)} aria-label="移除被控端">
                    <Trash2Icon className="size-3.5 text-muted-foreground hover:text-destructive" />
                  </Button>
                )}
              </div>
              <Input
                value={command}
                onChange={(e) => setCommand(e.target.value)}
                placeholder="命令，例如: id"
                disabled={!selected}
                aria-label="命令"
              />
              <Textarea
                value={args}
                onChange={(e) => setArgs(e.target.value)}
                placeholder={"参数（可选，每行一条）"}
                rows={2}
                disabled={!selected}
                aria-label="参数"
                className="font-mono text-xs"
              />
              <Button onClick={send} disabled={!selected || sending || !command.trim()} size="sm">
                <PlayIcon className="size-3.5" /> 入队
              </Button>
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                指令是【入队】不是立即执行:被控端下一次轮询时取走,执行完回传结果。
                想看结果查下方台账的 state 与 result。
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-base">
                <BugIcon className="size-4" /> 指令台账
                <span className="tabular-nums text-xs font-normal text-muted-foreground">
                  {clientTasks.length}
                </span>
              </CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {clientTasks.length === 0 ? (
                <p className="py-8 text-center text-sm text-muted-foreground">还没有下发过指令。</p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>指令</TableHead>
                      <TableHead>状态</TableHead>
                      <TableHead>结果</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {clientTasks.map((t) => (
                      <TableRow key={t.id}>
                        <TableCell className="max-w-[14rem]">
                          <div className="truncate font-mono text-xs" title={t.command}>
                            {t.command}
                          </div>
                          <div className="font-mono text-[10px] text-muted-foreground">
                            {t.id}
                            {t.args && t.args.length > 0 ? ` · ${t.args.join(" ")}` : ""}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant="secondary" className={cn("text-[10px]", TASK_TONE[t.state])}>
                            {TASK_LABEL[t.state] ?? t.state}
                          </Badge>
                          {t.exit_code !== 0 && t.exit_code !== -1 && (
                            <span className="ml-1 font-mono text-[10px] text-muted-foreground">
                              exit {t.exit_code}
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="max-w-[18rem]">
                          {t.error ? (
                            <span className="font-mono text-[11px] text-destructive">{t.error}</span>
                          ) : t.result ? (
                            <pre className="max-h-24 overflow-auto whitespace-pre-wrap break-all font-mono text-[11px]">
                              {t.result}
                            </pre>
                          ) : (
                            <span className="text-[11px] text-muted-foreground">
                              <ChevronRightIcon className="size-3" />
                            </span>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </main>
  );
}