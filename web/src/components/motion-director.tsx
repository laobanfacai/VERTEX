"use client";

import { useEffect } from "react";

/**
 * MotionDirector — the one place that drives VERTEX's site-wide motion language.
 *
 * It is purely progressive-enhancement: it *opts* cards, panels and metrics into
 * the scroll-reveal choreography by stamping `data-vx-reveal` on them and then
 * `data-vx-in` once they enter the viewport. If this never runs (SSR / JS off),
 * nothing is hidden — the CSS only hides elements that carry `data-vx-reveal`.
 *
 * Responsibilities:
 *   1. tag reveal targets on every route and observe them (staggered in, once).
 *   2. count-up big metric numerals the first time they appear.
 *   3. re-scan on route change via the pathname key in MainContent.
 *
 * No React state, one IntersectionObserver, one MutationObserver — cheap.
 */

const REVEAL_SELECTOR = [
  '.vx-main [data-slot="card"]',
  ".vx-main .vx-panel",
  ".vx-main .vx-instrument",
  ".vx-main .wsa-metric",
].join(",");

const COUNT_SELECTOR = ".vx-main .wsa-metric__value,[data-vx-count]";

// Pull a number out of a readout like "1,035", "4.97 MB", "1292 个" so we can
// animate toward it while preserving the surrounding text/units.
function parseReadout(text: string): { value: number; decimals: number; format: (n: number) => string } | null {
  const m = text.match(/-?\d[\d,]*\.?\d*/);
  if (!m) return null;
  const raw = m[0];
  const value = Number(raw.replace(/,/g, ""));
  if (!Number.isFinite(value)) return null;
  const grouped = raw.includes(",");
  const dot = raw.indexOf(".");
  const decimals = dot >= 0 ? raw.length - dot - 1 : 0;
  const before = text.slice(0, m.index);
  const after = text.slice((m.index ?? 0) + raw.length);
  const format = (n: number) => {
    let num = decimals > 0 ? n.toFixed(decimals) : String(Math.round(n));
    if (grouped) {
      const [int, frac] = num.split(".");
      num = int.replace(/\B(?=(\d{3})+(?!\d))/g, ",") + (frac ? `.${frac}` : "");
    }
    return before + num + after;
  };
  return { value, decimals, format };
}

export function MotionDirector() {
  useEffect(() => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const reduced = () => media.matches || document.documentElement.dataset.vxMotion === "reduced";
    const reduce = reduced();

    // ---- reveal choreography ------------------------------------------------
    const seen = new WeakSet<Element>();
    const io = reduce
      ? null
      : new IntersectionObserver(
          (entries, obs) => {
            // stagger within this batch so a screenful of cards cascades in.
            let i = 0;
            for (const entry of entries) {
              if (!entry.isIntersecting) continue;
              const el = entry.target as HTMLElement;
              el.style.setProperty("--vx-i", String(i % 10));
              el.setAttribute("data-vx-in", "");
              obs.unobserve(el);
              i += 1;
            }
          },
          { rootMargin: "0px 0px -8% 0px", threshold: 0.08 },
        );

    const tagReveal = () => {
      const nodes = document.querySelectorAll<HTMLElement>(REVEAL_SELECTOR);
      nodes.forEach((el) => {
        if (seen.has(el)) return;
        seen.add(el);
        if (reduce || !io) {
          el.setAttribute("data-vx-in", "");
          return;
        }
        el.setAttribute("data-vx-reveal", "");
        // already on-screen at mount? reveal next frame so the transition runs.
        const r = el.getBoundingClientRect();
        if (r.top < window.innerHeight && r.bottom > 0) {
          requestAnimationFrame(() => el.setAttribute("data-vx-in", ""));
        } else {
          io.observe(el);
        }
      });
    };

    // ---- count-up ----------------------------------------------------------
    const counted = new WeakSet<Element>();
    const runCount = (el: HTMLElement) => {
      if (counted.has(el) || reduced()) return;
      const parsed = parseReadout(el.textContent ?? "");
      if (!parsed || parsed.value === 0) return;
      counted.add(el);
      const { value, format } = parsed;
      const dur = 760;
      const start = performance.now();
      const tick = (now: number) => {
        const t = reduced() ? 1 : Math.min(1, (now - start) / dur);
        const eased = 1 - (1 - t) ** 3; // easeOutCubic
        el.textContent = format(value * eased);
        if (t < 1) requestAnimationFrame(tick);
        else el.textContent = format(value);
      };
      requestAnimationFrame(tick);
    };
    const countIO = reduce
      ? null
      : new IntersectionObserver(
          (entries, obs) => {
            for (const entry of entries) {
              if (!entry.isIntersecting) continue;
              runCount(entry.target as HTMLElement);
              obs.unobserve(entry.target);
            }
          },
          { threshold: 0.4 },
        );
    const tagCounts = () => {
      if (!countIO) return;
      document.querySelectorAll<HTMLElement>(COUNT_SELECTOR).forEach((el) => {
        if (counted.has(el)) return;
        countIO.observe(el);
      });
    };

    // initial pass (next frame so the new route's DOM is mounted)
    const raf = requestAnimationFrame(() => {
      tagReveal();
      tagCounts();
    });

    // watch for async content (data loads, list rows) and tag it too. Coalesce
    // bursts into a single rAF pass so the count-up's own text writes (which
    // mutate .vx-main) can't drive a feedback loop.
    const main = document.querySelector(".vx-main");
    let scheduled = 0;
    const schedule = () => {
      if (scheduled) return;
      scheduled = requestAnimationFrame(() => {
        scheduled = 0;
        tagReveal();
        tagCounts();
      });
    };
    const mo = main && !reduce ? new MutationObserver(schedule) : null;
    if (mo && main) mo.observe(main, { childList: true, subtree: true });

    return () => {
      cancelAnimationFrame(raf);
      if (scheduled) cancelAnimationFrame(scheduled);
      io?.disconnect();
      countIO?.disconnect();
      mo?.disconnect();
    };
  }, []);

  return null;
}
