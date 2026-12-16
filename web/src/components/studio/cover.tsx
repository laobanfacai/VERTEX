"use client";

import { type ReactNode, useEffect, useRef, useState } from "react";

import { Pause, Play } from "lucide-react";
import { useTranslation } from "react-i18next";

import { type Edition, mountStudy } from "./folds";

const titles = {
  members: ["01", "Directory"],
  logs: ["02", "System log"],
  reports: ["03", "Reports"],
  notices: ["04", "Notifications"],
} as const;

export function StudioCover({ kind, title, children }: { kind: Edition; title: string; children: ReactNode }) {
  const [number, label] = titles[kind];
  return (
    <section className="vx-cover" data-edition={kind}>
      <div className="vx-cover__title">
        <div className="vx-cover__index" aria-hidden="true">
          <span>{number}</span>
          <i />
          {label}
        </div>
        <h1>{title}</h1>
      </div>
      <FoldStudy kind={kind} />
      <div className="vx-cover__foot">{children}</div>
    </section>
  );
}

export function FoldStudy({ kind }: { kind: Edition }) {
  const art = useRef<HTMLCanvasElement>(null);
  const { i18n } = useTranslation();
  const [pause, setPause] = useState(false);
  const [reduced, setReduced] = useState(false);
  const angle = useRef({ x: 0, y: 0, time: 0 });
  const labels = i18n.language === "en-US" ? ["Play animation", "Pause animation"] : ["播放动效", "暂停动效"];
  const action = labels[pause ? 0 : 1];

  useEffect(() => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => setReduced(media.matches || document.documentElement.dataset.vxMotion === "reduced");
    const observer = new MutationObserver(sync);
    observer.observe(document.documentElement, { attributeFilter: ["data-vx-motion"] });
    media.addEventListener("change", sync);
    sync();
    return () => {
      observer.disconnect();
      media.removeEventListener("change", sync);
    };
  }, []);

  useEffect(() => {
    const canvas = art.current;
    if (!canvas) return;
    const system = mountStudy(canvas, kind);
    const view = angle.current;
    let visible = true,
      frame = 0,
      last = 0;
    const moving = !pause && !reduced;
    let targetX = view.x,
      targetY = view.y;
    const paint = () => system.draw(view.time, view.x, view.y);
    const render = (stamp: number) => {
      frame = 0;
      if (!visible || document.hidden || !moving) return;
      const dt = Math.min((stamp - last) / 1000, 0.055);
      if (dt >= 0.032) {
        view.time += dt;
        view.x += (targetX - view.x) * 0.14;
        view.y += (targetY - view.y) * 0.14;
        paint();
        last = stamp;
      }
      frame = requestAnimationFrame(render);
    };
    const resume = () => {
      if (moving && visible && !document.hidden && !frame) frame = requestAnimationFrame(render);
    };
    const resize = () => {
      const { clientWidth, clientHeight } = canvas;
      const ratio = Math.min(window.devicePixelRatio || 1, 2);
      system.resize(Math.max(1, Math.round(clientWidth * ratio)), Math.max(1, Math.round(clientHeight * ratio)));
      paint();
    };
    const pointer = (ev: PointerEvent) => {
      if (!moving || ev.pointerType === "touch") return;
      const box = canvas.getBoundingClientRect();
      targetX = (ev.clientX - box.left) / box.width - 0.5;
      targetY = (ev.clientY - box.top) / box.height - 0.5;
    };
    const reset = () => {
      targetX = 0;
      targetY = 0;
    };
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      resume();
    });
    observer.observe(canvas);
    const size = new ResizeObserver(resize);
    size.observe(canvas);
    resize();
    resume();
    canvas.addEventListener("pointermove", pointer);
    canvas.addEventListener("pointerleave", reset);
    document.addEventListener("visibilitychange", resume);
    return () => {
      cancelAnimationFrame(frame);
      system.dispose();
      size.disconnect();
      observer.disconnect();
      canvas.removeEventListener("pointermove", pointer);
      canvas.removeEventListener("pointerleave", reset);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [kind, pause, reduced]);

  return (
    <div className="vx-fold">
      <canvas ref={art} tabIndex={-1} aria-hidden="true" />
      {!reduced && (
        <button
          className="vx-fold__pause"
          type="button"
          title={action}
          aria-label={action}
          onClick={() => setPause((value) => !value)}
        >
          {pause ? <Play size={13} fill="currentColor" /> : <Pause size={13} fill="currentColor" />}
        </button>
      )}
    </div>
  );
}
