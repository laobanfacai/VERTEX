"use client";

import * as React from "react";

import { BugIcon, EyeIcon, ShieldBanIcon, ShieldCheckIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import type { HoneypotAsset, HoneypotDisposition } from "@/lib/types";
import { cn } from "@/lib/utils";

// 蜜罐处置面板:把「疑似蜜罐」虚标从只读标记变成可操作的决定。
//
// 处置纪律(与 agent 侧 plannerHoneypotRules 一致):
// 单信号(静态签名)只降级交互——不投递载荷、不爆破、不利用;
// 双信号才确认蜜罐并封锁方向。
// 这里给操作者四个档:未处置 / 持续观察 / 确认封锁 / 判为误报。
// 处置只决定"要不要在这个方向继续花资源",不改变审批、拦截、范围控制或门控。

const OPTIONS: {
  value: HoneypotDisposition;
  label: string;
  hint: string;
  tone: string;
}[] = [
  {
    value: "",
    label: "未处置",
    hint: "按默认纪律:单信号只降级交互,继续观察",
    tone: "text-muted-foreground",
  },
  {
    value: "watch",
    label: "持续观察",
    hint: "只用被动/只读手段观察,不投递/不爆破/不利用",
    tone: "text-amber-600 dark:text-amber-400",
  },
  {
    value: "block",
    label: "确认封锁",
    hint: "已确认是蜜罐,停止在该方向派任何意图",
    tone: "text-red-600 dark:text-red-400",
  },
  {
    value: "false_positive",
    label: "判为误报",
    hint: "按正常资产对待,不再降级",
    tone: "text-emerald-600 dark:text-emerald-400",
  },
];

function optionOf(v: HoneypotDisposition) {
  return OPTIONS.find((o) => o.value === v) ?? OPTIONS[0];
}

function toastFor(disposition: HoneypotDisposition): string {
  if (disposition === "block") return "已确认蜜罐,该方向将被封锁";
  if (disposition === "false_positive") return "已标为误报,恢复正常交互";
  if (disposition === "watch") return "已设为持续观察";
  return "已清除处置决定";
}

export function HoneypotDispositionPanel({
  taskId = "",
  onCountChange,
  className,
}: {
  taskId?: string | number;
  onCountChange?: (n: number) => void;
  className?: string;
}) {
  const [assets, setAssets] = React.useState<HoneypotAsset[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [busy, setBusy] = React.useState<number | null>(null);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.honeypotAssets(taskId, 0, 200);
      setAssets(list);
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取蜜罐清单失败");
    } finally {
      setLoading(false);
    }
  }, [taskId]);

  React.useEffect(() => {
    void load();
  }, [load]);

  const setDisposition = async (asset: HoneypotAsset, disposition: HoneypotDisposition) => {
    setBusy(asset.id);
    try {
      await api.setHoneypotDisposition(asset.id, disposition);
      // 就地更新,避免整表重拉导致行闪烁。
      setAssets((prev) => prev.map((a) => (a.id === asset.id ? { ...a, disposition } : a)));
      toast.success(toastFor(disposition));
    } catch (e) {
      toast.error((e as Error)?.message || "设置处置失败");
    } finally {
      setBusy(null);
    }
  };

  const counts = React.useMemo(() => {
    const c = { total: assets.length, watch: 0, block: 0, fp: 0, unset: 0 };
    for (const a of assets) {
      if (a.disposition === "watch") c.watch++;
      else if (a.disposition === "block") c.block++;
      else if (a.disposition === "false_positive") c.fp++;
      else c.unset++;
    }
    return c;
  }, [assets]);

  React.useEffect(() => {
    onCountChange?.(counts.total);
  }, [counts.total, onCountChange]);

  return (
    <Card className={className}>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle className="flex items-center gap-2 text-base">
          <BugIcon className="size-4" /> 蜜罐处置
          <span className="tabular-nums text-xs font-normal text-muted-foreground">
            {counts.total}
          </span>
        </CardTitle>
        <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
          {counts.unset > 0 && (
            <Badge variant="secondary" className="text-[10px]">
              未处置 {counts.unset}
            </Badge>
          )}
          {counts.watch > 0 && (
            <Badge
              variant="secondary"
              className="bg-amber-500/15 text-[10px] text-amber-700 dark:text-amber-400"
            >
              观察 {counts.watch}
            </Badge>
          )}
          {counts.block > 0 && (
            <Badge
              variant="secondary"
              className="bg-red-500/15 text-[10px] text-red-700 dark:text-red-400"
            >
              封锁 {counts.block}
            </Badge>
          )}
          {counts.fp > 0 && (
            <Badge
              variant="secondary"
              className="bg-emerald-500/15 text-[10px] text-emerald-700 dark:text-emerald-400"
            >
              误报 {counts.fp}
            </Badge>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-3 p-0">
        {error && <p className="px-6 py-2 text-sm text-destructive">{error}</p>}
        <p className="px-6 text-[11px] leading-relaxed text-muted-foreground">
          静态签名命中只算【单信号】,按纪律只降级交互;双信号才确认蜜罐并封锁方向。
          这里的处置决定只影响平台要不要在这个方向继续花资源 ——
          人工审批、拦截规则、落地校验、范围控制、伪装门控全部照常生效。
        </p>
        {assets.length === 0 ? (
          <p className="py-8 text-center text-sm text-muted-foreground">
            没有命中静态签名的疑似蜜罐资产。
          </p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>资产</TableHead>
                <TableHead>评分</TableHead>
                <TableHead>命中证据</TableHead>
                <TableHead className="w-44">处置</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {assets.map((a) => {
                const cur = optionOf(a.disposition);
                let evidence: string[] = [];
                try {
                  const parsed = JSON.parse(a.evidence || "[]");
                  if (Array.isArray(parsed)) evidence = parsed.map(String);
                } catch {
                  evidence = a.evidence ? [a.evidence] : [];
                }
                return (
                  <TableRow key={a.id}>
                    <TableCell className="max-w-[14rem]">
                      <div className="truncate font-mono text-xs" title={a.label}>
                        {a.label}
                      </div>
                      <div className="text-[10px] text-muted-foreground">#{a.id}</div>
                    </TableCell>
                    <TableCell>
                      <span className="font-mono text-xs tabular-nums">
                        {a.score.toFixed(2)}
                      </span>
                    </TableCell>
                    <TableCell className="max-w-[18rem]">
                      {evidence.length > 0 ? (
                        <div
                          className="truncate font-mono text-[10px] text-muted-foreground"
                          title={evidence.join("; ")}
                        >
                          {evidence.join("; ")}
                        </div>
                      ) : (
                        <span className="text-[11px] text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>
                      <Select
                        value={a.disposition ?? ""}
                        disabled={busy === a.id}
                        onValueChange={(v) => setDisposition(a, v as HoneypotDisposition)}
                      >
                        <SelectTrigger size="sm" aria-label="处置">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {OPTIONS.map((o) => (
                            <SelectItem key={o.value || "unset"} value={o.value}>
                              <span className={cn("font-medium", o.tone)}>{o.label}</span>
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <p className="mt-1 text-[10px] leading-snug text-muted-foreground">
                        {cur.hint}
                      </p>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
        {loading && assets.length === 0 && (
          <p className="pb-6 text-center text-sm text-muted-foreground">读取中…</p>
        )}
      </CardContent>
    </Card>
  );
}
