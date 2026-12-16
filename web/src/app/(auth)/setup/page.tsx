"use client";

import { useEffect, useState } from "react";

import { useRouter } from "next/navigation";

import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

import { AccessButton, AccessField, AccessFrame } from "../_components/access-frame";

const messages: Record<string, string> = {
  无法连接到后端服务: "Unable to reach the service.",
  两次输入的密码不一致: "The passwords do not match.",
  "密码长度至少 8 位": "Use at least 8 characters.",
  初始化失败: "Setup failed.",
};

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
        if (initialized) router.replace("/affadsense");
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

  return (
    <AccessFrame mode={unavailable ? "offline" : "setup"} checking={checking}>
      {(en) => {
        const alert = error && (
          <p className="v-access__error" role="alert">
            {en ? (messages[error] ?? error) : error}
          </p>
        );
        if (unavailable) {
          return (
            <div className="v-access__retry">
              {alert}
              <AccessButton onClick={() => window.location.reload()}>{en ? "Retry" : "重试连接"}</AccessButton>
            </div>
          );
        }
        return (
          <form onSubmit={handleSubmit}>
            <AccessField
              id="password"
              label={en ? "New password" : "新口令"}
              english={en}
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={en ? "At least 8 characters" : "至少 8 位"}
              autoFocus
              autoComplete="new-password"
            />
            <AccessField
              id="confirm"
              label={en ? "Confirm password" : "确认口令"}
              english={en}
              type="password"
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              placeholder={en ? "Repeat your password" : "再次输入口令"}
              autoComplete="new-password"
            />
            {alert}
            <AccessButton loading={loading} disabled={!password || !confirm}>
              {loading && (en ? "Saving…" : "正在保存…")}
              {!loading && (en ? "Set password" : "设置口令")}
            </AccessButton>
          </form>
        );
      }}
    </AccessFrame>
  );
}
