"use client";

import * as React from "react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import type { OrchestrationChild, OrchestrationRole, RescanConfig } from "@/lib/types";
import { GitForkIcon, Loader2Icon, RadarIcon, RefreshCwIcon, UsersIcon } from "lucide-react";

const STATUS_TONE: Record<string, string> = {
  running: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
  done: "bg-sky-500/15 text-sky-300 border-sky-500/30",
  paused: "bg-amber-500/15 text-amber-300 border-amber-500/30",
  failed: "bg-rose-500/15 text-rose-300 border-rose-500/30",
  queued: "bg-violet-500/15 text-violet-300 border-violet-500/30",
};

function statusTone(s: string): string {
  return STATUS_TONE[s] ?? "bg-muted text-muted-foreground border-border/50";
}

function fmtWhen(ms: number): string {
  if (!ms) return "—";
  const d = new Date(ms);
  return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

export function OpsTab({ taskId }: { taskId: string }) {
  const [rescan, setRescan] = React.useState<RescanConfig | null>(null);
  const [savingRescan, setSavingRescan] = React.useState(false);
  const [intervalMin, setIntervalMin] = React.useState(60);

  const [parent, setParent] = React.useState<{ id: string; name: string; status: string; goal: string } | null>(null);
  const [children, setChildren] = React.useState<OrchestrationChild[]>([]);
  const [roles, setRoles] = React.useState<OrchestrationRole[]>([]);

  const [forkNote, setForkNote] = React.useState("");
  const [forking, setForking] = React.useState(false);

  const [strategy, setStrategy] = React.useState("parallel");
  const [orchNote, setOrchNote] = React.useState("");
  const [lanes, setLanes] = React.useState<{ role_key: string; angle: string }[]>([
    { role_key: "", angle: "" },
    { role_key: "", angle: "" },
  ]);
  const [orchestrating, setOrchestrating] = React.useState(false);

  const load = React.useCallback(() => {
    api
      .rescanGet(taskId)
      .then((r) => {
        setRescan(r);
        setIntervalMin(r.interval_min);
      })
      .catch(() => undefined);
    api
      .taskOrchestration(taskId)
      .then((r) => {
        setParent(r.parent);
        setChildren(r.children);
        setRoles(r.roles);
      })
      .catch(() => undefined);
  }, [taskId]);

  React.useEffect(() => load(), [load]);

  async function toggleRescan(enabled: boolean) {
    setSavingRescan(true);
    try {
      const r = await api.rescanSet(taskId, enabled, intervalMin);
      setRescan(r);
      toast.success(enabled ? "已开启持续重扫" : "已关闭持续重扫");
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSavingRescan(false);
    }
  }

  async function saveInterval() {
    if (!rescan) return;
    setSavingRescan(true);
    try {
      const r = await api.rescanSet(taskId, rescan.enabled, intervalMin);
      setRescan(r);
      toast.success("已更新重扫间隔");
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSavingRescan(false);
    }
  }

  async function doOrchestrate() {
    const assignments = lanes
      .map((l) => ({ role_key: l.role_key || undefined, angle: l.angle.trim() || undefined }))
      .filter((l) => l.role_key || l.angle);
    if (assignments.length === 0) {
      toast.error("至少填一路分工（选角色或写方向）");
      return;
    }
    setOrchestrating(true);
    try {
      const r = await api.taskOrchestrate(taskId, { strategy, note: orchNote.trim() || undefined, assignments });
      toast.success(`已编排派生 ${r.count} 路子任务`);
      setOrchNote("");
      setLanes([
        { role_key: "", angle: "" },
        { role_key: "", angle: "" },
      ]);
      load();
    } catch (e) {
      toast.error(`编排失败：${(e as Error).message}`);
    } finally {
      setOrchestrating(false);
    }
  }

  async function doFork() {
    setForking(true);
    try {
      const r = await api.taskFork(taskId, { note: forkNote.trim() || undefined });
      toast.success(`已分叉出新任务 #${r.id}`);
      setForkNote("");
      load();
    } catch (e) {
      toast.error(`分叉失败：${(e as Error).message}`);
    } finally {
      setForking(false);
    }
  }

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {/* #11 多 Agent 协作 */}
      <Card className="lg:col-span-2">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <UsersIcon className="size-4" /> 作战编队
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-xs text-muted-foreground">
            编排主控会把目标拆解成子任务分头推进。下面是本任务的派生编队与参与的 Agent 角色。
          </p>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {parent && (
              <div className="rounded-lg border border-primary/40 bg-primary/5 p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-primary">编排主控</span>
                  <Badge variant="outline" className={statusTone(parent.status)}>
                    {parent.status}
                  </Badge>
                </div>
                <div className="mt-1 truncate text-sm font-medium">{parent.name || `#${parent.id}`}</div>
                <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{parent.goal}</div>
              </div>
            )}
            {children.map((c) => (
              <div key={c.id} className="rounded-lg border border-border/60 bg-card/40 p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs text-muted-foreground">子任务 #{c.id}</span>
                  <Badge variant="outline" className={statusTone(c.status)}>
                    {c.status}
                  </Badge>
                </div>
                <div className="mt-1 truncate text-sm font-medium">{c.name || `#${c.id}`}</div>
                <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">{c.goal}</div>
              </div>
            ))}
            {children.length === 0 && (
              <div className="rounded-lg border border-dashed border-border/60 p-3 text-xs text-muted-foreground">
                暂无派生子任务。主控在推进中会按需派生。
              </div>
            )}
          </div>
          {roles.length > 0 && (
            <div className="flex flex-wrap gap-2 pt-1">
              {roles.map((r) => (
                <Badge key={r.key} variant="secondary" className="gap-1 text-xs" title={r.description}>
                  <span className="opacity-60">{r.role}</span>
                  {r.name}
                </Badge>
              ))}
            </div>
          )}

          {/* 编排控制面：一次派生多路协同子任务 */}
          <div className="rounded-lg border border-border/60 bg-card/30 p-3 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-semibold">编排派生 · 组建作战编队</span>
              <select
                className="rounded-md border border-border/60 bg-background/50 px-2 py-1 text-xs outline-none"
                value={strategy}
                onChange={(e) => setStrategy(e.target.value)}
              >
                <option value="parallel">并行多路</option>
                <option value="sequential">串行递进</option>
                <option value="leader_follower">主从协同</option>
              </select>
            </div>
            <div className="space-y-2">
              {lanes.map((lane, i) => (
                <div key={i} className="flex flex-wrap items-center gap-2">
                  <select
                    className="w-40 shrink-0 rounded-md border border-border/60 bg-background/50 px-2 py-1 text-xs outline-none"
                    value={lane.role_key}
                    onChange={(e) =>
                      setLanes((ls) => ls.map((l, j) => (j === i ? { ...l, role_key: e.target.value } : l)))
                    }
                  >
                    <option value="">（不指定角色）</option>
                    {roles.map((r) => (
                      <option key={r.key} value={r.key}>
                        {r.name}
                      </option>
                    ))}
                  </select>
                  <Input
                    className="min-w-0 flex-1"
                    placeholder={`第 ${i + 1} 路主攻方向，例如：只打认证与越权`}
                    value={lane.angle}
                    onChange={(e) =>
                      setLanes((ls) => ls.map((l, j) => (j === i ? { ...l, angle: e.target.value } : l)))
                    }
                  />
                  {lanes.length > 1 && (
                    <Button
                      size="icon"
                      variant="ghost"
                      className="size-8 shrink-0"
                      onClick={() => setLanes((ls) => ls.filter((_, j) => j !== i))}
                    >
                      ×
                    </Button>
                  )}
                </div>
              ))}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() => setLanes((ls) => (ls.length >= 8 ? ls : [...ls, { role_key: "", angle: "" }]))}
                disabled={lanes.length >= 8}
              >
                + 加一路
              </Button>
              <Input
                className="min-w-0 flex-1"
                placeholder="统一要求（可选），例如：授权范围内，禁止破坏性操作"
                value={orchNote}
                onChange={(e) => setOrchNote(e.target.value)}
              />
              <Button size="sm" onClick={doOrchestrate} disabled={orchestrating}>
                {orchestrating ? <Loader2Icon className="animate-spin" /> : <UsersIcon />} 派生编队
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {/* #7 持续重扫 */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <RadarIcon className="size-4" /> 持续重扫
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <p className="text-xs text-muted-foreground">
            开启后，任务空闲时会按间隔自动再入队重跑一轮，持续对目标盯防新变化。绝不打断正在运行的任务。
          </p>
          <div className="flex items-center justify-between rounded-md border border-border/60 p-3">
            <div>
              <div className="text-sm font-medium">自动重扫</div>
              <div className="text-xs text-muted-foreground">
                下次：{rescan ? fmtWhen(rescan.next_run_ms) : "—"} · 上次：{rescan ? fmtWhen(rescan.last_run_ms) : "—"}
              </div>
            </div>
            <Switch checked={!!rescan?.enabled} disabled={savingRescan} onCheckedChange={toggleRescan} />
          </div>
          <div className="flex items-end gap-2">
            <div className="flex-1">
              <label className="text-xs text-muted-foreground">重扫间隔（分钟，最小 10）</label>
              <Input
                type="number"
                min={10}
                value={intervalMin}
                onChange={(e) => setIntervalMin(Math.max(10, Number(e.target.value) || 10))}
              />
            </div>
            <Button size="sm" variant="outline" onClick={saveInterval} disabled={savingRescan}>
              {savingRescan ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />} 保存
            </Button>
          </div>
        </CardContent>
      </Card>

      {/* #10 回放分叉 */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <GitForkIcon className="size-4" /> 回放分叉
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <p className="text-xs text-muted-foreground">
            从本任务分叉出一个新任务：继承当前资产与发现上下文，换一条攻击路径/利用思路重打，不污染原任务。
          </p>
          <div>
            <label className="text-xs text-muted-foreground">分叉意图（可选）</label>
            <Input
              placeholder="例如：这次改从 .git 泄露还原源码再找二次漏洞"
              value={forkNote}
              onChange={(e) => setForkNote(e.target.value)}
            />
          </div>
          <Button size="sm" onClick={doFork} disabled={forking}>
            {forking ? <Loader2Icon className="animate-spin" /> : <GitForkIcon />} 分叉出新任务
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}
