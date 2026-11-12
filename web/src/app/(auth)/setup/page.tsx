"use client";

import { useEffect, useState } from "react";

import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

export default function SetupPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);
  // 查不到初始化状态时不能默认当成"未初始化"——那样会把初始化表单摆给一个
  // 其实已经设过密码的实例，用户照着填就会覆盖掉原密码。此时关闭入口。
  const [unavailable, setUnavailable] = useState(false);

  useEffect(() => {
    api
      .authStatus()
      .then(({ initialized }) => {
        if (initialized) router.replace("/login");
      })
      .catch((err) => {
        setError(err instanceof Error ? err.message : "无法连接到后端服务");
        setUnavailable(true);
      })
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (password !== confirm) {
      setError("两次输入的密码不一致");
      return;
    }
    if (password.length < 8) {
      setError("密码长度至少 8 位");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const { token } = await api.initPassword(password);
      auth.setToken(token);
      router.replace("/function/tasks");
    } catch (err) {
      setError(err instanceof Error ? err.message : "初始化失败");
    } finally {
      setLoading(false);
    }
  }

  if (checking) return null;

  return (
    <div className="od-auth">
      {/* Dossier cover */}
      <div className="od-auth__cover">
        <div className="od-cover__brand od-rise od-rise-1">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src="/brand/wordmark-white.svg" alt="WSARTEX" width={180} height={33} className="h-7 w-auto opacity-95" />
          <span className="od-stamp od-stamp--alert">Initialize</span>
        </div>

        <div className="od-rise od-rise-2">
          <h1 className="od-cover__word">
            开启首次
            <br />
            <em>行动授权</em>
          </h1>
          <p className="od-cover__lede">
            这是 WSARTEX 的第一次部署。为这台控制台设定一道只有你知道的口令——
            它守护的是能自主在攻击面上行动的系统，口令强度即授权边界。
          </p>

          <dl className="od-cover__meta">
            <div>
              <dt>Step</dt>
              <dd>01 / 02</dd>
            </div>
            <div>
              <dt>Scope</dt>
              <dd>This Console</dd>
            </div>
            <div>
              <dt>Next</dt>
              <dd>LLM Config</dd>
            </div>
          </dl>

          <div className="od-cover__log" aria-hidden="true">
            <div className="ln"><span className="t">[init]</span><span>检测部署环境：本地实例 · 未初始化</span></div>
            <div className="ln"><span className="t">[init]</span><span>生成登录签名密钥 <span className="od-redact">jwt.key</span></span></div>
            <div className="ln"><span className="t">[init]</span><span>等待操作员设定访问口令</span></div>
          </div>
        </div>

        <div className="od-rise od-rise-3 flex items-center justify-between border-t border-[oklch(0.3_0.03_220)] pt-4">
          <span className="od-mono text-[0.6rem] uppercase tracking-[0.22em] text-[oklch(0.55_0.03_220)]">Authorized use only</span>
          <span className="od-mono text-[0.6rem] tracking-[0.22em] text-[oklch(0.55_0.03_220)]">v1.1 · AGPL-3.0</span>
        </div>
      </div>

      {/* Access panel */}
      <div className="od-auth__panel">
        <div className="od-auth__card">
          <div className="od-auth__cardhead od-rise od-rise-2">
            <div>
              <span className="od-stamp od-stamp--alert mb-5 lg:hidden">Initialize</span>
              <h2 className="od-auth__title">{unavailable ? "无法确认状态" : "设定访问口令"}</h2>
              <p className="od-auth__sub">
                {unavailable
                  ? "后端或数据库暂不可用。为避免覆盖已有口令，初始化入口已临时关闭。"
                  : "首次使用，请为账户设置登录口令（至少 8 位）。"}
              </p>
            </div>
            <span className="od-livedot mt-1 self-start" aria-hidden="true" />
          </div>

          {unavailable ? (
            <div className="flex flex-col gap-5 od-rise od-rise-3">
              {error && (
                <p className="od-error" role="alert">
                  {error}
                </p>
              )}
              <Button type="button" className="od-btn" onClick={() => window.location.reload()}>
                重试连接
              </Button>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="flex flex-col gap-5">
              <div className="od-field od-rise od-rise-3">
                <label htmlFor="password">New passphrase</label>
                <input
                  id="password"
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="至少 8 位"
                  autoFocus
                  autoComplete="new-password"
                />
              </div>
              <div className="od-field od-rise od-rise-3">
                <label htmlFor="confirm">Confirm passphrase</label>
                <input
                  id="confirm"
                  type="password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  placeholder="再次输入口令"
                  autoComplete="new-password"
                />
              </div>
              {error && (
                <p className="od-error od-rise od-rise-4" role="alert">
                  {error}
                </p>
              )}
              <div className="od-rise od-rise-4">
                <Button type="submit" className="od-btn" disabled={loading || !password || !confirm}>
                  {loading ? "写入授权…" : "设定口令并接入"}
                </Button>
              </div>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
