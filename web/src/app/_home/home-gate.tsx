"use client";

import { useEffect, useState } from "react";

import { auth } from "@/lib/auth";

// Public root. Shows a deliberately generic, un-branded placeholder so an
// anonymous visitor (or an internet-wide scanner such as FOFA/Shodan) learns
// nothing about what runs here. The real console entry lives on a separate,
// unadvertised path. A visitor who already holds a session is forwarded in;
// everyone else just sees the placeholder — no redirect to any auth surface.
export function HomeGate() {
  const [ready, setReady] = useState(false);

  useEffect(() => {
    if (auth.getToken()) {
      window.location.replace("/function/tasks");
      return;
    }
    setReady(true);
  }, []);

  if (!ready) return null;

  return (
    <main
      style={{
        minHeight: "100dvh",
        display: "flex",
        alignItems: "center",
        justifyContent: "center",
        background: "#ffffff",
        color: "#111111",
        fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif",
      }}
    >
      <div style={{ textAlign: "center" }}>
        <h1 style={{ fontSize: "20px", fontWeight: 600, margin: 0 }}>It works!</h1>
        <p style={{ fontSize: "13px", color: "#888888", marginTop: "8px" }}>This server is running.</p>
      </div>
    </main>
  );
}
