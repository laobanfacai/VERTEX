"use client";

import * as React from "react";
import { toast } from "sonner";
import { ZapIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { api } from "@/lib/api";
import type { GuardAutoAllowState } from "@/lib/types";

// 剩余秒数 → 「2 小时 13 分」人类可读。
function fmtRemaining(sec: number): string {
  if (sec <= 0) return "";
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (h > 0) return m > 0 ? `${h} 小时 ${m} 分` : `${h} 小时`;
  if (m > 0) return `${m} 分`;
  return `${sec} 秒`;
}

const EMPTY: GuardAutoAllowState = {
  enabled: false,
  expires_at: 0,
  remaining_seconds: 0,
};

/**
 * AutoAllowCard — 一键放行（guard auto-allow）开关。
 * 开启后，命中拦截范围但无规则命中、本应转人工审批的命令，会在有效期内被系统
 * 自动批准（审计 decision_source=auto_allow，可与人工/模型/规则裁决区分）。deny
 * 规则不受影响。到期后后端惰性自动恢复人工审批，这里每 30s 刷新一次状态与倒计时。
 */
export function AutoAllowCard() {
  const [state, setState] = React.useState<GuardAutoAllowState>(EMPTY);
  const [hours, setHours] = React.useState("4");
  const [busy, setBusy] = React.useState(false);
  const [loaded, setLoaded] = React.useState(false);

  const refresh = React.useCallback(async () => {
    try {
      const s = await api.guardAutoAllow();
      setState(s ?? EMPTY);
    } catch {
      // 读取失败不打扰用户，保持上一状态/默认关闭。
    } finally {
      setLoaded(true);
    }
  }, []);

  React.useEffect(() => {
    void refresh();
    const t = setInterval(() => void refresh(), 30_000);
    return () => clearInterval(t);
  }, [refresh]);

  async function toggle(next: boolean) {
    setBusy(true);
    try {
      const s = await api.setGuardAutoAllow(next, next ? Number(hours) : 0);
      setState(s ?? EMPTY);
      toast.success(
        next
          ? `已开启一键放行，有效 ${fmtRemaining(s?.remaining_seconds ?? 0) || `${hours} 小时`}`
          : "已关闭一键放行，恢复人工审批",
      );
    } catch (e) {
      toast.error(`操作失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
    }
  }

  const remaining = fmtRemaining(state.remaining_seconds);

  return (
    <div
      className={`flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-2.5 ${
        state.enabled ? "border-amber-400/70 bg-amber-50/60 dark:bg-amber-950/25" : "bg-muted/40"
      }`}
    >
      <div className="flex min-w-0 items-center gap-2 text-sm">
        <ZapIcon
          className={`h-4 w-4 shrink-0 ${
            state.enabled ? "text-amber-600 dark:text-amber-400" : "text-muted-foreground"
          }`}
        />
        <span className="shrink-0 font-medium">一键放行</span>
        {state.enabled ? (
          <Badge variant="outline" className="shrink-0 border-amber-400/70 text-amber-700 dark:text-amber-400">
            无人值守 · 剩余 {remaining || "不足 1 分"}
          </Badge>
        ) : (
          <span className="truncate text-muted-foreground">
            开启后「转人工」的命令在有效期内自动批准，deny 规则仍拦截；到期自动恢复人工审批
          </span>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {!state.enabled && (
          <Select value={hours} onValueChange={setHours} disabled={busy || !loaded}>
            <SelectTrigger className="h-8 w-[92px]">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="2">2 小时</SelectItem>
              <SelectItem value="4">4 小时</SelectItem>
              <SelectItem value="8">8 小时</SelectItem>
            </SelectContent>
          </Select>
        )}
        <Switch checked={state.enabled} disabled={busy || !loaded} onCheckedChange={toggle} aria-label="一键放行开关" />
      </div>
    </div>
  );
}
