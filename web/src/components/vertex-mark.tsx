import { cn } from "@/lib/utils";

/**
 * The VERTEX glyph: three observed nodes and the one the agent is acting on.
 * Pure SVG so it inherits `currentColor`; the live vertex always carries the
 * signal colour.
 */
export function VertexMark({ className, live = true }: { className?: string; live?: boolean }) {
  return (
    <svg viewBox="0 0 32 32" fill="none" aria-hidden="true" className={cn("vx-mark", className)}>
      <path
        d="M5 26 16 6l11 20H5Z"
        stroke="currentColor"
        strokeOpacity=".38"
        strokeWidth="1.5"
        strokeLinejoin="round"
      />
      <path
        d="M16 6v13.5M5 26l11-6.5L27 26"
        stroke="currentColor"
        strokeOpacity=".7"
        strokeWidth="1.5"
        strokeLinejoin="round"
      />
      <circle cx="5" cy="26" r="2.4" fill="currentColor" />
      <circle cx="27" cy="26" r="2.4" fill="currentColor" />
      <circle cx="16" cy="19.5" r="2.1" fill="currentColor" />
      <circle
        cx="16"
        cy="6"
        r="3.4"
        className={live ? "vx-mark__apex" : undefined}
        fill={live ? "var(--vx-signal)" : "currentColor"}
      />
    </svg>
  );
}

export function VertexBrand({ className, version }: { className?: string; version?: string }) {
  return (
    <span className={cn("vx-brand", className)}>
      <VertexMark className="vx-brand__mark" />
      <span className="vx-brand__text">
        <span className="vx-brand__name">WSARTEX</span>
        {version ? <span className="vx-brand__meta">v{version}</span> : null}
      </span>
    </span>
  );
}
