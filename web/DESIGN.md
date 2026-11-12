# WSARTEX Design Direction — Operation Dossier

## Visual world

WSARTEX is an autonomous penetration-testing system: an LLM agent reasons about an
attack surface, acts on it, and leaves a verifiable trail. The interface should read
like a **live operation dossier** — a classified field log being written in real time
by a machine that never sleeps. Not a dashboard of cards, not a marketing page: a
command surface.

The metaphor drives every choice:

- **Dossier** — tabular, monospaced evidence; ruled lines; stamped classifications;
  redacted spans; serial numbers; a reading rhythm like a printed report.
- **Live signal** — one electric green that only ever means "the machine is acting
  now". It pulses, traces, and draws attention the way a terminal cursor does.
- **Alert** — one amber, reserved for things that need a human decision (approvals,
  high-severity findings, warnings). It never decorates.
- **Surface** — deep ink/graphite, near-black but never pure; light mode is a pale
  "paper" dossier. Depth comes from ruled lines and offset hairlines, not soft cards.

## Mode

- Global app (tasks, dashboard, system) → **Operate**: scanability, density, real-time state.
- Login / setup → **Experience**: the dossier cover; the product leads from the first viewport.

## The eight targets

1. **Typography** — Display in a tight-tracked grotesque (Geist); data, evidence,
   serials, and timestamps in a true monospace (Geist Mono / JetBrains Mono). Clear
   scale steps; balanced headings; measure held to ~68ch; tabular numerals everywhere
   numbers appear. Chinese body copy keeps a readable system fallback stack.
2. **Whitespace** — tight groups, generous separation; more space above a heading
   than below; ruled hairlines carry structure instead of filled panels where possible.
3. **Visual hierarchy** — one dominant live-signal element per view; headings carry
   their own weight (no eyebrow/kicker labels); severity and status read at a glance
   through a single consistent code (color + weight + mark).
4. **Color** — restrained palette: ink, paper, one signal green, one alert amber,
   one critical red, plus a cold steel secondary. Signal and alert are semantic, never decorative.
5. **Motion** — one authored moment per view (the dossier "writes itself in":
   staggered reveal, scanning trace, evidence line drawing). Exponential ease-out from
   an already-visible default. Honors `prefers-reduced-motion`.
6. **Micro-interaction** — hover raises and sharpens; focus rings are drawn from the
   signal palette; buttons name their action; live regions announce state changes.
7. **Responsive** — the dossier reflows: hero grid collapses, evidence tables scroll
   or restack, type scales fluidly, touch targets ≥44px.
8. **Originality** — the dossier conceit, the classification stamps, the redaction
   treatment, and the signal-trace hero are ownable. No generic SaaS dashboard, no
   gradient text, no glassmorphism, no icon-card grids.

## Bans (from craft floor)

No kicker/eyebrow labels above headings. No gradient text. No same-size icon-card
grids. No hard offset block shadows. No glass/blur as decoration. No colored 2px+
border-left accents. Monospace only for data/code/measurement, never as a costume.
