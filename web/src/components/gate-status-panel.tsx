"use client";

import * as React from "react";

import { CopyIcon, EyeOffIcon, KeyRoundIcon, RefreshCwIcon, ShieldHalfIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import type { GateStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

// 伪装门控状态面板:让"平台对外长什么样"这件事可见、可管。
//
// 这一层是【隐匿层】,不是认证层:
//   - 门控挡的是自动化指纹匹配(fofa/shodan/quake 扫到 / 就是 nginx 默认页);
//   - JWT 才是认证,过了门控后 JWT 流程一步不少。
// 两道互不替代。所以面板里没有任何"关闭认证/放行全部"的开关,只有:
// 看状态(开没开、入口路径、TTL、限速)、轮换入口(入口泄漏时的应急动作)。
//
// 握手口令永远不下发到前端 —— 状态响应里没有 token 字段。
// 非 admin 连入口路径都看不到(admin 才看得到,这是隐匿层的基本纪律)。

export function GateStatusPanel({ className }: { className?: string }) {
  const [status, setStatus] = React.useState<GateStatus | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [rotating, setRotating] = React.useState(false);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      setStatus(await api.gateStatus());
      setError("");
    } catch (e) {
      setError((e as Error)?.message || "读取门控状态失败");
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("已复制");
    } catch {
      toast.error("复制失败,请手动选择");
    }
  };

  const rotate = async () => {
    if (
      !window.confirm(
        "轮换门控入口?\n\n旧入口路径与所有已签发的门控 cookie 会立即失效,所有人需要用新入口重新握手登录。\n确认入口已泄漏、需要换门时再执行。",
      )
    )
      return;
    setRotating(true);
    try {
      const r = await api.gateRotate();
      toast.success("入口已轮换,旧 cookie 已全部失效");
      await load();
      if (r?.path) await copy(r.path);
    } catch (e) {
      toast.error((e as Error)?.message || "轮换失败");
    } finally {
      setRotating(false);
    }
  };

  const st = status;

  return (
    <Card className={cn("mb-4 break-inside-avoid md:mb-6", className)}>
      <CardHeader className="flex flex-row items-start justify-between gap-3">
        <div>
          <CardTitle className="flex items-center gap-2 text-base">
            <ShieldHalfIcon className="size-4" /> 伪装门控
          </CardTitle>
          <CardDescription className="mt-1 text-xs">
            反测绘隐匿层:未过门控的请求一律返回逐字节固定的假 nginx 欢迎页。
            这是隐匿不是认证 —— 过了门控后 JWT 认证、审批、拦截、范围控制一步不少。
          </CardDescription>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button variant="outline" size="sm" onClick={load} disabled={loading} aria-label="刷新门控状态">
            <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
          </Button>
          {st?.enabled && (
            <Button variant="destructive" size="sm" onClick={rotate} disabled={rotating}>
              <KeyRoundIcon className="size-3.5" /> 轮换入口
            </Button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {error && <p className="text-xs text-destructive">{error}</p>}
        {!st && !error && <p className="text-xs text-muted-foreground">读取中…</p>}

        {st && !st.enabled && (
          <div className="rounded-md border border-amber-500/30 bg-amber-500/5 p-3 text-xs">
            <p className="font-medium text-amber-700 dark:text-amber-400">门控未启用</p>
            <p className="mt-1 text-muted-foreground">
              当前监听地址是回环,或启动时设置了 WSARTEX_GATE=off。
              这意味着 / 与 /api/* 直接暴露 —— 本机开发无所谓,对外暴露前必须开启。
            </p>
          </div>
        )}

        {st?.enabled && (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Badge
                variant="secondary"
                className="bg-emerald-500/15 text-[10px] text-emerald-700 dark:text-emerald-400"
              >
                已启用
              </Badge>
              {st.token_equals_path ? (
                <Badge variant="secondary" className="text-[10px]">
                  口令与入口同源
                </Badge>
              ) : (
                <Badge
                  variant="secondary"
                  className="bg-sky-500/15 text-[10px] text-sky-700 dark:text-sky-400"
                >
                  独立口令
                </Badge>
              )}
              {st.has_custom_token && (
                <span className="text-[10px] text-muted-foreground">
                  已配置 WSARTEX_GATE_TOKEN,口令与入口路径分离
                </span>
              )}
            </div>

            {/* 入口路径:非 admin 时后端不下发,这里显示占位。 */}
            <div className="rounded-md border border-border/60 bg-muted/30 p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs text-muted-foreground">入口路径</span>
                {st.path && (
                  <button
                    type="button"
                    onClick={() => copy(st.path)}
                    className="inline-flex items-center gap-1 rounded px-1 py-0.5 font-mono text-[10px] text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                  >
                    <CopyIcon className="size-3" /> 复制
                  </button>
                )}
              </div>
              {st.path ? (
                <p className="mt-1 break-all font-mono text-xs">{st.path}</p>
              ) : (
                <p className="mt-1 text-xs text-muted-foreground">
                  <EyeOffIcon className="mr-1 inline size-3" />
                  仅管理员可见(你当前不是管理员角色)
                </p>
              )}
              <p className="mt-2 text-[10px] leading-relaxed text-muted-foreground">
                握手口令永远不会下发到前端。默认配置下口令就是路径去掉{" "}
                <code className="font-mono">g-</code> 前缀 —— 所以这条路径本身就等于口令,不要外传、
                截图或贴到工单里。想让"知道入口"不等于"能进门",给平台配一个独立的
                WSARTEX_GATE_TOKEN。
              </p>
            </div>

            <dl className="grid gap-x-4 gap-y-2 text-xs sm:grid-cols-2">
              <Row label="cookie 有效期" value={`${st.ttl_hours} 小时`} />
              <Row label="cookie 名" value={st.cookie_name} mono />
              <Row label="口令尝试限速" value={`每 IP 每 ${st.rate_window_sec} 秒最多 ${st.rate_limit} 次`} />
              <Row label="门控豁免路径" value={st.exempt_paths.join("  ") || "—"} mono />
              <Row label="入口落盘" value={st.path_file || "—"} mono />
            </dl>
          </>
        )}
      </CardContent>
    </Card>
  );
}

function Row({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-3 border-b border-border/40 pb-1.5">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className={cn("truncate text-right", mono && "font-mono text-[11px]")} title={value}>
        {value}
      </dd>
    </div>
  );
}
