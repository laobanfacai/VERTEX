"use client";

import * as React from "react";

import { ShieldIcon, SparklesIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { ArmorPreset, ArmorPresetPayload, CustomArmorPreset } from "@/lib/types";
import { cn } from "@/lib/utils";

// 破甲预设面板:切换 Agent 的【方法论风格】。
//
// 这是「怎么测」的开关(节奏、取证方式、输出形态),不是「能不能测」的开关。
// 「能不能测」由【破甲档位】控制(见 armor-tier-card.tsx):档位解除的是取数预算 /
// 人工审批 / 操作约束 / 内网横向 / 蜜罐降级这些限制。
//
// 本面板只管风格:预设正文里不会出现「本次无需审批」这类越权措辞 —— 解除限制
// 是档位的事,而且档位解除的也只是限制,不是写侧红线。

const ROLE_LABEL: Record<string, string> = {
  planner: "规划者",
  worker: "执行者",
  mainagent: "主 Agent",
  goals: "目标整理",
};

export function ArmorPresetCard() {
  const [data, setData] = React.useState<ArmorPresetPayload | null>(null);
  const [busy, setBusy] = React.useState<string>("");
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      setData(await api.armorPresets());
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取破甲预设失败");
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const select = async (id: string) => {
    setBusy(id);
    try {
      await api.selectArmorPreset(id);
      toast.success("已切换破甲预设");
      await load();
    } catch (e) {
      toast.error((e as Error)?.message || "切换失败");
    } finally {
      setBusy("");
    }
  };

  const remove = async (p: CustomArmorPreset) => {
    if (!window.confirm(`删除预设「${p.name}」？`)) return;
    try {
      await api.deleteArmorPreset(p.id);
      toast.success("已删除");
      await load();
    } catch (e) {
      toast.error((e as Error)?.message || "删除失败");
    }
  };

  const all: (ArmorPreset | CustomArmorPreset)[] = [
    ...(data?.builtins ?? []),
    ...(data?.custom ?? []),
  ];

  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <SparklesIcon className="size-4" />
          破甲预设
          <Badge variant="outline" className="text-[10px]">
            破风格
          </Badge>
        </CardTitle>
        <CardDescription>
          切换 Agent 的<b>测试方法论与节奏</b>(怎么取证、怎么收敛、怎么写结论)。
          <br />
          它<b>只管风格</b>,不管权限 —— 「能解除哪些限制」在下面的<b>破甲档位</b>里选。
          <br />
          预设里没有、也不会有「关闭审批 / 默认放行 / 去授权锁」这类措辞;写侧红线
          (删除 / 清空 / 覆盖 / 资金执行)、拦截规则、范围控制、伪装门控任何档位都照常生效。
          <br />
          切换即时生效（对之后启动的运行生效）。
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        {error && <p className="text-sm text-destructive">{error}</p>}
        {!data && !error && <p className="text-sm text-muted-foreground">加载中…</p>}
        {all.map((p) => {
          const active = data?.active === p.id;
          const roles = Object.keys(p.prompt ?? {}).filter((r) => (p.prompt as Record<string, string>)?.[r]);
          return (
            <div
              key={p.id}
              className={cn(
                "flex items-start justify-between gap-3 rounded-lg border p-3",
                active ? "border-primary/60 bg-primary/5" : "",
              )}
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{p.name}</span>
                  {active && (
                    <Badge className="text-[10px]">
                      <ShieldIcon className="size-2.5" />
                      当前
                    </Badge>
                  )}
                  {(p.tags ?? []).map((t) => (
                    <Badge key={t} variant="secondary" className="text-[10px]">
                      {t}
                    </Badge>
                  ))}
                </div>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  {p.summary || p.description}
                </p>
                {roles.length > 0 && (
                  <p className="mt-1 text-[10px] text-muted-foreground">
                    作用于：{roles.map((r) => ROLE_LABEL[r] ?? r).join(" / ")}
                  </p>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-1">
                {!active && (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busy === p.id}
                    onClick={() => select(p.id)}
                  >
                    启用
                  </Button>
                )}
                {"updated_at" in p && (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => remove(p as CustomArmorPreset)}
                    aria-label={`删除预设 ${p.name}`}
                  >
                    <Trash2Icon className="size-3.5 text-muted-foreground hover:text-destructive" />
                  </Button>
                )}
              </div>
            </div>
          );
        })}
      </CardContent>
    </Card>
  );
}
