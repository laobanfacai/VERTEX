"use client";

import { useEffect, useRef, useState } from "react";

import { ArrowLeft, ArrowRight, Pause, Play } from "lucide-react";

import { VertexMark } from "@/components/vertex-mark";

import type { createSculpture } from "./sculpture";

type Sculpture = ReturnType<typeof createSculpture>;

function useStudio(index: number, paused: boolean) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const studio = useRef<{ select: (n: number) => void; animate: (play: boolean) => void } | null>(null);
  const [ready, setReady] = useState(false);
  const current = useRef({ index, paused });

  useEffect(() => {
    current.current.index = index;
    studio.current?.select(index);
  }, [index]);

  useEffect(() => {
    current.current.paused = paused;
    studio.current?.animate(!paused);
  }, [paused]);

  useEffect(() => {
    const surface = canvas.current;
    if (!surface) return;
    const preference = window.matchMedia("(prefers-reduced-motion: reduce)");
    let cancelled = false;
    let sculpture: Sculpture | undefined;
    let frame = 0;
    let onScreen = false;
    let time = 0;
    let previous = 0;
    let x = 0;
    let y = 0;
    let targetX = 0;
    let targetY = 0;

    function paint(now: number) {
      frame = 0;
      if (!sculpture || !onScreen || document.hidden || current.current.paused) return;
      // Cap idle work at 30 fps. The phase clock stops when the tab is hidden.
      if (now - previous > 31) {
        const dt = Math.min(0.065, (now - previous) / 1000);
        const weight = 1 - Math.exp(-dt * 7);
        previous = now;
        time += dt;
        x += (targetX - x) * weight;
        y += (targetY - y) * weight;
        sculpture.draw(time, x, y);
      }
      frame = requestAnimationFrame(paint);
    }

    function schedule() {
      cancelAnimationFrame(frame);
      if (onScreen && !document.hidden && !current.current.paused && sculpture) {
        previous = performance.now();
        frame = requestAnimationFrame(paint);
      }
    }

    function resize() {
      if (!surface || !sculpture) return;
      // A small supersample keeps the thin ribs legible on 1× displays.
      const density = Math.max(1.5, Math.min(window.devicePixelRatio, 2));
      const pixels = Math.min(1440, Math.ceil(surface.clientWidth * density));
      if (!pixels) return;
      sculpture.resize(pixels);
      sculpture.draw(time, x, y);
    }

    function reset() {
      targetX = targetY = 0;
    }

    function track(event: PointerEvent) {
      if (!surface || event.pointerType === "touch" || current.current.paused) return;
      const rect = surface.getBoundingClientRect();
      targetX = (2 * (event.clientX - rect.left)) / rect.width - 1;
      targetY = (2 * (event.clientY - rect.top)) / rect.height - 1;
    }

    function release() {
      cancelAnimationFrame(frame);
      studio.current = null;
      sculpture?.dispose();
      sculpture = undefined;
    }

    function showPoster() {
      release();
      setReady(false);
    }

    async function start() {
      if (preference.matches) {
        showPoster();
        return;
      }
      try {
        if (!surface?.getContext("webgl2", { alpha: true, antialias: true, powerPreference: "low-power" })) return;
        const { createSculpture } = await import("./sculpture");
        if (cancelled || preference.matches || sculpture || !surface) return;
        sculpture = createSculpture(surface, current.current.index);
        studio.current = {
          select(n) {
            sculpture?.select(n);
            time = 0;
            sculpture?.draw(time, x, y);
            if (!current.current.paused) {
              surface.animate(
                [
                  { opacity: 0.3, scale: 0.94 },
                  { opacity: 1, scale: 1 },
                ],
                {
                  duration: 440,
                  easing: "cubic-bezier(.2,.75,.24,1)",
                },
              );
            }
          },
          animate: schedule,
        };
        resize();
        setReady(true);
        schedule();
      } catch {
        // Unsupported GPU or a failed lazy chunk leaves the same artwork in place.
        if (!cancelled) showPoster();
      }
    }

    const visibility = new IntersectionObserver(([entry]) => {
      onScreen = entry.isIntersecting;
      schedule();
    });
    const size = new ResizeObserver(resize);
    size.observe(surface);
    visibility.observe(surface);
    surface.addEventListener("pointermove", track);
    surface.addEventListener("pointerleave", reset);
    surface.addEventListener("webglcontextlost", showPoster);
    document.addEventListener("visibilitychange", schedule);
    preference.addEventListener("change", start);
    void start();
    return () => {
      cancelled = true;
      release();
      size.disconnect();
      visibility.disconnect();
      surface.removeEventListener("pointermove", track);
      surface.removeEventListener("pointerleave", reset);
      surface.removeEventListener("webglcontextlost", showPoster);
      document.removeEventListener("visibilitychange", schedule);
      preference.removeEventListener("change", start);
    };
  }, []);

  return { canvas, ready };
}

const forms = ["Trefoil", "Orbit", "Infinity"];

export function FormStudy({ english }: { english: boolean }) {
  const [index, setIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const { canvas, ready } = useStudio(index, paused);
  const pauseLabel = english ? "Pause animation" : "暂停动画";
  const resumeLabel = english ? "Resume animation" : "播放动画";

  return (
    <section className="v-study" aria-label={english ? "Vertex form studies" : "Vertex 形态系列"}>
      <header className="v-study__top">
        <div className="v-study__brand">
          <VertexMark live={false} />
          <span lang="zh-CN">黑帽互联</span>
        </div>
        {ready && (
          <button
            type="button"
            className="v-study__action"
            aria-label={paused ? resumeLabel : pauseLabel}
            onClick={() => setPaused(!paused)}
          >
            {paused ? <Play fill="currentColor" size={14} /> : <Pause fill="currentColor" size={14} />}
          </button>
        )}
      </header>
      <div className="v-study__stage" aria-hidden="true">
        <div
          className="v-study__object"
          style={ready ? undefined : { backgroundImage: `url(/brand/form-${index}.webp)` }}
        >
          <canvas ref={canvas} style={{ opacity: ready ? 1 : 0 }} />
        </div>
      </div>
      <div className="v-study__caption">
        <span className="v-study__word">VERTEX</span>
        <div className="v-study__switch">
          <span className="v-study__index" aria-live="polite" aria-atomic="true" lang="en">
            <span>0{index + 1} / 03</span>
            <span>{forms[index]}</span>
          </span>
          <button
            type="button"
            className="v-study__action"
            aria-label={english ? "Previous sculpture" : "上一件雕塑"}
            onClick={() => setIndex((index + forms.length - 1) % forms.length)}
          >
            <ArrowLeft size={18} />
          </button>
          <button
            type="button"
            className="v-study__action"
            aria-label={english ? "Next sculpture" : "下一件雕塑"}
            onClick={() => setIndex((index + 1) % forms.length)}
          >
            <ArrowRight size={18} />
          </button>
        </div>
      </div>
    </section>
  );
}
