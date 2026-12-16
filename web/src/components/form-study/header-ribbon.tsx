"use client";

import { useEffect, useState } from "react";

import { Pause, Play } from "lucide-react";
import { useTranslation } from "react-i18next";

import type { VxSkin } from "@/lib/preferences/skin";

import { MaterialRibbon } from "./material-ribbon";

export function HeaderRibbon() {
  const { i18n } = useTranslation();
  const [skin, setSkin] = useState<VxSkin>("graphite");
  const [still, setStill] = useState(true);
  const [paused, setPaused] = useState(false);
  const labels = {
    "en-US": ["Pause artwork", "Play artwork"],
    "zh-TW": ["暫停裝飾動畫", "播放裝飾動畫"],
    "zh-CN": ["暂停装饰动画", "播放装饰动画"],
  }[i18n.language] ?? ["暂停装饰动画", "播放装饰动画"];

  useEffect(() => {
    const root = document.documentElement;
    const system = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => {
      const current = root.dataset.vxSkin;
      setSkin(current === "live" || current === "calm" ? current : "graphite");
      setStill(root.dataset.vxMotion === "reduced" || system.matches);
    };
    sync();
    const observer = new MutationObserver(sync);
    observer.observe(root, { attributes: true, attributeFilter: ["data-vx-skin", "data-vx-motion"] });
    system.addEventListener("change", sync);
    return () => {
      observer.disconnect();
      system.removeEventListener("change", sync);
    };
  }, []);

  return (
    <div className="vx-header-art">
      <MaterialRibbon skin={skin} paused={still || paused} />
      {!still && (
        <button
          type="button"
          aria-label={labels[paused ? 1 : 0]}
          title={labels[paused ? 1 : 0]}
          onClick={() => setPaused((value) => !value)}
        >
          {paused ? <Play size={13} aria-hidden="true" /> : <Pause size={13} aria-hidden="true" />}
        </button>
      )}
    </div>
  );
}
