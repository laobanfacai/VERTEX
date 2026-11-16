"use client";

import * as React from "react";

import {
  CheckCircle2,
  CloudDownload,
  CloudUpload,
  Database,
  KeyRound,
  Link2,
  Loader2,
  RefreshCw,
  Save,
  ShieldCheck,
  XCircle,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import type { ConfigSyncJob, ConfigSyncStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

function Panel({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn("vx-glass rounded-xl border border-border/60 p-4", className)}>{children}</div>;
}

function fmtBytes(n?: number): string {
  if (!n || n < 0) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
}

function fmtWhen(iso?: string): string {
  if (!iso) return "—";
  const t = new Date(iso).getTime();
  if (!t || t < 86_400_000) return "—";
  return new Date(iso).toLocaleString();
}

export default function ConfigSyncPage() {
  const [st, setSt] = React.useState<ConfigSyncStatus | null>(null);
  const [endpoint, setEndpoint] = React.useState("");
  const [token, setToken] = React.useState("");
  const [pass, setPass] = React.useState("");
  const [slot, setSlot] = React.useState("default");
  const [saving, setSaving] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [job, setJob] = React.useState<ConfigSyncJob | null>(null);
  const [running, setRunning] = React.useState(false);
  const pollRef = React.useRef<ReturnType<typeof setInterval> | null>(null);

  const load = React.useCallback(async () => {
    try {
      const s = await api.configSyncStatus();
      setSt(s);
      setEndpoint((e) => (e ? e : s.endpoint || ""));
      setSlot((v) => (v && v !== "default" ? v : s.slot || "default"));
    } catch (e) {
      toast.error(`读取状态失败：${(e as Error).message}`);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    return () => {
      if (pollRef.current) clearInterval(pollRef.current);
    };
  }, []);

  async function save(patch: Parameters<typeof api.configSyncSave>[0], quiet = false) {
    setSaving(true);
    try {
      const s = await api.configSyncSave(patch);
      setSt(s);
      if (token) setToken("");
      if (pass) setPass("");
      if (!quiet) toast.success("已保存");
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSaving(false);
    }
  }

  async function test() {
    setTesting(true);
    try {
      const r = await api.configSyncTest();
      if (r.ok) toast.success("远端连通正常");
      else toast.error(`连接失败：${r.error ?? "未知错误"}`);
    } catch (e) {
      toast.error(`连接失败：${(e as Error).message}`);
    } finally {
      setTesting(false);
    }
  }

  function startPoll(id: string) {
    setRunning(true);
    if (pollRef.current) clearInterval(pollRef.current);
    pollRef.current = setInterval(async () => {
      try {
        const j = await api.configSyncProgress(id);
        setJob(j);
        if (j.finished) {
          if (pollRef.current) clearInterval(pollRef.current);
          pollRef.current = null;
          setRunning(false);
          if (j.ok) toast.success(j.summary || "完成");
          else toast.error(j.error || "失败");
          void load();
        }
      } catch {
        /* 下一轮重试 */
      }
    }, 600);
  }

  async function push() {
    try {
      const { job: id } = await api.configSyncPush();
      setJob(null);
      startPoll(id);
    } catch (e) {
      toast.error(`推送失败：${(e as Error).message}`);
    }
  }

  async function pull() {
    if (!window.confirm("从远端拉取会用备份覆盖本机当前配置（在事务内完成，失败自动回滚）。确定继续？")) return;
    try {
      const { job: id } = await api.configSyncPull();
      setJob(null);
      startPoll(id);
    } catch (e) {
      toast.error(`拉取失败：${(e as Error).message}`);
    }
  }

  const pct = job
    ? job.bytes_total > 0
      ? Math.min(100, Math.round((job.bytes / job.bytes_total) * 100))
      : job.total > 0
        ? Math.min(100, Math.round((job.done / job.total) * 100))
        : job.finished
          ? 100
          : 0
    : 0;

  const configured = Boolean(st?.endpoint && st?.has_token && st?.has_passphrase);

  return (
    <div className="mx-auto flex max-w-4xl flex-col gap-4 p-4">
      <div className="flex items-center gap-2">
        <RefreshCw className="size-5 text-primary" />
        <h1 className="font-semibold text-lg">配置同步</h1>
        <Badge variant="outline" className="ml-1">
          加密迁移
        </Badge>
      </div>
      <p className="text-muted-foreground text-sm">
        把平台配置（系统设置、LLM/Agent/MCP/工具/订阅/通知/拦截/RBAC 等共 {st?.tables ?? 25} 张表）整体
        <span className="text-foreground"> 加密 </span>
        后推送到一个单文件 PHP 远端，换机时再拉回导入，避免迁移丢配置。传输为
        <span className="text-foreground"> 增量 </span>
        （只传变化的分片）、
        <span className="text-foreground"> 异步 </span>
        （带实时进度与速度）。远端只存密文，不接触你的密钥。
      </p>

      {/* 总开关 */}
      <Panel className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-4">
          <div>
            <div className="font-medium text-sm">启用配置同步</div>
            <div className="text-muted-foreground text-xs">关闭后推送/拉取接口不可用，不影响平台其它功能。</div>
          </div>
          <Switch checked={!!st?.enabled} disabled={saving} onCheckedChange={(v) => void save({ enabled: v })} />
        </div>
        <div className="flex items-center justify-between gap-4 border-border/50 border-t pt-3">
          <div>
            <div className="font-medium text-sm">定时自动推送</div>
            <div className="text-muted-foreground text-xs">每 15 分钟检查一次，配置有变化才推送（增量）。</div>
          </div>
          <Switch
            checked={!!st?.auto}
            disabled={saving || !st?.enabled}
            onCheckedChange={(v) => void save({ auto: v })}
          />
        </div>
      </Panel>

      {/* 远端配置 */}
      <Panel className="flex flex-col gap-3">
        <div className="flex items-center gap-2 font-medium text-sm">
          <Link2 className="size-4 text-muted-foreground" /> 远端 sync.php
        </div>
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-muted-foreground">地址（直连 .php，无需伪静态）</span>
          <Input
            value={endpoint}
            placeholder="https://你的站点/vxsync/sync.php"
            onChange={(e) => setEndpoint(e.target.value)}
          />
        </label>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-xs">
            <span className="flex items-center gap-1 text-muted-foreground">
              <KeyRound className="size-3" /> 访问 Token{" "}
              {st?.has_token ? <span className="text-emerald-500">（已设置）</span> : null}
            </span>
            <Input
              value={token}
              type="password"
              placeholder={st?.has_token ? "留空保持不变" : "与 sync.php 内的 TOKEN 一致"}
              onChange={(e) => setToken(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 text-xs">
            <span className="flex items-center gap-1 text-muted-foreground">
              <ShieldCheck className="size-3" /> 加密密码{" "}
              {st?.has_passphrase ? <span className="text-emerald-500">（已设置）</span> : null}
            </span>
            <Input
              value={pass}
              type="password"
              placeholder={st?.has_passphrase ? "留空保持不变" : "换机时在新机填同一密码即可恢复"}
              onChange={(e) => setPass(e.target.value)}
            />
          </label>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-xs">
            <span className="text-muted-foreground">槽位（slot）</span>
            <Input value={slot} placeholder="default" onChange={(e) => setSlot(e.target.value)} />
          </label>
        </div>
        <div className="flex flex-wrap items-center gap-4">
          <label className="flex items-center gap-2 text-xs">
            <Switch
              checked={!!st?.include_knowledge}
              disabled={saving}
              onCheckedChange={(v) => void save({ include_knowledge: v })}
            />
            <span>含知识库文档（体积大）</span>
          </label>
          <label className="flex items-center gap-2 text-xs">
            <Switch
              checked={!!st?.include_vuln}
              disabled={saving}
              onCheckedChange={(v) => void save({ include_vuln: v })}
            />
            <span>含漏洞情报库</span>
          </label>
          <label className="flex items-center gap-2 text-xs">
            <Switch
              checked={!!st?.include_runtime}
              disabled={saving}
              onCheckedChange={(v) => void save({ include_runtime: v })}
            />
            <span>含运行数据（并集并入，不覆盖）</span>
          </label>
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" disabled={saving} onClick={() => void save({ endpoint, token, passphrase: pass, slot })}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : <Save className="size-4" />} 保存
          </Button>
          <Button size="sm" variant="outline" disabled={testing} onClick={() => void test()}>
            {testing ? <Loader2 className="size-4 animate-spin" /> : <Link2 className="size-4" />} 测试连接
          </Button>
          {st?.remote_reachable === true ? (
            <Badge variant="outline" className="gap-1 text-emerald-500">
              <CheckCircle2 className="size-3" /> 远端可达
            </Badge>
          ) : st?.remote_reachable === false ? (
            <Badge variant="outline" className="gap-1 text-rose-500">
              <XCircle className="size-3" /> 远端不可达
            </Badge>
          ) : null}
        </div>
      </Panel>

      {/* 状态 + 操作 */}
      <Panel className="flex flex-col gap-4">
        <div className="grid gap-3 text-sm sm:grid-cols-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-muted-foreground">本机配置</span>
            <span className="tabular-nums">{fmtBytes(st?.local_size)}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-muted-foreground">远端备份</span>
            <span className="tabular-nums">{st?.remote_empty ? "空" : fmtBytes(st?.remote_size)}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-muted-foreground">上次推送</span>
            <span>{fmtWhen(st?.last_push)}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-muted-foreground">远端更新于</span>
            <span>{fmtWhen(st?.remote_updated)}</span>
          </div>
        </div>
        <div className="flex items-center gap-2">
          {st?.in_sync === true ? (
            <Badge variant="outline" className="gap-1 text-emerald-500">
              <CheckCircle2 className="size-3" /> 本机与远端一致
            </Badge>
          ) : st?.remote_reachable && !st?.remote_empty ? (
            <Badge variant="outline" className="gap-1 text-amber-500">
              <Database className="size-3" /> 有未同步改动
            </Badge>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center gap-2 border-border/50 border-t pt-3">
          <Button size="sm" disabled={!st?.enabled || !configured || running} onClick={() => void push()}>
            {running && job?.kind === "push" ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <CloudUpload className="size-4" />
            )}
            推送到远端
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={!st?.enabled || !configured || running}
            onClick={() => void pull()}
          >
            {running && job?.kind === "pull" ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <CloudDownload className="size-4" />
            )}
            从远端拉取
          </Button>
          {!configured ? (
            <span className="text-muted-foreground text-xs">先填好地址、Token、加密密码并保存</span>
          ) : null}
        </div>

        {/* 进度 */}
        {job ? (
          <div className="flex flex-col gap-2 rounded-lg border border-border/50 bg-background/40 p-3">
            <div className="flex items-center justify-between text-xs">
              <span className="font-medium">
                {job.kind === "push" ? "推送" : "拉取"} · {job.phase}
              </span>
              <span className="tabular-nums text-muted-foreground">{pct}%</span>
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={cn(
                  "h-full rounded-full transition-all duration-300",
                  job.ok && job.finished ? "bg-emerald-500" : job.error ? "bg-rose-500" : "bg-primary",
                )}
                style={{ width: `${job.finished ? 100 : pct}%` }}
              />
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-muted-foreground tabular-nums">
              <span>
                分片 {job.done}/{job.total}
              </span>
              {job.skipped > 0 ? <span>增量跳过 {job.skipped}</span> : null}
              <span>{fmtBytes(job.bytes)}</span>
              {running ? <span>{fmtBytes(job.speed_bps)}/s</span> : null}
            </div>
            {job.error ? <div className="text-[11px] text-rose-500">{job.error}</div> : null}
            {job.summary ? <div className="text-[11px] text-emerald-500">{job.summary}</div> : null}
          </div>
        ) : null}
      </Panel>

      <p className="text-muted-foreground text-xs">
        提示：拉取导入会用远端备份整体替换本机配置表（事务内完成，失败自动回滚）。导入后 LLM
        与代理池会热重载，少数设置建议重启服务完全生效。
      </p>
    </div>
  );
}
