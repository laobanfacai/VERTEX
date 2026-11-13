"use client";

import * as React from "react";
import { Radio, RefreshCw, Square, Wifi } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import type { TCPListener } from "@/lib/types";

export default function ListenersPage() {
  const [items, setItems] = React.useState<TCPListener[]>([]);
  const [name, setName] = React.useState("callback");
  const [port, setPort] = React.useState("4444");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      setItems(await api.listeners());
      setError("");
    } catch (e) {
      setError((e as Error).message || "读取监听器失败");
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);
  React.useEffect(() => {
    if (!items.length) return;
    const timer = window.setInterval(() => void load(), 2500);
    return () => window.clearInterval(timer);
  }, [items.length, load]);

  const start = async () => {
    const parsedPort = Number(port);
    if (!name.trim() || !Number.isInteger(parsedPort) || parsedPort < 1024 || parsedPort > 65535) {
      toast.error("名称必填，端口范围为 1024–65535");
      return;
    }
    if (!window.confirm(`将在 0.0.0.0:${parsedPort} 开放 TCP 监听端口。确认目标已授权并已配置防火墙？`)) return;
    setBusy(true);
    try {
      await api.startListener(name.trim(), parsedPort);
      toast.success(`监听器 ${name.trim()} 已启动`);
      await load();
    } catch (e) {
      toast.error((e as Error).message || "启动失败");
    } finally {
      setBusy(false);
    }
  };

  const stop = async (item: TCPListener) => {
    if (!window.confirm(`停止 ${item.name}？停止后会关闭现有连接，内存中的会话记录将被清除。`)) return;
    setBusy(true);
    try {
      await api.stopListener(item.name);
      toast.success(`监听器 ${item.name} 已停止`);
      await load();
    } catch (e) {
      toast.error((e as Error).message || "停止失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="space-y-6 p-4 lg:p-6">
      <header>
        <div className="flex items-center gap-2">
          <Radio className="size-5 text-primary" />
          <h1 className="text-xl font-semibold">TCP 回连接收器</h1>
        </div>
        <p className="mt-1 text-sm text-muted-foreground">
          仅接收并暂存有限连接预览，不执行命令、不提供交互 Shell；停止监听器或服务退出后，会话记录即清除。
        </p>
      </header>

      <section className="rounded-xl border bg-card p-4">
        <h2 className="font-medium">启动监听器</h2>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Input
            className="w-48"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="名称"
            maxLength={64}
          />
          <Input
            className="w-32"
            type="number"
            min={1024}
            max={65535}
            value={port}
            onChange={(e) => setPort(e.target.value)}
            aria-label="TCP 端口"
          />
          <Button disabled={busy} onClick={() => void start()}>
            <Wifi />
            启动并开放端口
          </Button>
          <Button variant="ghost" disabled={busy} onClick={() => void load()}>
            <RefreshCw className="size-4" />
            刷新
          </Button>
        </div>
        {error ? <p className="mt-3 text-sm text-destructive">{error}</p> : null}
      </section>

      {items.length === 0 ? (
        <section className="rounded-xl border bg-card p-10 text-center text-sm text-muted-foreground">
          当前没有运行中的监听器
        </section>
      ) : (
        items.map((item) => (
          <section key={item.name} className="overflow-hidden rounded-xl border bg-card">
            <div className="flex flex-wrap items-center gap-3 border-b p-4">
              <div className="mr-auto">
                <h2 className="font-medium">{item.name}</h2>
                <p className="mt-1 font-mono text-xs text-muted-foreground">
                  0.0.0.0:{item.port} · {item.sessions.length} / 64 sessions
                </p>
                {item.callback_host ? (
                  <p className="mt-1 text-xs text-muted-foreground">配置的回连主机：{item.callback_host}</p>
                ) : null}
              </div>
              <Button variant="destructive" size="sm" disabled={busy} onClick={() => void stop(item)}>
                <Square />
                停止
              </Button>
            </div>
            {item.sessions.length === 0 ? (
              <p className="p-6 text-center text-sm text-muted-foreground">等待授权目标回连…</p>
            ) : (
              <div className="divide-y">
                {item.sessions.map((session) => (
                  <article key={session.id} className="space-y-2 p-4">
                    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                      <span className="font-mono">{session.remote}</span>
                      <span>{new Date(session.connected_at).toLocaleString()}</span>
                      <span>{session.bytes_in.toLocaleString()} bytes received</span>
                      <span>{session.open ? "连接中" : "已断开"}</span>
                    </div>
                    {session.preview ? (
                      <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted/50 p-3 font-mono text-xs">
                        {session.preview}
                      </pre>
                    ) : (
                      <p className="text-xs text-muted-foreground">尚未收到数据</p>
                    )}
                  </article>
                ))}
              </div>
            )}
          </section>
        ))
      )}
    </main>
  );
}
