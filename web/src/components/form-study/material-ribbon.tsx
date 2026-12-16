"use client";

import { useEffect, useRef } from "react";

import type { VxSkin } from "@/lib/preferences/skin";

type RibbonProps = { skin: VxSkin; paused: boolean };

const metal = [
  "#8c959a",
  "#f5f8f6",
  "#a1a7a9",
  "#434a50",
  "#161c20",
  "#697377",
  "#e8edec",
  "#42494c",
  "#151b20",
  "#889393",
];
const enamel: Record<VxSkin, string[]> = {
  graphite: [
    "#c7ec40",
    "#f5ffbd",
    "#e7ff69",
    "#b3d427",
    "#657719",
    "#bad842",
    "#e5ff7b",
    "#a7c23f",
    "#576211",
    "#cde951",
  ],
  live: ["#96cf2c", "#e5ffae", "#cfff68", "#8dc628", "#3a6a14", "#95d834", "#d2ff77", "#82b32a", "#3c600f", "#b6f03a"],
  calm: ["#399872", "#c2ffe2", "#75fbb6", "#4cca81", "#105742", "#38b678", "#9ffac7", "#35a869", "#114733", "#5adb96"],
};

// Each rib is a cross-section of a twisted band. Paint from back to front so
// the next section hides the far edge of its neighbour.
function drawRibbon(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  skin: VxSkin,
  time: number,
  x: number,
  y: number,
) {
  ctx.clearRect(0, 0, width, height);
  const { cos, sin, PI } = Math;
  const unit = height / 112;
  const count = Math.max(40, Math.round(width / (4.1 * unit)));
  const pitch = width / count;
  const phase = time * 0.45;
  const glint = 0.055 * sin(phase + 0.4) + y * 0.055;
  const stops = [0, 0.07, 0.16, 0.33, 0.47, 0.58 + glint, 0.67 + glint, 0.78, 0.92, 1];

  for (let i = -10; i <= count + 10; i++) {
    const u = i / count;
    const sweep = 2 * PI * u + 0.46 * sin(phase) + x * 0.55;
    const twist = sweep + 0.36 * sin(phase * 1.5) + y * 0.45 + 0.3;
    const angle = 0.52 * cos(sweep) + 0.18 * sin(twist * 2) + x * 0.16;
    const cx = u * width;
    const cy = height * 0.5 + unit * (15 * sin(sweep) + 4 * y * cos(sweep));
    const depth = 0.5 + 0.5 * sin(twist);
    const major = unit * (13 + 21 * sin(twist) ** 2);
    const minor = unit * (9 + 3 * cos(twist * 2) + 1.8 * x);
    const dx = sin(angle) * major;
    const dy = cos(angle) * major;
    const tint = u > 0.615 && u < 0.696;
    const spectrum = tint ? enamel[skin] : metal;
    const light = ctx.createLinearGradient(cx + dx, cy - dy, cx - dx, cy + dy);
    for (let j = 0; j < stops.length; j++) light.addColorStop(stops[j], spectrum[j]);

    ctx.beginPath();
    ctx.ellipse(cx, cy, minor, major, angle, 0, PI * 2);
    ctx.fillStyle = "#111519";
    ctx.fill();
    ctx.lineWidth = pitch * 0.79;
    ctx.strokeStyle = light;
    ctx.globalAlpha = tint ? 1 : 0.76 + depth * 0.24;
    ctx.stroke();

    // A narrow offset bevel catches the softbox along the leading edge.
    ctx.beginPath();
    ctx.ellipse(cx - pitch * 0.27, cy, minor, major, angle, PI * 0.58, PI * 1.44);
    ctx.lineWidth = unit * 0.85;
    ctx.strokeStyle = tint ? "#f6ffd1" : "#ffffff";
    ctx.globalAlpha = 0.24 + depth * 0.21;
    ctx.stroke();
    ctx.globalAlpha = 1;
  }
}

export function MaterialRibbon({ skin, paused }: RibbonProps) {
  const ref = useRef<HTMLCanvasElement>(null);
  const pose = useRef({ time: 0, x: 0, y: 0 });

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext("2d");
    if (!canvas || !ctx) return;
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const position = pose.current;
    let visible = false;
    let frame = 0;
    let previous = 0;
    let targetX = 0;
    let targetY = 0;
    let width = 0;
    let height = 0;

    const paint = () => {
      if (width && height) drawRibbon(ctx, width, height, skin, position.time, position.x, position.y);
    };
    const animate = (now: number) => {
      const elapsed = now - previous;
      if (elapsed >= 31) {
        const dt = Math.min(elapsed / 1000, 0.06);
        const smooth = 1 - Math.exp(-dt * 8);
        previous = now;
        position.time += dt;
        position.x += (targetX - position.x) * smooth;
        position.y += (targetY - position.y) * smooth;
        paint();
      }
      frame = requestAnimationFrame(animate);
    };
    const schedule = () => {
      cancelAnimationFrame(frame);
      if (!visible || document.hidden || paused || motion.matches) return;
      previous = performance.now();
      frame = requestAnimationFrame(animate);
    };
    const resize = () => {
      width = canvas.clientWidth;
      height = canvas.clientHeight;
      if (!width || !height) return;
      const ratio = Math.min(2, Math.max(1.5, window.devicePixelRatio));
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
      ctx.setTransform(canvas.width / width, 0, 0, canvas.height / height, 0, 0);
      paint();
    };
    const track = (event: PointerEvent) => {
      if (paused || motion.matches || event.pointerType === "touch") return;
      const rect = canvas.getBoundingClientRect();
      targetX = (2 * (event.clientX - rect.left)) / rect.width - 1;
      targetY = (2 * (event.clientY - rect.top)) / rect.height - 1;
    };
    const leave = () => {
      targetX = targetY = 0;
    };
    const bounds = new ResizeObserver(resize);
    const viewport = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      schedule();
    });
    resize();
    bounds.observe(canvas);
    viewport.observe(canvas);
    motion.addEventListener("change", schedule);
    document.addEventListener("visibilitychange", schedule);
    canvas.addEventListener("pointermove", track);
    canvas.addEventListener("pointerleave", leave);
    return () => {
      cancelAnimationFrame(frame);
      bounds.disconnect();
      viewport.disconnect();
      motion.removeEventListener("change", schedule);
      document.removeEventListener("visibilitychange", schedule);
      canvas.removeEventListener("pointermove", track);
      canvas.removeEventListener("pointerleave", leave);
    };
  }, [skin, paused]);

  return (
    <div className="vx-material-ribbon" aria-hidden="true">
      <canvas ref={ref} />
    </div>
  );
}
