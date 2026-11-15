"use client";

import * as React from "react";

import { CircleCheck, CircleX, Globe, RefreshCw } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type { BrowserAgentStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

function StatusDot({ on }: { on: boolean }) {
  return on ? (
    <CircleCheck className="size-4 text-emerald-400" />
  ) : (
    <CircleX className="size-4 text-muted-foreground" />
  );
}

export default function BrowserAgentPage() {
  const [st, setSt] = React.useState<BrowserAgentStatus | null>(null);
  const [loading, setLoading] = React.useState(true);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      setSt(await api.browserAgentStatus());
    } catch (e) {
      toast.error(`加载失败：${(e as Error).message}`);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    load();
  }, [load]);

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
            <Globe className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">浏览器 Agent</h1>
            <p className="text-xs text-muted-foreground">
              内置 Playwright 浏览器通道的驾驶舱：Agent 通过它打开页面、点击、取证。这里是只读状态。
            </p>
          </div>
        </div>
        <Button size="sm" variant="outline" onClick={load} disabled={loading}>
          <RefreshCw className={cn("size-4", loading && "animate-spin")} /> 刷新
        </Button>
      </div>

      {st && (
        <>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {[
              { label: "浏览器通道", on: st.available, text: st.available ? "已就绪" : "未配置" },
              { label: "启用状态", on: st.enabled, text: st.enabled ? "已启用" : "已停用" },
              { label: "流量捕获", on: st.capture_on, text: st.capture_on ? "挂载中" : "未挂载" },
              { label: "可用工具", on: st.tool_count > 0, text: `${st.tool_count} 个` },
            ].map((c) => (
              <div key={c.label} className="vx-glass rounded-xl border border-border/60 p-4">
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">{c.label}</span>
                  <StatusDot on={c.on} />
                </div>
                <div className="mt-1 text-lg font-semibold">{c.text}</div>
              </div>
            ))}
          </div>

          <div className="vx-glass rounded-xl border border-border/60 p-4">
            <h2 className="mb-3 text-sm font-semibold">通道详情</h2>
            <dl className="grid gap-2 text-xs sm:grid-cols-2">
              <div className="flex justify-between gap-2 border-b border-border/40 py-1.5">
                <dt className="text-muted-foreground">传输方式</dt>
                <dd className="font-mono">{st.transport || "—"}</dd>
              </div>
              <div className="flex justify-between gap-2 border-b border-border/40 py-1.5">
                <dt className="text-muted-foreground">回连主机</dt>
                <dd className="font-mono">{st.callback_host || "—"}</dd>
              </div>
              <div className="flex justify-between gap-2 border-b border-border/40 py-1.5 sm:col-span-2">
                <dt className="text-muted-foreground">健康状态</dt>
                <dd className={st.health_error ? "text-rose-300" : "text-emerald-300"}>{st.health_error || "正常"}</dd>
              </div>
            </dl>
            {st.tools.length > 0 && (
              <div className="mt-3 flex flex-wrap gap-1.5">
                {st.tools.map((t) => (
                  <span
                    key={t}
                    className="rounded border border-border/60 bg-muted/30 px-2 py-0.5 font-mono text-[11px]"
                  >
                    {t}
                  </span>
                ))}
              </div>
            )}
          </div>

          <p className="text-xs text-muted-foreground">
            页面驱动由 Agent 在任务执行中通过该通道完成；如需启用或配置浏览器通道，前往「系统设置 · MCP」。
          </p>
        </>
      )}
    </div>
  );
}
