"use client";

import * as React from "react";
import { DatabaseIcon, RefreshCwIcon, ShieldAlertIcon } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { VulnIntelStatus } from "@/lib/types";

export default function VulnIntelPage() {
  const [status, setStatus] = React.useState<VulnIntelStatus | null>(null);
  const [busy, setBusy] = React.useState(false);
  const load = React.useCallback(async () => {
    try { setStatus(await api.vulnIntelStatus()); } catch (e) { toast.error(e instanceof Error ? e.message : "读取漏洞情报状态失败"); }
  }, []);
  React.useEffect(() => { void load(); const timer = window.setInterval(() => void load(), 15000); return () => window.clearInterval(timer); }, [load]);
  const sync = async () => {
    setBusy(true);
    try { await api.syncVulnIntel(); toast.success("已启动漏洞情报同步"); await load(); }
    catch (e) { toast.error(e instanceof Error ? e.message : "启动同步失败"); }
    finally { setBusy(false); }
  };
  const counts = status?.counts ?? {};
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6 p-6">
      <div className="flex items-start justify-between gap-4">
        <div><h1 className="text-2xl font-semibold">漏洞情报</h1><p className="text-muted-foreground mt-1 text-sm">持续同步公开情报并与任务资产指纹匹配；线索不等于漏洞，必须按目标实际版本验证。</p></div>
        <Button onClick={() => void sync()} disabled={busy || status?.syncing || status?.fast_lane_syncing}><RefreshCwIcon className={`mr-2 size-4 ${busy || status?.syncing || status?.fast_lane_syncing ? "animate-spin" : ""}`} />立即同步</Button>
      </div>
      <div className="grid gap-4 sm:grid-cols-3">
        {[["CVE 条目", counts.cves ?? 0], ["CISA KEV", counts.kev ?? 0], ["PoC 索引", counts.pocs ?? 0]].map(([label, value]) => <Card key={String(label)}><CardHeader className="pb-2"><CardDescription>{label}</CardDescription><CardTitle className="text-2xl">{Number(value).toLocaleString()}</CardTitle></CardHeader></Card>)}
      </div>
      <Card><CardHeader><CardTitle className="flex items-center gap-2"><DatabaseIcon className="size-4" />数据源同步状态</CardTitle><CardDescription>{status?.syncing ? "正在进行主同步。" : "主同步每 6 小时续传；近期高危快通道每 30 分钟检查一次。"}</CardDescription></CardHeader>
        <CardContent className="space-y-3">
          <p className="text-muted-foreground text-xs">快通道：{status?.fast_lane_syncing ? "同步中" : "待命"} · 每 {status?.fast_lane_interval_minutes ?? 30} 分钟；匹配结果会自动进入相关任务提示。</p>
          {(status?.sources ?? []).length === 0 && <p className="text-muted-foreground text-sm">尚无同步记录；首次同步正在后台启动。</p>}
          {(status?.sources ?? []).map((source) => <div key={source.source} className="flex flex-col gap-1 border-b pb-3 last:border-0 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-center gap-2"><ShieldAlertIcon className="text-muted-foreground size-4" /><span className="font-medium">{source.source.toUpperCase()}</span></div>
            <div className="text-muted-foreground text-xs">{source.last_sync_at ? new Date(source.last_sync_at).toLocaleString() : "等待首次同步"} · 已处理 {source.total_synced.toLocaleString()}</div>
            {source.last_error && <p className="text-destructive basis-full text-xs">{source.last_error}</p>}
          </div>)}
          <p className="text-muted-foreground text-xs">情报匹配不代表目标存在漏洞；Agent 必须核对产品与版本，并取得目标上的可复核证据后才能登记发现。</p>
        </CardContent>
      </Card>
    </div>
  );
}
