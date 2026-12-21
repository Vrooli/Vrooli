/**
 * Aquila's dusk pieces, redrawn for the account site.
 *
 * Adapted from Web Console's illustration kit (scenarios/web-console/ui/src/
 * components/illustration/dusk.tsx) so the sign-in reads as the same world:
 * a plan's sun sets behind the ridges, the credit moon is Vrooli credits and
 * lights the path when it fills, session cards sit on the ridge, and the
 * account is a gate. Paint comes from `--aq-*` tokens in aquila.css.
 */
import { useId, type ReactNode } from 'react';

/** Builds an SVG attribute from numbers without float noise. */
function svg(strings: TemplateStringsArray, ...values: number[]): string {
  return strings.reduce((text, part, index) => text + part + (index < values.length ? String(Math.round((values[index] ?? 0) * 100) / 100) : ''), '');
}

export function useDuskIds() {
  const base = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  return { sky: `${base}-sky`, glow: `${base}-glow`, moon: `${base}-moon`, sun: `${base}-sun`, cone: `${base}-cone`, fill: `${base}-fill`, window: `${base}-window` };
}
export type DuskIds = ReturnType<typeof useDuskIds>;

export function DuskDefs({ ids }: { ids: DuskIds }) {
  return (
    <defs>
      <linearGradient id={ids.sky} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" className="aq-sky-1" />
        <stop offset=".58" className="aq-sky-2" />
        <stop offset="1" className="aq-sky-3" />
      </linearGradient>
      <radialGradient id={ids.glow}>
        <stop offset="0" className="aq-glow-0" />
        <stop offset="1" className="aq-glow-1" />
      </radialGradient>
      <radialGradient id={ids.moon} cx=".4" cy=".35" r=".75">
        <stop offset="0" className="aq-moon-0" />
        <stop offset="1" className="aq-moon-1" />
      </radialGradient>
      <radialGradient id={ids.sun} cx=".5" cy=".4" r=".7">
        <stop offset="0" className="aq-sun-0" />
        <stop offset="1" className="aq-sun-1" />
      </radialGradient>
      <linearGradient id={ids.cone} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" className="aq-cone-0" />
        <stop offset="1" className="aq-cone-1" />
      </linearGradient>
      <radialGradient id={ids.window}>
        <stop offset="0" className="aq-window-0" />
        <stop offset="1" className="aq-window-1" />
      </radialGradient>
    </defs>
  );
}

/** A plan's sun, drawn before the ridges so it sinks behind them. */
export function Sun({ ids, cx, cy, r = 16 }: { ids: DuskIds; cx: number; cy: number; r?: number }) {
  return (
    <g className="aq-sun">
      <circle cx={cx} cy={cy} r={r * 2.6} fill={`url(#${ids.glow})`} className="aq-sun-halo" />
      <circle cx={cx} cy={cy} r={r} fill={`url(#${ids.sun})`} className="aq-sun-disc" />
    </g>
  );
}

/**
 * Vrooli credits. The moon fills from empty to full once, then lights the
 * cone below it. Under reduced motion it is simply full.
 */
export function CreditMoon({ ids, cx, cy, r = 18, cone }: { ids: DuskIds; cx: number; cy: number; r?: number; cone?: { x1: number; x2: number; y: number } }) {
  // How far the level travels from empty to full.
  const depth: Record<`--${string}`, string> = { '--aq-depth': svg`${2 * r + 2}px` };
  return (
    <g className="aq-moon">
      {cone && <path className="aq-cone" d={svg`M${cx - r * 0.7} ${cy + r * 0.6} L${cone.x1} ${cone.y} L${cone.x2} ${cone.y} L${cx + r * 0.7} ${cy + r * 0.6}Z`} fill={`url(#${ids.cone})`} />}
      <circle cx={cx} cy={cy} r={r * 2.4} fill={`url(#${ids.glow})`} className="aq-moon-halo" />
      <clipPath id={ids.fill}>
        <circle cx={cx} cy={cy} r={r} />
      </clipPath>
      <circle cx={cx} cy={cy} r={r} className="aq-moon-shell" />
      <g clipPath={`url(#${ids.fill})`}>
        <rect className="aq-moon-level" x={cx - r - 1} y={cy - r} width={2 * r + 2} height={2 * r + 2} fill={`url(#${ids.moon})`} style={depth} />
      </g>
      <path className="aq-moon-mark" d={svg`M${cx + 1.6} ${cy - r * 0.62}l-${r * 0.5} ${r * 0.7}h${r * 0.42}l-${r * 0.12} ${r * 0.56} ${r * 0.5}-${r * 0.72}h-${r * 0.42}z`} />
    </g>
  );
}

/** A coding session: a small terminal window resting on the ridge. */
export function SessionCard({ ids, x, y, w = 58, h = 40, scale = 1, live = false }: { ids: DuskIds; x: number; y: number; w?: number; h?: number; scale?: number; live?: boolean }) {
  return (
    <g className={live ? 'aq-card aq-card--live' : 'aq-card'} transform={svg`translate(${x} ${y}) scale(${scale})`}>
      {live && <ellipse cx={w / 2} cy={h / 2} rx={w * 0.95} ry={h * 0.95} fill={`url(#${ids.window})`} className="aq-card-glow" />}
      <rect width={w} height={h} rx="7" className="aq-card-body" />
      <path d={svg`M0 10h${w}`} className="aq-card-rule" />
      <circle cx="7" cy="5.2" r="1.5" className="aq-card-dot" /><circle cx="12" cy="5.2" r="1.5" className="aq-card-dot" /><circle cx="17" cy="5.2" r="1.5" className="aq-card-dot" />
      <path d={svg`M7 18l4 3-4 3M14 24h${Math.min(18, w - 28)}`} className="aq-card-line aq-card-line--strong" />
      <path d={svg`M7 32h${w - 22}`} className="aq-card-line" />
      {live && <rect x={w - 15} y="28.6" width="6" height="6" rx="1.2" className="aq-card-caret" />}
    </g>
  );
}

/** Your account: an arch gate with a person on its seal. */
export function AccountGate({ x, y, scale = 1 }: { x: number; y: number; scale?: number }) {
  return (
    <g className="aq-gate" transform={svg`translate(${x} ${y}) scale(${scale})`}>
      <path d="M7 34 V13 a9 9 0 0 1 18 0 V34" className="aq-gate-inner" />
      <path d="M2 34 V12 a14 14 0 0 1 28 0 V34" className="aq-gate-arch" />
      <circle cx="16" cy="14" r="7.2" className="aq-gate-seal" />
      <g className="aq-gate-icon"><circle cx="16" cy="12" r="2.3" /><path d="M12 18.2c.8-2.3 2.2-3.3 4-3.3s3.2 1 4 3.3" /></g>
    </g>
  );
}

/** The route the work travels; `lit` draws it as moving light. */
export function Trail({ d, lit = false }: { d: string; lit?: boolean }) {
  return (
    <>
      <path d={d} className="aq-trail" />
      {lit && <path d={d} className="aq-trail aq-trail--lit" pathLength={100} />}
    </>
  );
}

const STARS: [number, number, number][] = [[24, 16, 1], [62, 34, .8], [108, 12, 1.2], [150, 40, .7], [238, 18, .9], [276, 44, .7], [318, 14, 1.1], [344, 36, .8], [184, 10, .7]];

/** Sky, stars and the warm light where the sun went down. */
export function Sky({ ids, width, height, glowX }: { ids: DuskIds; width: number; height: number; glowX: number }) {
  return (
    <>
      <rect width={width} height={height} fill={`url(#${ids.sky})`} />
      <ellipse cx={glowX} cy={126} rx={150} ry={56} fill={`url(#${ids.glow})`} className="aq-horizon" />
      {STARS.map(([x, y, r], i) => <circle key={i} cx={x} cy={y} r={r} className="aq-star" style={{ animationDelay: svg`${i * 0.7}s` }} />)}
    </>
  );
}

/** The far and middle ridges, drawn over the sun. */
export function FarRidges() {
  return (
    <>
      <path className="aq-ridge aq-ridge--far" d="M0 118 L20 110 L38 114 L58 103 L78 109 L98 100 L118 107 L138 103 L162 110 L184 99 L208 107 L230 101 L254 109 L276 99 L298 106 L322 97 L346 104 L360 100 V180 H0Z" />
      <path className="aq-ridge aq-ridge--mid" d="M0 132 L24 126 L48 131 L76 122 L104 129 L134 123 L164 130 L194 124 L224 131 L254 123 L282 129 L312 122 L338 127 L360 124 V180 H0Z" />
    </>
  );
}

/** The near ridge, where sessions and the gate stand. */
export function NearRidge() {
  return <path className="aq-ridge aq-ridge--near" d="M0 156 C40 149 80 153 120 151 S196 148 236 152 S312 154 360 148 V180 H0Z" />;
}

/** The frame every drawing uses. Decorative: the words beside it carry meaning. */
export function DuskFrame({ width, height, kind, children, className = '' }: { width: number; height: number; kind: string; children: ReactNode; className?: string }) {
  return (
    <svg className={`aq-art ${className}`} viewBox={svg`0 0 ${width} ${height}`} aria-hidden="true" focusable="false" data-illustration={kind} preserveAspectRatio="xMidYMax slice">
      {children}
    </svg>
  );
}
