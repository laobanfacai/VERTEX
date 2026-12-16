"use client";

import { useEffect, useRef, useState } from "react";

import { ArrowUp, Undo2 } from "lucide-react";
import { useTranslation } from "react-i18next";

const messages = {
  "zh-CN": ["回到页首", "返回刚才的位置"],
  "zh-TW": ["回到頁首", "返回剛才的位置"],
  "en-US": ["Back to top", "Return to reading position"],
};

export function ReadingPosition() {
  const { i18n } = useTranslation();
  const text = messages[i18n.language as keyof typeof messages] ?? messages["zh-CN"];
  const [returnTo, setReturnTo] = useState(0);
  const [percent, setPercent] = useState(0);
  const movingToTop = useRef(false);
  const atTop = percent === 0;
  const canReturn = atTop && returnTo > 0;

  useEffect(() => {
    let frame = 0;
    function sync() {
      frame = 0;
      const range = document.documentElement.scrollHeight - window.innerHeight;
      const y = Math.max(0, window.scrollY);
      if (y <= 1) movingToTop.current = false;
      else if (!movingToTop.current) setReturnTo(0);
      if (range < 80) setReturnTo(0);
      setPercent(range < 80 || y <= 1 ? 0 : Math.min(100, Math.max(1, Math.round((y / range) * 100))));
    }
    const update = () => {
      if (!frame) frame = requestAnimationFrame(sync);
    };
    const resize = new ResizeObserver(update);
    resize.observe(document.body);
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    sync();
    return () => {
      cancelAnimationFrame(frame);
      resize.disconnect();
      window.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, []);

  function jump() {
    const reduced =
      window.matchMedia("(prefers-reduced-motion: reduce)").matches ||
      document.documentElement.dataset.vxMotion === "reduced";
    movingToTop.current = !canReturn;
    setReturnTo(canReturn ? 0 : window.scrollY);
    window.scrollTo({ top: canReturn ? returnTo : 0, behavior: reduced ? "instant" : "smooth" });
  }

  if (atTop && !canReturn) return null;
  const action = canReturn ? text[1] : text[0];
  const Icon = canReturn ? Undo2 : ArrowUp;
  return (
    <button type="button" className="vx-page-position" title={action} aria-label={action} onClick={jump}>
      <svg width="28" height="28" viewBox="0 0 28 28" aria-hidden="true">
        <circle cx="14" cy="14" r="12" fill="none" stroke="var(--vx-line-2)" strokeWidth="2" />
        <circle
          cx="14"
          cy="14"
          r="12"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          pathLength="100"
          strokeDasharray={`${canReturn ? 100 : percent} 100`}
          transform="rotate(-90 14 14)"
        />
      </svg>
      <Icon size={14} aria-hidden="true" />
    </button>
  );
}
