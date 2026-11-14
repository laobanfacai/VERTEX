"use client";

import type { ReactNode } from "react";
import { useEffect } from "react";

export default function AuthLayout({ children }: { readonly children: ReactNode }) {
  // The access surfaces live in the same graphite instrument as the operate
  // shell, so portaled UI (the terms dialog, toasts) inherits the same tokens.
  useEffect(() => {
    document.documentElement.classList.add("od-shell", "dark");
    return () => document.documentElement.classList.remove("od-shell", "dark");
  }, []);
  return <>{children}</>;
}
