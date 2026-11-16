"use client";

import * as React from "react";

import { Activity, Eraser, Loader2, Plus, RefreshCw, Save, Timer, Trash2, Waypoints, Zap } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import type { ProxyNode, ProxyNodeTraffic, ProxySub } from "@/lib/types";
import { cn } from "@/lib/utils";

function Panel({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn("vx-glass rounded-xl border border-border/60 p-4", className)}>{children}</div>;
}

function fmtBytes(n: number): string {
  if (!n || n < 0) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 2)} ${u[i]}`;
}

type Status = {
  enabled: boolean;
  waf_switch: boolean;
  running: boolean;
  local_proxy: string;
  sub_count: number;
  node_count: number;
};

function fmtWhen(iso: string): string {
  const t = new Date(iso).getTime();
  if (!t || t < 86_400_000) return "从未拉取";
  return new Date(iso).toLocaleString();
}

export default function ProxyPoolPage() {
  const [status, setStatus] = React.useState<Status | null>(null);
  const [subs, setSubs] = React.useState<ProxySub[]>([]);
  const [nodes, setNodes] = React.useState<ProxyNode[]>([]);
  const [current, setCurrent] = React.useState("");
  const [traffic, setTraffic] = React.useState<ProxyNodeTraffic[]>([]);
  const [trafTotal, setTrafTotal] = React.useState<{ up: number; down: number }>({ up: 0, down: 0 });
  const [name, setName] = React.useState("");
  const [url, setUrl] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [healthInt, setHealthInt] = React.useState("");
  const [pullInt, setPullInt] = React.useState("");
  const [savingCfg, setSavingCfg] = React.useState(false);

  const loadStatus = React.useCallback(async () => {
    try {
      setStatus(await api.proxyPoolStatus());
    } catch (e) {
      toast.error(`读取状态失败：${(e as Error).message}`);
    }
  }, []);

  const loadSubs = React.useCallback(async () => {
    try {
      setSubs(await api.proxyPoolSubs());
    } catch {
      /* ignore */
    }
  }, []);

  const loadNodes = React.useCallback(async () => {
    try {
      const r = await api.proxyPoolNodes();
      if (r.ok) {
        setNodes(r.nodes ?? []);
        setCurrent(r.current ?? "");
      } else {
        setNodes([]);
        setCurrent("");
      }
    } catch {
      setNodes([]);
    }
  }, []);

  const loadTraffic = React.useCallback(async () => {
    try {
      const r = await api.proxyPoolTraffic();
      if (r.ok) {
        setTraffic(r.nodes ?? []);
        setTrafTotal({ up: r.total_up ?? 0, down: r.total_down ?? 0 });
      }
    } catch {
      /* ignore */
    }
  }, []);

  const loadSettings = React.useCallback(async () => {
    try {
      const r = await api.proxyPoolSettings();
      if (r.ok) {
        setHealthInt(String(r.health_interval_s || ""));
        setPullInt(String(r.pull_interval_s || ""));
      }
    } catch {
      /* ignore */
    }
  }, []);

  React.useEffect(() => {
    void loadStatus();
    void loadSubs();
    void loadSettings();
  }, [loadStatus, loadSubs, loadSettings]);

  React.useEffect(() => {
    if (status?.running) void loadNodes();
  }, [status?.running, loadNodes]);

  // Poll per-node traffic while the pool runs.
  React.useEffect(() => {
    if (!status?.running) return;
    void loadTraffic();
    const t = setInterval(() => void loadTraffic(), 4000);
    return () => clearInterval(t);
  }, [status?.running, loadTraffic]);

  async function togglePool(on: boolean) {
    setBusy(true);
    try {
      await api.proxyPoolEnable(on);
      toast.success(on ? "代理池已启用，全局出口已切到节点池" : "代理池已停用，已恢复直连");
      await loadStatus();
      if (on) setTimeout(() => void loadNodes(), 1500);
    } catch (e) {
      toast.error(`切换失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }

  async function toggleWAF(on: boolean) {
    try {
      await api.proxyPoolSetWAFSwitch(on);
      toast.success(on ? "已开启：命中 WAF 自动切换节点" : "已关闭 WAF 自动切换");
      await loadStatus();
    } catch (e) {
      toast.error(`切换失败：${(e as Error).message}`);
    }
  }

  async function addSub() {
    if (!url.trim()) {
      toast.error("请填写订阅链接");
      return;
    }
    setBusy(true);
    try {
      const r = await api.proxyPoolAddSub({ name: name.trim(), url: url.trim() });
      if (r.reload_error) toast.warning(`订阅已保存，但代理核重载提示：${r.reload_error}`);
      else toast.success("订阅已添加");
      setName("");
      setUrl("");
      await loadStatus();
      await loadSubs();
    } catch (e) {
      toast.error(`添加失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }

  async function toggleSub(s: ProxySub) {
    try {
      await api.proxyPoolSetSubEnabled(s.id, !s.enabled);
      await loadSubs();
      await loadStatus();
    } catch (e) {
      toast.error(`切换失败：${(e as Error).message}`);
    }
  }

  async function removeSub(s: ProxySub) {
    try {
      await api.proxyPoolDeleteSub(s.id);
      toast.success("订阅已删除");
      await loadSubs();
      await loadStatus();
    } catch (e) {
      toast.error(`删除失败：${(e as Error).message}`);
    }
  }

  async function testNow() {
    setTesting(true);
    try {
      await api.proxyPoolTest();
      toast.success("已触发测活");
      setTimeout(() => void loadNodes(), 2000);
    } catch (e) {
      toast.error(`测活失败：${(e as Error).message}`);
    } finally {
      setTesting(false);
    }
  }

  async function refreshSubs() {
    setBusy(true);
    try {
      await api.proxyPoolRefresh();
      toast.success("已拉取最新订阅");
      await loadSubs();
      await loadStatus();
      setTimeout(() => void loadNodes(), 1500);
    } catch (e) {
      toast.error(`拉取失败：${(e as Error).message}`);
    } finally {
      setBusy(false);
    }
  }

  async function saveSettings() {
    const hi = Number(healthInt);
    const pi = Number(pullInt);
    if (healthInt && (!Number.isFinite(hi) || hi < 30 || hi > 3600)) {
      toast.error("测活间隔需在 30–3600 秒之间");
      return;
    }
    if (pullInt && (!Number.isFinite(pi) || pi < 300 || pi > 86400)) {
      toast.error("拉取间隔需在 300–86400 秒之间");
      return;
    }
    setSavingCfg(true);
    try {
      const r = await api.proxyPoolSaveSettings({
        health_interval_s: healthInt ? hi : 0,
        pull_interval_s: pullInt ? pi : 0,
      });
      setHealthInt(String(r.health_interval_s || ""));
      setPullInt(String(r.pull_interval_s || ""));
      toast.success(status?.running ? "已保存，并已热重载到代理核" : "已保存，下次启用时生效");
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSavingCfg(false);
    }
  }

  async function resetTraffic() {
    try {
      await api.proxyPoolTrafficReset();
      setTraffic([]);
      setTrafTotal({ up: 0, down: 0 });
      toast.success("流量统计已清零");
      setTimeout(() => void loadTraffic(), 500);
    } catch (e) {
      toast.error(`清零失败：${(e as Error).message}`);
    }
  }

  const aliveCount = nodes.filter((n) => n.alive).length;
  const trafMax = Math.max(1, ...traffic.map((n) => n.up + n.down));

  function delayTone(ms: number): string {
    if (ms <= 0) return "text-muted-foreground";
    if (ms < 300) return "text-emerald-500";
    if (ms < 800) return "text-amber-500";
    return "text-rose-500";
  }

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 p-4">
      <div className="flex items-center gap-2">
        <Waypoints className="size-5 text-primary" />
        <h1 className="font-semibold text-lg">订阅代理池</h1>
        <Badge variant="outline" className="ml-1">
          内置 mihomo 核
        </Badge>
      </div>
      <p className="text-muted-foreground text-sm">
        一条订阅 =
        一个分享链接。节点解析、测活、自动拉取与多节点选路由内置代理核托管；开启后所有目标流量经节点池出站，命中 WAF
        可自动切换节点。
      </p>

      {/* 总开关 */}
      <Panel className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-4">
          <div>
            <div className="font-medium text-sm">启用代理池</div>
            <div className="text-muted-foreground text-xs">
              开启后全局出口指向 {status?.local_proxy ?? "本地节点池"}
            </div>
          </div>
          <Switch checked={!!status?.enabled} disabled={busy} onCheckedChange={togglePool} />
        </div>
        <div className="flex items-center justify-between gap-4">
          <div>
            <div className="font-medium text-sm">命中 WAF 自动切换节点</div>
            <div className="text-muted-foreground text-xs">
              检测到 403/406/429 + WAF 指纹或 429 限流时，自动换到下一个存活节点（20 秒冷却）
            </div>
          </div>
          <Switch checked={!!status?.waf_switch} disabled={!status?.enabled} onCheckedChange={toggleWAF} />
        </div>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground text-xs">
          <span>
            运行状态：
            <span className={status?.running ? "text-emerald-500" : "text-muted-foreground"}>
              {status?.running ? "运行中" : "未运行"}
            </span>
          </span>
          <span>订阅：{status?.sub_count ?? 0} 条</span>
          <span>节点：{status?.node_count ?? 0} 个</span>
          {status?.running && <span>存活：{aliveCount} 个</span>}
        </div>
      </Panel>

      {/* 核调优 */}
      <Panel className="flex flex-col gap-3">
        <div className="flex items-center gap-2">
          <Timer className="size-4 text-primary" />
          <div className="font-medium text-sm">核调优</div>
          <span className="text-muted-foreground text-xs">改动后自动热重载到代理核，无需重启</span>
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-muted-foreground text-xs">测活间隔（秒，30–3600）</span>
            <Input
              type="number"
              min={30}
              max={3600}
              inputMode="numeric"
              placeholder="300"
              value={healthInt}
              onChange={(e) => setHealthInt(e.target.value)}
            />
            <span className="text-muted-foreground text-[11px]">每隔这么久自动 url-test 一遍节点延迟与存活</span>
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-muted-foreground text-xs">订阅拉取间隔（秒，300–86400）</span>
            <Input
              type="number"
              min={300}
              max={86400}
              inputMode="numeric"
              placeholder="1800"
              value={pullInt}
              onChange={(e) => setPullInt(e.target.value)}
            />
            <span className="text-muted-foreground text-[11px]">每隔这么久自动从分享链接重新拉取最新节点</span>
          </label>
        </div>
        <div className="flex justify-end">
          <Button size="sm" onClick={saveSettings} disabled={savingCfg}>
            {savingCfg ? <Loader2 className="animate-spin" /> : <Save />}
            保存并应用
          </Button>
        </div>
      </Panel>

      {/* 添加订阅 */}
      <Panel className="flex flex-col gap-3">
        <div className="font-medium text-sm">添加订阅</div>
        <div className="flex flex-col gap-2 sm:flex-row">
          <Input
            placeholder="备注名（可选）"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="sm:w-48"
          />
          <Input
            placeholder="订阅链接（http/https）"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            className="flex-1"
          />
          <Button onClick={addSub} disabled={busy}>
            {busy ? <Loader2 className="animate-spin" /> : <Plus />}
            添加
          </Button>
        </div>
      </Panel>

      {/* 订阅列表 */}
      <Panel className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <div className="font-medium text-sm">订阅列表</div>
          <Button size="sm" variant="outline" onClick={refreshSubs} disabled={busy}>
            <RefreshCw className={cn("size-4", busy && "animate-spin")} />
            拉取最新
          </Button>
        </div>
        {subs.length === 0 ? (
          <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
            还没有订阅，添加一条分享链接试试。
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {subs.map((s) => (
              <div key={s.id} className="flex items-center gap-3 rounded-lg border border-border/60 px-3 py-2">
                <Switch checked={s.enabled} onCheckedChange={() => void toggleSub(s)} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-medium text-sm">{s.name || "未命名订阅"}</span>
                    <Badge variant="outline">{s.node_count} 节点</Badge>
                  </div>
                  <div className="truncate font-mono text-muted-foreground text-xs">{s.url}</div>
                  <div className="text-muted-foreground text-xs">更新：{fmtWhen(s.last_fetched)}</div>
                </div>
                <Button size="icon" variant="outline" aria-label="删除订阅" onClick={() => void removeSub(s)}>
                  <Trash2 className="text-destructive" />
                </Button>
              </div>
            ))}
          </div>
        )}
      </Panel>

      {/* 节点测活 */}
      <Panel className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <div className="font-medium text-sm">节点测活</div>
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => void loadNodes()} disabled={!status?.running}>
              <RefreshCw className="size-4" />
              刷新
            </Button>
            <Button size="sm" onClick={testNow} disabled={!status?.running || testing}>
              {testing ? <Loader2 className="animate-spin" /> : <Zap />}
              立即测活
            </Button>
          </div>
        </div>
        {!status?.running ? (
          <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
            代理池未运行，启用后可查看节点延迟。
          </div>
        ) : nodes.length === 0 ? (
          <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
            暂无节点数据，点「立即测活」后稍等刷新。
          </div>
        ) : (
          <div className="max-h-96 overflow-auto rounded-lg border border-border/60">
            <table className="w-full text-sm">
              <thead className="sticky top-0 bg-background/80 backdrop-blur">
                <tr className="text-left text-muted-foreground text-xs">
                  <th className="px-3 py-2">节点</th>
                  <th className="px-3 py-2">类型</th>
                  <th className="px-3 py-2">延迟</th>
                  <th className="px-3 py-2">状态</th>
                </tr>
              </thead>
              <tbody>
                {nodes.map((n) => (
                  <tr key={n.name} className={cn("border-border/40 border-t", n.current && "bg-primary/5")}>
                    <td className="max-w-[18rem] truncate px-3 py-2">
                      {n.name}
                      {n.current && (
                        <Badge variant="outline" className="ml-2 text-primary">
                          当前
                        </Badge>
                      )}
                    </td>
                    <td className="px-3 py-2 text-muted-foreground">{n.type}</td>
                    <td className={cn("px-3 py-2 tabular-nums", delayTone(n.delay_ms))}>
                      {n.delay_ms > 0 ? `${n.delay_ms} ms` : "—"}
                    </td>
                    <td className="px-3 py-2">
                      <span className={n.alive ? "text-emerald-500" : "text-muted-foreground"}>
                        {n.alive ? "存活" : "不可用"}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {/* 节点流量统计 */}
      <Panel className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Activity className="size-4 text-primary" />
            <div className="font-medium text-sm">节点流量统计</div>
          </div>
          <div className="flex items-center gap-3">
            <span className="text-muted-foreground text-xs">
              总计 ↑ {fmtBytes(trafTotal.up)} · ↓ {fmtBytes(trafTotal.down)}
            </span>
            <Button
              size="sm"
              variant="outline"
              onClick={resetTraffic}
              disabled={!status?.running}
              aria-label="一键清零"
            >
              <Eraser className="size-4" />
              一键清零
            </Button>
          </div>
        </div>
        {!status?.running ? (
          <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
            代理池未运行，启用后按节点累计上下行流量。
          </div>
        ) : traffic.length === 0 ? (
          <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground text-sm">
            暂无流量，等目标流量经过节点后自动累计（每 4 秒刷新）。
          </div>
        ) : (
          <div className="max-h-96 overflow-auto rounded-lg border border-border/60">
            <table className="w-full text-sm">
              <thead className="sticky top-0 bg-background/80 backdrop-blur">
                <tr className="text-left text-muted-foreground text-xs">
                  <th className="px-3 py-2">节点</th>
                  <th className="px-3 py-2">上行</th>
                  <th className="px-3 py-2">下行</th>
                  <th className="px-3 py-2">合计</th>
                </tr>
              </thead>
              <tbody>
                {traffic.map((n) => {
                  const tot = n.up + n.down;
                  return (
                    <tr key={n.name} className="border-border/40 border-t">
                      <td className="relative max-w-[18rem] truncate px-3 py-2">
                        <span
                          aria-hidden
                          className="absolute inset-y-1 left-0 rounded-r bg-primary/10"
                          style={{ width: `${Math.round((tot / trafMax) * 100)}%` }}
                        />
                        <span className="relative">{n.name}</span>
                      </td>
                      <td className="px-3 py-2 text-muted-foreground tabular-nums">{fmtBytes(n.up)}</td>
                      <td className="px-3 py-2 text-muted-foreground tabular-nums">{fmtBytes(n.down)}</td>
                      <td className="px-3 py-2 font-medium tabular-nums">{fmtBytes(tot)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}
