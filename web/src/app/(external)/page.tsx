"use client";

import { useEffect } from "react";

import Link from "next/link";

export default function Home() {
  useEffect(() => {
    window.location.replace("/dashboard");
  }, []);

  return (
    <main className="grid min-h-svh place-items-center px-6 text-center">
      <div>
        <p className="font-mono text-muted-foreground text-xs tracking-[0.2em]">WSARTEX FIELD DESK</p>
        <h1 className="mt-3 font-medium text-2xl tracking-tight">正在打开安全测试工作台</h1>
        <Link
          className="mt-5 inline-flex min-h-11 items-center font-medium text-primary text-sm underline-offset-4 hover:underline"
          href="/dashboard"
        >
          如果没有自动跳转，请进入工作台
        </Link>
      </div>
    </main>
  );
}
