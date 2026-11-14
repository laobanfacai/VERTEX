/**
 * Decorative scope behind the access cover: the same instrument the
 * dashboard draws from live data, here at rest. Purely presentational.
 */
const NODES: [number, number, number][] = [
  [0.0, 132, 1],
  [0.9, 176, 0],
  [1.7, 96, 0],
  [2.6, 160, 0],
  [3.4, 120, 1],
  [4.3, 182, 0],
  [5.2, 70, 0],
];

export function CoverScope() {
  const c = 300;
  const pts = NODES.map(([a, r]) => [c + Math.cos(a) * r, c + Math.sin(a) * r] as const);
  return (
    <div className="od-scope" aria-hidden="true">
      <div className="od-scope__sweep" />
      <svg viewBox="0 0 600 600" className="od-scope__svg">
        {[60, 120, 180, 240].map((r) => (
          <circle key={r} cx={c} cy={c} r={r} className="od-scope__ring" />
        ))}
        <circle cx={c} cy={c} r={290} className="od-scope__bezel" />
        {Array.from({ length: 120 }).map((_, i) => {
          const a = (i / 120) * Math.PI * 2;
          const r0 = i % 10 === 0 ? 276 : 283;
          return (
            <line
              // biome-ignore lint/suspicious/noArrayIndexKey: static tick marks
              key={i}
              x1={c + Math.cos(a) * r0}
              y1={c + Math.sin(a) * r0}
              x2={c + Math.cos(a) * 290}
              y2={c + Math.sin(a) * 290}
              className="od-scope__tick"
            />
          );
        })}
        <polygon points={pts.map(([x, y]) => `${x},${y}`).join(" ")} className="od-scope__hull" />
        {pts.map(([x, y], i) => (
          <g key={`${x}-${y}`}>
            <line x1={c} y1={c} x2={x} y2={y} className="od-scope__spoke" />
            <circle
              cx={x}
              cy={y}
              r={NODES[i][2] ? 5 : 3.5}
              className={NODES[i][2] ? "od-scope__node is-hot" : "od-scope__node"}
            />
          </g>
        ))}
        <circle cx={c} cy={c} r={6} className="od-scope__core" />
      </svg>
    </div>
  );
}
