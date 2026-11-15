"use client";

import * as React from "react";

import { Antenna, Check, Copy, Globe, Plus, RefreshCw, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import type { OobDNSConfig, OobToken } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

function DNSConfigPanel() {
  const [cfg, setCfg] = React.useState<OobDNSConfig | null>(null);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    api
      .oobDNSConfig()
      .then(setCfg)
      .catch(() => setCfg({ enabled: false, zone: "", listen: "", answer_ip: "" }));
  }, []);

  async function save() {
    if (!cfg) return;
    setSaving(true);
    try {
      const next = await api.oobDNSConfigSet(cfg);
      setCfg(next);
      toast.success("DNS 带外配置已保存");
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSaving(false);
    }
  }

  if (!cfg) return null;
  return (
    <div className="vx-glass rounded-xl border border-border/60">
      <div className="flex items-center justify-between border-b border-border/40 px-3 py-2">
        <span className="flex items-center gap-2 text-xs font-medium">
          <Globe className="size-3.5 text-primary" /> DNS 带外（可选）
        </span>
        <label className="flex items-center gap-2 text-[11px] text-muted-foreground">
          <input
            type="checkbox"
            checked={cfg.enabled}
            onChange={(e) => setCfg({ ...cfg, enabled: e.target.checked })}
          />
          启用捕获器
        </label>
      </div>
      <div className="space-y-2 px-3 py-3">
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          配置区域后，令牌会多出 <code className="font-mono">&lt;token&gt;.&lt;区域&gt;</code> 的 DNS 回连 payload。
          捕获可走内置 UDP 监听（需自备权威 DNS 委派并放通端口），或由外部 DNS 日志器转发到{" "}
          <code className="font-mono">/api/public/oob-dns/&#123;token&#125;</code>。
        </p>
        <LabeledInput
          label="DNS 区域"
          placeholder="oob.example.com"
          value={cfg.zone}
          onChange={(v) => setCfg({ ...cfg, zone: v })}
        />
        <LabeledInput
          label="UDP 监听"
          placeholder=":5353（留空=不监听）"
          value={cfg.listen}
          onChange={(v) => setCfg({ ...cfg, listen: v })}
        />
        <LabeledInput
          label="A 记录回应 IP"
          placeholder="可选，如 1.2.3.4"
          value={cfg.answer_ip}
          onChange={(v) => setCfg({ ...cfg, answer_ip: v })}
        />
        <Button size="sm" onClick={save} disabled={saving} className="w-full">
          {saving ? "保存中…" : "保存配置"}
        </Button>
      </div>
    </div>
  );
}

function LabeledInput({
  label,
  placeholder,
  value,
  onChange,
}: {
  label: string;
  placeholder?: string;
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="w-28 shrink-0 text-[11px] text-muted-foreground">{label}</span>
      <input
        className="min-w-0 flex-1 rounded-md border border-border/60 bg-background/50 px-2 py-1 font-mono text-xs outline-none focus:border-primary/50"
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

const PAYLOAD_LABELS: Record<string, string> = {
  http_ssrf: "HTTP 回连 (SSRF)",
  curl: "命令注入 (curl)",
  wget_dns: "命令注入 (wget + 主机名)",
  xxe: "盲 XXE 外部实体",
  log4shell_url: "Log4Shell JNDI",
  dns_domain: "DNS 回连域名",
  dns_curl: "DNS 回连 (curl)",
  dns_nslookup: "DNS 回连 (nslookup + 主机)",
  log4shell_dns: "Log4Shell JNDI over DNS",
  xxe_dns: "盲 XXE over DNS",
};

function CopyField({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = React.useState(false);
  return (
    <div className="flex items-center gap-2 border-b border-border/40 px-3 py-2 last:border-0">
      <span className="w-40 shrink-0 text-[11px] text-muted-foreground">{label}</span>
      <code className="min-w-0 flex-1 truncate font-mono text-xs text-foreground">{value}</code>
      <button
        type="button"
        className="rounded p-1 text-muted-foreground hover:text-foreground"
        onClick={async () => {
          if (await copyText(value)) {
            setCopied(true);
            setTimeout(() => setCopied(false), 1200);
          }
        }}
      >
        {copied ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
      </button>
    </div>
  );
}

function fmtWhen(ms: number): string {
  if (!ms) return "—";
  return new Date(ms).toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

export default function OobPage() {
  const [tokens, setTokens] = React.useState<OobToken[]>([]);
  const [active, setActive] = React.useState<string>("");
  const [creating, setCreating] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      const r = await api.oobTokens();
      setTokens(r.tokens);
      setActive((cur) => cur || r.tokens[0]?.token || "");
    } catch (e) {
      toast.error(`加载失败：${(e as Error).message}`);
    }
  }, []);

  React.useEffect(() => {
    load();
  }, [load]);

  // poll the active token for new interactions
  React.useEffect(() => {
    if (!active) return;
    const tick = async () => {
      try {
        const t = await api.oobToken(active);
        setTokens((prev) => prev.map((x) => (x.token === active ? t : x)));
      } catch {
        /* ignore */
      }
    };
    const id = setInterval(tick, 5000);
    return () => clearInterval(id);
  }, [active]);

  async function create() {
    setCreating(true);
    try {
      const t = await api.oobRegister();
      setTokens((prev) => [t, ...prev]);
      setActive(t.token);
      toast.success("已生成新令牌");
    } catch (e) {
      toast.error(`生成失败：${(e as Error).message}`);
    } finally {
      setCreating(false);
    }
  }

  async function revoke(token: string) {
    try {
      await api.oobRevoke(token);
      setTokens((prev) => prev.filter((x) => x.token !== token));
      setActive((cur) => (cur === token ? "" : cur));
      toast.success("已撤销");
    } catch (e) {
      toast.error(`撤销失败：${(e as Error).message}`);
    }
  }

  const cur = tokens.find((t) => t.token === active) ?? null;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl border border-border/60 bg-primary/10 text-primary">
            <Antenna className="size-5" />
          </span>
          <div>
            <h1 className="text-lg font-semibold">OOB 带外监测</h1>
            <p className="text-xs text-muted-foreground">
              盲打场景的回连探针：把令牌拼进 payload，目标一旦触发就会在这里亮灯。
            </p>
          </div>
        </div>
        <Button size="sm" onClick={create} disabled={creating}>
          <Plus className="size-4" /> 生成令牌
        </Button>
      </div>

      <div className="grid gap-4 lg:grid-cols-[260px_1fr]">
        {/* token list */}
        <div className="vx-glass flex flex-col gap-1 rounded-xl border border-border/60 p-2">
          {tokens.length === 0 && (
            <div className="p-4 text-center text-xs text-muted-foreground">还没有令牌，点右上角生成一个。</div>
          )}
          {tokens.map((t) => (
            <button
              key={t.token}
              type="button"
              onClick={() => setActive(t.token)}
              className={cn(
                "flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-left transition-colors",
                active === t.token
                  ? "border-primary/50 bg-primary/10"
                  : "border-transparent hover:border-border/60 hover:bg-muted/30",
              )}
            >
              <div className="min-w-0">
                <div className="truncate font-mono text-xs">{t.token}</div>
                <div className="text-[11px] text-muted-foreground">
                  {t.interactions.length} 次回连 · {fmtWhen(t.created_at)}
                </div>
              </div>
              {t.interactions.length > 0 && <span className="size-2 shrink-0 rounded-full bg-emerald-400" />}
            </button>
          ))}
          <div className="mt-2">
            <DNSConfigPanel />
          </div>
        </div>

        {/* detail */}
        {cur ? (
          <div className="flex flex-col gap-4">
            <div className="vx-glass rounded-xl border border-border/60">
              <div className="flex items-center justify-between border-b border-border/40 px-3 py-2">
                <span className="text-xs font-medium">回连 payload 模板</span>
                <Button size="icon" variant="ghost" className="size-7" onClick={() => revoke(cur.token)}>
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
              <CopyField label="回连地址" value={cur.http_url} />
              {Object.entries(cur.payloads).map(([k, v]) => (
                <CopyField key={k} label={PAYLOAD_LABELS[k] ?? k} value={v} />
              ))}
            </div>

            <div className="vx-glass rounded-xl border border-border/60">
              <div className="flex items-center justify-between border-b border-border/40 px-3 py-2">
                <span className="text-xs font-medium">交互记录 ({cur.interactions.length})</span>
                <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                  <RefreshCw className="size-3" /> 每 5 秒刷新
                </span>
              </div>
              {cur.interactions.length === 0 ? (
                <div className="p-8 text-center text-xs text-muted-foreground">
                  还没有回连。把上面的 payload 投出去，响了就会出现在这里。
                </div>
              ) : (
                <div className="divide-y divide-border/40">
                  {[...cur.interactions]
                    .slice()
                    .reverse()
                    .map((it) => (
                      <div key={it.id} className="flex items-start gap-3 px-3 py-2">
                        <span
                          className={cn(
                            "mt-0.5 rounded px-1.5 py-0.5 font-mono text-[10px]",
                            it.proto === "dns" ? "bg-sky-500/15 text-sky-300" : "bg-emerald-500/15 text-emerald-300",
                          )}
                        >
                          {it.proto === "dns" ? `DNS ${it.method}` : it.method}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="truncate font-mono text-xs">{it.path}</div>
                          <div className="text-[11px] text-muted-foreground">
                            {it.remote_ip} · {it.ua || "—"} · {fmtWhen(it.at)}
                          </div>
                        </div>
                      </div>
                    ))}
                </div>
              )}
            </div>
          </div>
        ) : (
          <div className="flex items-center justify-center rounded-xl border border-dashed border-border/60 p-12 text-sm text-muted-foreground">
            选择或生成一个令牌
          </div>
        )}
      </div>
    </div>
  );
}
