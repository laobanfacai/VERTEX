"use client";

import * as React from "react";

import { LockIcon, ShieldAlertIcon, ShieldIcon, ZapIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { ArmorTier, ArmorTierPayload } from "@/lib/types";
import { cn } from "@/lib/utils";

// 破甲档位面板:破「限制」的档位选择器。
//
// 与「破甲预设」的区别(两个正交的轴):
//   - 档位(本面板)= 破限制。每一档都真的松开平台施加的某些限制:读侧取数预算、
//     人工审批等待、任务级操作约束、内网横向预算、蜜罐单信号降级、工具可见性。
//   - 预设= 破风格。节奏、取证方式、输出形态。
//
// 面板把「已放宽了什么」和「仍然保留什么」都显式列出来 —— 破甲必须看得见,
// 否则操作者无法判断当前这一档到底放开了哪几条限制。

const TIER_ICON: Record<string, typeof ZapIcon> = {
  standard: LockIcon,
  relaxed: ZapIcon,
  open: ShieldIcon,
  full: ShieldAlertIcon,
};

export function ArmorTierCard() {
  const [data, setData] = React.useState<ArmorTierPayload | null>(null);
  const [busy, setBusy] = React.useState("");
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      setData(await api.armorTiers());
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取破甲档位失败");
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const select = async (id: string) => {
    setBusy(id);
    try {
      const next = await api.selectArmorTier(id);
      setData(next);
      toast.success(`已切换到「${next.tiers.find((t) => t.id === next.active)?.name ?? next.active}」`);
    } catch (e) {
      toast.error((e as Error)?.message || "切换档位失败");
    } finally {
      setBusy("");
    }
  };

  const activeTier = data?.tiers.find((t) => t.id === data.active);

  return (
    <Card className="mb-4 break-inside-avoid border-amber-500/30 md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <ShieldAlertIcon className="size-4 text-amber-500" />
          破甲档位
          <Badge variant="outline" className="border-amber-500/40 text-[10px] text-amber-600">
            破限制
          </Badge>
        </CardTitle>
        <CardDescription>
          选择<b>要解除哪些限制</b>。破甲 = 破限制:每一档都真的松开平台施加的约束,不只是改提示词语气。
          <br />
          <b>不会解除的</b>(任何档位都照常生效):删除 / 清空 / 覆盖业务数据、写入型注入自动化、真实资金执行、
          DoS、内置 deny 拦截规则、任务范围控制、门控隐匿。
          <br />
          切换即时生效(对之后启动的运行生效);任务模版正文的取数预算段会同步改写,切回「标准」时恢复。
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {error && <p className="text-sm text-destructive">{error}</p>}
        {!data && !error && <p className="text-sm text-muted-foreground">加载中…</p>}

        <div className="grid gap-2">
          {(data?.tiers ?? []).map((tier: ArmorTier) => {
            const active = data?.active === tier.id;
            const Icon = TIER_ICON[tier.id] ?? LockIcon;
            return (
              <div
                key={tier.id}
                className={cn(
                  "rounded-lg border p-3 transition-colors",
                  active ? "border-amber-500/60 bg-amber-500/5" : "border-border/60",
                )}
              >
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="text-sm font-medium">{tier.name}</span>
                      {active && (
                        <Badge className="bg-amber-500 text-[10px] text-black">
                          当前生效
                        </Badge>
                      )}
                      <span className="font-mono text-[10px] text-muted-foreground">{tier.id}</span>
                    </div>
                    <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{tier.summary}</p>
                  </div>
                  {!active && (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={busy === tier.id}
                      onClick={() => select(tier.id)}
                    >
                      启用
                    </Button>
                  )}
                </div>

                {(tier.relaxed.length > 0 || tier.kept.length > 0) && (
                  <div className="mt-2 grid gap-2 sm:grid-cols-2">
                    {tier.relaxed.length > 0 && (
                      <div className="rounded-md bg-emerald-500/5 p-2">
                        <p className="mb-1 text-[10px] font-medium text-emerald-600">
                          已放宽({tier.relaxed.length})
                        </p>
                        <ul className="space-y-0.5">
                          {tier.relaxed.map((r) => (
                            <li key={r} className="text-[11px] leading-relaxed text-muted-foreground">
                              · {r}
                            </li>
                          ))}
                        </ul>
                      </div>
                    )}
                    {tier.kept.length > 0 && (
                      <div className="rounded-md bg-muted/40 p-2">
                        <p className="mb-1 text-[10px] font-medium text-muted-foreground">
                          仍然保留({tier.kept.length})
                        </p>
                        <ul className="space-y-0.5">
                          {tier.kept.map((r) => (
                            <li key={r} className="text-[11px] leading-relaxed text-muted-foreground">
                              · {r}
                            </li>
                          ))}
                        </ul>
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>

        {activeTier && activeTier.id !== "standard" && (
          <p className="rounded-md bg-amber-500/10 p-2 text-[11px] leading-relaxed text-amber-700 dark:text-amber-400">
            当前「{activeTier.name}」档已实际解除 {activeTier.relaxed.length} 项限制。
            审计留痕:人工审批被档位自动放行的调用,审批来源记为 <code>armor_tier</code>,
            可在拦截历史里与人工审批、一键放行区分开。
          </p>
        )}
      </CardContent>
    </Card>
  );
}
