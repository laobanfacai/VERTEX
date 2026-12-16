"use client";

import type { InputHTMLAttributes, ReactNode } from "react";
import { useState } from "react";

import { ArrowRight, Eye, EyeOff, Globe2, LoaderCircle, LockKeyhole, ShieldCheck, UserRound } from "lucide-react";

import { FormStudy } from "@/components/form-study/form-study";
import { Button } from "@/components/ui/button";

import { version } from "../../../../package.json";

type Mode = "login" | "setup" | "offline";
const headings = {
  login: ["登录", "Sign in"],
  setup: ["设置访问口令", "Set a password"],
  offline: ["无法确认状态", "Service unavailable"],
};
const descriptions = {
  login: ["登录你的黑帽互联账户", "Sign in to your account to continue."],
  setup: ["请为本控制台设置至少 8 位的登录口令。", "Choose a password of at least 8 characters for this console."],
  offline: [
    "暂时无法连接服务。为保护已有口令，初始化已暂停。",
    "We couldn’t verify the account status. Setup is paused to protect your existing password.",
  ],
};

export function AccessFrame({
  mode,
  checking,
  children,
}: {
  mode: Mode;
  checking: boolean;
  children: (english: boolean) => ReactNode;
}) {
  const [english, setEnglish] = useState(false);
  const lang = english ? 1 : 0;

  return (
    <main className="v-access" lang={english ? "en" : "zh-CN"}>
      <FormStudy english={english} />
      <div className="v-access__panel">
        <div className="v-access__tools">
          <button
            className="v-access__lang"
            type="button"
            onClick={() => setEnglish(!english)}
            aria-label={english ? "切换到简体中文" : "Switch to English"}
          >
            <Globe2 size={16} aria-hidden="true" />
            <span lang="zh-CN" data-selected={!english}>
              中文
            </span>
            <span aria-hidden="true">/</span>
            <span lang="en" data-selected={english}>
              EN
            </span>
          </button>
        </div>
        <section className="v-access__sheet" aria-busy={checking}>
          {checking ? (
            <div role="status" className="v-access__loading">
              <LoaderCircle size={20} aria-hidden="true" /> {english ? "Connecting…" : "正在连接…"}
            </div>
          ) : (
            <>
              <header className="v-access__heading">
                <span className="v-access__kicker" aria-hidden="true">
                  <i /> {mode === "login" ? "Account access" : "Initial setup"}
                </span>
                <h1>{headings[mode][lang]}</h1>
                <p>{descriptions[mode][lang]}</p>
                {mode === "setup" && (
                  <p className="v-access__step">
                    <span>01 / 02</span>
                    {english ? "Next · LLM configuration" : "下一步 · LLM 配置"}
                  </p>
                )}
              </header>
              {children(english)}
            </>
          )}
        </section>
        <footer className="v-access__foot">
          <span>
            <ShieldCheck size={15} aria-hidden="true" />
            {english ? "Authorized users only" : "仅限授权用户使用"}
          </span>
          <span>
            v{version}
            {mode !== "login" && " · AGPL-3.0"}
          </span>
        </footer>
      </div>
    </main>
  );
}

interface AccessFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  id: string;
  label: string;
  english: boolean;
}

export function AccessField({ id, label, english, type = "text", ...props }: AccessFieldProps) {
  const [visible, setVisible] = useState(false);
  const secret = type === "password";
  const Icon = secret ? LockKeyhole : UserRound;
  const show = english ? "Show" : "显示";
  const hide = english ? "Hide" : "隐藏";
  return (
    <div className="v-access__field">
      <label htmlFor={id}>{label}</label>
      <div className="v-access__control">
        <Icon size={17} aria-hidden="true" />
        <input id={id} type={visible ? "text" : type} {...props} />
        {secret && (
          <button
            type="button"
            aria-label={`${visible ? hide : show} ${label}`}
            aria-controls={id}
            onClick={() => setVisible(!visible)}
          >
            {visible ? <EyeOff size={18} /> : <Eye size={18} />}
          </button>
        )}
      </div>
    </div>
  );
}

export function AccessButton({
  loading = false,
  disabled = false,
  children,
  onClick,
}: {
  loading?: boolean;
  disabled?: boolean;
  children: ReactNode;
  onClick?: () => void;
}) {
  return (
    <Button
      type={onClick ? "button" : "submit"}
      className="v-access__submit"
      disabled={loading ? true : disabled}
      aria-busy={loading}
      onClick={onClick}
    >
      {children}
      {loading ? <LoaderCircle size={20} aria-hidden="true" /> : <ArrowRight size={20} aria-hidden="true" />}
    </Button>
  );
}
