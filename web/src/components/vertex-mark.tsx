import { cn } from "@/lib/utils";

const CROWN =
  "M8.6 20.2 10.7 9.9c.2-.9 1-1.4 1.9-1.2 1.3.3 2.4.9 3.4 1.8 1-.9 2.1-1.5 3.4-1.8.9-.2 1.7.3 1.9 1.2l2.1 10.3Z";
const BRIM = "M2.4 18.2c4.1 3.3 8.6 4.6 13.6 4.6s9.5-1.3 13.6-4.6c-2.4 4.6-7.4 7.1-13.6 7.1S4.8 22.8 2.4 18.2Z";

/**
 * 黑帽互联 mark: a fedora whose band carries the live node and whose brim
 * ends in two linked peers. Pure SVG; the hat inherits `currentColor`, the
 * band cut takes the surface colour, and the nodes always carry the signal.
 */
export function VertexMark({ className, live = true }: { className?: string; live?: boolean }) {
  return (
    <svg viewBox="0 0 32 32" fill="none" aria-hidden="true" className={cn("vx-mark", className)}>
      <path d={CROWN} fill="currentColor" />
      <path d="M9.4 15.9h13.2" stroke="var(--vx-mark-cut, #0b0c0e)" strokeWidth="2.4" />
      <path d="M9.6 15.9h12.8" stroke="var(--vx-signal)" strokeWidth="1.1" />
      <path d={BRIM} fill="currentColor" />
      <circle cx="2.7" cy="18.4" r="1.7" fill="var(--vx-signal)" />
      <circle cx="29.3" cy="18.4" r="1.7" fill="var(--vx-signal)" />
      <circle
        cx="16"
        cy="15.9"
        r="2.2"
        className={live ? "vx-mark__apex" : undefined}
        fill="var(--vx-signal)"
        stroke="var(--vx-mark-cut, #0b0c0e)"
        strokeWidth="1"
      />
    </svg>
  );
}

export function VertexBrand({ className, version }: { className?: string; version?: string }) {
  return (
    <span className={cn("vx-brand", className)}>
      <VertexMark className="vx-brand__mark" />
      <span className="vx-brand__text">
        <span className="vx-brand__name">黑帽互联</span>
        {version ? <span className="vx-brand__meta">v{version}</span> : null}
      </span>
    </span>
  );
}
