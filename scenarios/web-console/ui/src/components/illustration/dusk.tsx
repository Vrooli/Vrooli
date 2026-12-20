/**
 * Dusk: Web Console's illustration kit.
 *
 * The new-session horizon sets the world — a dusk sky over layered ridges.
 * Other surfaces reuse that world to explain something, so each drawing is a
 * small scene whose pieces carry meaning:
 *
 * - the sun is a coding plan's own usage; when it sets, the plan is out;
 * - session cards sit on the ridge, joined by the path the work travels;
 * - the credit moon is Vrooli credits — it rises to light the path when the
 *   sun is down, and fills as credits are added;
 * - the cabin is this machine, the gate is something the user owns (a key or
 *   an account), the bridge carries a summary between agents.
 *
 * Paint is token driven (`--dusk-*` in dusk.css), so both themes render it;
 * the console's primary colour is never used here — it belongs to actions.
 * Motion is slow and stops under prefers-reduced-motion.
 */
import type { ReactNode } from "react";
import { H, W, type DuskIds } from "./duskIds";
import "./dusk.css";


const AGENT_GLYPHS: Record<string, ReactNode> = {
  claude: <path d="M8 1.6v12.8M2.5 4.8l11 6.4M13.5 4.8l-11 6.4" />,
  codex: <><circle cx="8" cy="8" r="2.1" /><path d="M8 1.9a6.1 6.1 0 0 1 5.28 9.15M8 14.1a6.1 6.1 0 0 1-5.28-9.15" /></>,
  opencode: <path d="M5.6 3.4 1.8 8l3.8 4.6M10.4 3.4 14.2 8l-3.8 4.6" />,
  grok: <path d="M2.4 13.6 13.6 2.4M9.4 2.4h4.2v4.2M2.4 6.2 6.1 2.5" />,
  agy: <path d="M8 2.2 13 9.4H3zM4.4 12.9h7.2" />,
};

/** An agent's mark on a 16-unit grid, centred on (cx, cy). */
export function AgentGlyph({ harness, cx, cy, size = 14, className = "dk-glyph" }: { harness: string; cx: number; cy: number; size?: number; className?: string }) {
  const s = size / 16;
  return <g className={className} transform={`translate(${String(cx - size / 2)} ${String(cy - size / 2)}) scale(${String(s)})`}>{AGENT_GLYPHS[harness] ?? AGENT_GLYPHS.codex}</g>;
}

export function DuskDefs({ ids }: { ids: DuskIds }) {
  return <defs>
    <linearGradient id={ids.sky} x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" className="dk-sky-1" />
      <stop offset=".55" className="dk-sky-2" />
      <stop offset="1" className="dk-sky-3" />
    </linearGradient>
    <radialGradient id={ids.glow}>
      <stop offset="0" className="dk-glow-0" />
      <stop offset="1" className="dk-glow-1" />
    </radialGradient>
    <radialGradient id={ids.moon} cx=".4" cy=".35" r=".75">
      <stop offset="0" className="dk-moon-0" />
      <stop offset="1" className="dk-moon-1" />
    </radialGradient>
    <radialGradient id={ids.sun} cx=".5" cy=".4" r=".7">
      <stop offset="0" className="dk-sun-0" />
      <stop offset="1" className="dk-sun-1" />
    </radialGradient>
    <linearGradient id={ids.cone} x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" className="dk-cone-0" />
      <stop offset="1" className="dk-cone-1" />
    </linearGradient>
    <linearGradient id={ids.rise} x1="0" y1="1" x2="0" y2="0">
      <stop offset="0" className="dk-rise-0" />
      <stop offset="1" className="dk-rise-1" />
    </linearGradient>
    <radialGradient id={ids.window}>
      <stop offset="0" className="dk-window-0" />
      <stop offset="1" className="dk-window-1" />
    </radialGradient>
  </defs>;
}

const STARS: [number, number, number][] = [[22, 12, .9], [58, 24, .7], [96, 9, 1.1], [131, 30, .6], [214, 13, .8], [247, 31, .7], [282, 10, 1], [318, 22, .8], [170, 8, .6], [306, 40, .5]];

/** Sky, stars and a horizon glow. `glowX` places the warm light on the horizon. */
export function Sky({ ids, glowX = 168, stars = true, night = false }: { ids: DuskIds; glowX?: number; stars?: boolean; night?: boolean }) {
  return <>
    <rect width={W} height={H} fill={`url(#${ids.sky})`} className={night ? "dk-sky dk-sky--night" : "dk-sky"} />
    <ellipse cx={glowX} cy={70} rx={120} ry={44} fill={`url(#${ids.glow})`} className={night ? "dk-horizon dk-horizon--dim" : "dk-horizon"} />
    {stars && STARS.map(([x, y, r], i) => <circle key={i} cx={x} cy={y} r={r} className="dk-star" style={{ animationDelay: `${String(i * 0.7)}s` }} />)}
  </>;
}

/** Three ridge layers; the near ridge is where session cards sit. */
export function Ridges() {
  return <>
    <path className="dk-ridge dk-ridge--far" d="M0 66 L18 60 L34 63 L52 54 L70 59 L88 52 L106 58 L124 55 L146 61 L166 51 L188 58 L208 53 L230 60 L250 52 L270 58 L292 50 L314 57 L336 54 V96 H0Z" />
    <path className="dk-ridge dk-ridge--mid" d="M0 74 L22 69 L44 73 L70 66 L96 72 L124 67 L152 73 L180 68 L208 74 L236 67 L262 72 L290 66 L314 71 L336 68 V96 H0Z" />
    <path className="dk-ridge dk-ridge--near" d="M0 84 C34 78 70 82 104 80 S172 78 208 81 S280 83 336 78 V96 H0Z" />
    <path className="dk-trees" d="M8 84l3-8 3 8zM16 85l2.4-6 2.4 6zM318 80l3-8 3 8zM327 80l2.4-6 2.4 6z" />
  </>;
}

/** A plan's sun. Drawn before the ridges so a setting sun sinks behind them. */
export function Sun({ ids, harness, cx, cy, r = 13, state = "set" }: { ids: DuskIds; harness?: string; cx: number; cy: number; r?: number; state?: "set" | "up" | "rising" }) {
  return <g className={`dk-sun dk-sun--${state}`}>
    <circle cx={cx} cy={cy} r={r * 2.6} fill={`url(#${ids.glow})`} className="dk-sun-halo" />
    <circle cx={cx} cy={cy} r={r} fill={`url(#${ids.sun})`} className="dk-sun-disc" />
    {harness && <AgentGlyph harness={harness} cx={cx} cy={cy - r * 0.28} size={r * 1.05} className="dk-sun-glyph" />}
  </g>;
}

/**
 * Vrooli credits. `fill` (0–1) is how full the moon is; a full moon lights
 * the path below it. Empty moons are outlined so a top-up has somewhere to go.
 */
export function CreditMoon({ ids, cx, cy, r = 12, fill = 1, cone, lit = fill > 0.05 }: { ids: DuskIds; cx: number; cy: number; r?: number; fill?: number; cone?: { x1: number; x2: number; y: number }; lit?: boolean }) {
  const level = Math.max(0, Math.min(1, fill));
  const top = cy + r - level * 2 * r;
  const clip = `${ids.fill}-${String(Math.round(cx))}`;
  return <g className={lit ? "dk-moon dk-moon--lit" : "dk-moon"}>
    {cone && lit && <path className="dk-cone" d={`M${String(cx - r * 0.7)} ${String(cy + r * 0.6)} L${String(cone.x1)} ${String(cone.y)} L${String(cone.x2)} ${String(cone.y)} L${String(cx + r * 0.7)} ${String(cy + r * 0.6)}Z`} fill={`url(#${ids.cone})`} />}
    {lit && <circle cx={cx} cy={cy} r={r * 2.4} fill={`url(#${ids.glow})`} className="dk-moon-halo" />}
    <clipPath id={clip}><rect x={cx - r - 1} y={top} width={2 * r + 2} height={2 * r + 2} className="dk-moon-level" /></clipPath>
    <circle cx={cx} cy={cy} r={r} className="dk-moon-shell" />
    <circle cx={cx} cy={cy} r={r} fill={`url(#${ids.moon})`} clipPath={`url(#${clip})`} />
    {level > 0.02 && level < 0.98 && <path className="dk-moon-surface" d={`M${String(cx - chord(r, top - cy))} ${String(top)}h${String(2 * chord(r, top - cy))}`} />}
    <path className="dk-moon-mark" d={`M${String(cx + 1.2)} ${String(cy - r * 0.62)}l-${String(r * 0.5)} ${String(r * 0.7)}h${String(r * 0.42)}l-${String(r * 0.12)} ${String(r * 0.56)} ${String(r * 0.5)}-${String(r * 0.72)}h-${String(r * 0.42)}z`} />
  </g>;
}

function chord(r: number, dy: number): number {
  return Math.sqrt(Math.max(0, r * r - dy * dy));
}

export type CardState = "live" | "dim" | "waiting";

/** A coding session: a small terminal window resting on the ridge. */
export function SessionCard({ ids, x, y, w = 50, h = 34, state = "live", harness, ping = false }: { ids: DuskIds; x: number; y: number; w?: number; h?: number; state?: CardState; harness?: string; ping?: boolean }) {
  return <g className={`dk-card dk-card--${state}`} transform={`translate(${String(x)} ${String(y)})`}>
    {state === "live" && <ellipse cx={w / 2} cy={h / 2} rx={w * 0.95} ry={h * 0.95} fill={`url(#${ids.window})`} className="dk-card-glow" />}
    <rect width={w} height={h} rx="6" className="dk-card-body" />
    <path d={`M0 9h${String(w)}`} className="dk-card-rule" />
    <circle cx="6" cy="4.6" r="1.3" className="dk-card-dot" /><circle cx="10.5" cy="4.6" r="1.3" className="dk-card-dot" /><circle cx="15" cy="4.6" r="1.3" className="dk-card-dot" />
    {harness && <AgentGlyph harness={harness} cx={w - 8} cy={4.6} size={6.5} className="dk-card-mark" />}
    <path d={`M6 16l3.4 2.6L6 21.2M12 21.2h${String(Math.min(16, w - 26))}`} className="dk-card-line dk-card-line--strong" />
    <path d={`M6 27h${String(w - 18)}`} className="dk-card-line" />
    {state === "live" && <rect x={w - 14} y="24.6" width="5" height="5" rx="1" className="dk-card-caret" />}
    {ping && <rect x="-3" y="-3" width={w + 6} height={h + 6} rx="9" className="dk-card-ping" />}
  </g>;
}

/** The route the work travels. `lit` draws it as moving light. */
export function Trail({ d, lit = false, broken = false }: { d: string; lit?: boolean; broken?: boolean }) {
  return <>
    <path d={d} className="dk-trail" />
    {lit && <path d={d} className="dk-trail dk-trail--lit" />}
    {broken && <path d={d} className="dk-trail dk-trail--broken" />}
  </>;
}

/** This machine: a cabin on the ridge with its window lit. */
export function Cabin({ ids, x, y, lit = true }: { ids: DuskIds; x: number; y: number; lit?: boolean }) {
  return <g className="dk-cabin" transform={`translate(${String(x)} ${String(y)})`}>
    {lit && <ellipse cx="22" cy="20" rx="34" ry="26" fill={`url(#${ids.window})`} className="dk-card-glow" />}
    <path d="M2 18 L22 3 L42 18 V40 H2Z" className="dk-cabin-body" />
    <path d="M-1 19 L22 1.5 L45 19" className="dk-cabin-roof" />
    <rect x="30" y="4" width="5" height="9" className="dk-cabin-body" />
    <rect x="9" y="20" width="14" height="11" rx="1.6" className={lit ? "dk-cabin-window dk-cabin-window--lit" : "dk-cabin-window"} />
    <path d="M13 23.5h6v4h-6zM14.5 22v1.5M17.5 22v1.5M14.5 27.5V29M17.5 27.5V29" className="dk-cabin-chip" />
    <rect x="28" y="25" width="8" height="15" rx="1" className="dk-cabin-door" />
    {lit && <path d="M32.5 -1 q3 -4 0 -8 q-3 -4 0 -8" className="dk-smoke" />}
  </g>;
}

/** Something the user owns opens the way: an arch gate with a seal. */
export function Gate({ x, y, kind }: { x: number; y: number; kind: "key" | "account" }) {
  return <g className="dk-gate" transform={`translate(${String(x)} ${String(y)})`}>
    <path d="M2 34 V12 a14 14 0 0 1 28 0 V34" className="dk-gate-arch" />
    <path d="M7 34 V13 a9 9 0 0 1 18 0 V34" className="dk-gate-inner" />
    <circle cx="16" cy="14" r="7.2" className="dk-gate-seal" />
    {kind === "key"
      ? <g className="dk-gate-icon dk-tilt"><circle cx="13.6" cy="14" r="2.6" /><path d="M16.2 14h4.6M19 14v2.2" /></g>
      : <g className="dk-gate-icon"><circle cx="16" cy="12" r="2.3" /><path d="M12 18.2c.8-2.3 2.2-3.3 4-3.3s3.2 1 4 3.3" /></g>}
  </g>;
}

/** A light bridge between two hills; pages of summary cross it. */
export function Bridge({ x1, x2, y }: { x1: number; x2: number; y: number }) {
  const mid = (x1 + x2) / 2;
  const d = `M${String(x1)} ${String(y)} Q${String(mid)} ${String(y - 26)} ${String(x2)} ${String(y)}`;
  return <g className="dk-bridge">
    <path d={d} className="dk-bridge-deck" />
    <path d={`M${String(x1)} ${String(y + 6)} Q${String(mid)} ${String(y - 18)} ${String(x2)} ${String(y + 6)}`} className="dk-bridge-rail" />
    {[0.3, 0.5, 0.7].map((t, i) => <rect key={t} className="dk-page" style={{ animationDelay: `${String(i * 0.9)}s`, offsetPath: `path("${d}")` }} width="9" height="11" rx="1.6" x="-4.5" y="-13" />)}
  </g>;
}

/** The frame every scene draws into. */
export function DuskScene({ label, kind, children, className = "" }: { label: string; kind: string; children: ReactNode; className?: string }) {
  return <svg className={`dk ${className}`} viewBox={`0 0 ${String(W)} ${String(H)}`} role="img" aria-label={label} data-illustration={kind} preserveAspectRatio="xMidYMid slice">{children}</svg>;
}
