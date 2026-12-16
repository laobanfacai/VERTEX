"use client";

import type { FormEvent } from "react";
import { useEffect, useState } from "react";

import { useRouter } from "next/navigation";

import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

import { AccessButton, AccessField, AccessFrame } from "../_components/access-frame";

const messages: Record<string, string> = {
  无法连接到服务: "Unable to reach the service.",
  用户名或密码错误: "Incorrect username or password.",
};

export default function LoginPage() {
  const router = useRouter();
  const [password, setPassword] = useState("");
  const [username, setUsername] = useState("admin");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [checking, setChecking] = useState(true);

  useEffect(() => {
    const token = auth.getToken();
    if (token) {
      auth.setToken(token);
      window.location.replace("/function/tasks");
      return;
    }
    api
      .authStatus()
      .then(({ initialized }) => {
        if (!initialized) router.replace("/setup");
      })
      .catch(() => setError("无法连接到服务"))
      .finally(() => setChecking(false));
  }, [router]);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setLoading(true);
    setError("");
    try {
      const { token } = await api.login(username, password);
      auth.setToken(token);
      window.location.replace("/function/tasks");
    } catch {
      setError("用户名或密码错误");
    } finally {
      setLoading(false);
    }
  }

  return (
    <AccessFrame mode="login" checking={checking}>
      {(en) => (
        <form onSubmit={handleSubmit}>
          <AccessField
            id="username"
            label={en ? "Username" : "用户名"}
            english={en}
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
          />
          <AccessField
            id="password"
            label={en ? "Password" : "密码"}
            english={en}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
            autoFocus
            placeholder={en ? "Enter your password" : "请输入密码"}
          />
          {error && (
            <p className="v-access__error" role="alert">
              {en ? (messages[error] ?? error) : error}
            </p>
          )}
          <AccessButton loading={loading} disabled={!password}>
            {loading && (en ? "Signing in…" : "登录中…")}
            {!loading && (en ? "Sign in" : "登录")}
          </AccessButton>
        </form>
      )}
    </AccessFrame>
  );
}
