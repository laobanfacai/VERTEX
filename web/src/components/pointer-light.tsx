"use client";

import { useEffect } from "react";

const SURFACES = '.vx-panel, .vx-instrument, .vx-main [data-slot="card"]';

/**
 * Feeds the cursor position into --mx / --my on whichever glass surface sits
 * under the pointer, so the CSS spotlight and rim light can follow it.
 * Purely decorative: one passive listener, one rAF, no React state.
 */
export function PointerLight() {
  useEffect(() => {
    if (window.matchMedia("(pointer: coarse)").matches) return;
    let frame = 0;
    let last: PointerEvent | null = null;

    const paint = () => {
      frame = 0;
      if (!last) return;
      const target = (last.target as Element | null)?.closest?.(SURFACES) as HTMLElement | null;
      if (!target) return;
      const rect = target.getBoundingClientRect();
      target.style.setProperty("--mx", `${last.clientX - rect.left}px`);
      target.style.setProperty("--my", `${last.clientY - rect.top}px`);
    };

    const onMove = (event: PointerEvent) => {
      if (document.documentElement.dataset.vxMotion === "reduced") return;
      last = event;
      if (!frame) frame = requestAnimationFrame(paint);
    };

    document.addEventListener("pointermove", onMove, { passive: true });
    return () => {
      document.removeEventListener("pointermove", onMove);
      if (frame) cancelAnimationFrame(frame);
    };
  }, []);

  return null;
}
