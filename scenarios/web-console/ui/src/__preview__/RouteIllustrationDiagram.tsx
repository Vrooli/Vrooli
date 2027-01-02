/**
 * One illustration per continuation situation. Each drawing shows the real
 * mechanism of the route it sits above — where the work is now, what carries
 * it, and where it lands — so the picture explains before the copy does.
 *
 * Colours come from the console's tokens through CSS custom properties, so
 * every drawing follows the active theme. Motion is limited to slow flow and
 * a single focal pulse and stops entirely under prefers-reduced-motion.
 */
import type { ReactNode } from "react";

export type IllustrationKind = "credits" | "local" | "key" | "handoff" | "topup" | "signin" | "active" | "wait" | "unavailable";

const at = (x: number, y: number, scale?: number) => `translate(${String(x)} ${String(y)})${scale === undefined ? "" : ` scale(${String(scale)})`}`;

const AGENT_GLYPHS: Record<string, ReactNode> = {
  claude: <path d="M8 1.6v12.8M2.5 4.8l11 6.4M13.5 4.8l-11 6.4" />,
  codex: <><circle cx="8" cy="8" r="2.1" /><path d="M8 1.9a6.1 6.1 0 0 1 5.28 9.15M8 14.1a6.1 6.1 0 0 1-5.28-9.15" /></>,
  opencode: <path d="M5.6 3.4 1.8 8l3.8 4.6M10.4 3.4 14.2 8l-3.8 4.6" />,
  grok: <path d="M2.4 13.6 13.6 2.4M9.4 2.4h4.2v4.2M2.4 6.2 6.1 2.5" />,
  agy: <path d="M8 2.2 13 9.4H3zM4.4 12.9h7.2" />,
};

function Glyph({ harness, x, y, scale = 1.25, tone = "ink" }: { harness: string; x: number; y: number; scale?: number; tone?: "ink" | "faint" }) {
  return <g transform={at(x, y, scale)} className={`pl-glyph pl-glyph--${tone}`}>{AGENT_GLYPHS[harness] ?? AGENT_GLYPHS.codex}</g>;
}

/** A session tile: the destination every route lands on. */
function SessionTile({ x, y, live = true }: { x: number; y: number; live?: boolean }) {
  return <g transform={at(x, y)}>
    <rect width="44" height="44" rx="8" className={live ? "pl-plate pl-plate--live" : "pl-plate"} />
    <path d="M12 16l7 6-7 6M22 28h10" className={live ? "pl-stroke" : "pl-stroke pl-stroke--faint"} />
    {live && <circle className="pl-ping" cx="22" cy="22" r="25" />}
  </g>;
}

function HarnessTile({ x, y, harness, exhausted = false }: { x: number; y: number; harness: string; exhausted?: boolean }) {
  return <g transform={at(x, y)}>
    <rect width="44" height="44" rx="8" className="pl-plate" />
    <Glyph harness={harness} x={12} y={12} />
    {exhausted && <circle cx="22" cy="22" r="27" className="pl-ring-warn pl-flow pl-flow--slow" />}
  </g>;
}

function Backdrop() {
  return <>
    <defs>
      <radialGradient id="pl-halo" cx="50%" cy="50%" r="60%">
        <stop offset="0" className="pl-halo-stop" />
        <stop offset="1" className="pl-halo-stop pl-halo-stop--end" />
      </radialGradient>
    </defs>
    <path d="M12 18h312M12 48h312M12 78h312" className="pl-grid" />
  </>;
}

function Credits({ harness, destination }: { harness: string; destination: string }) {
  return <>
    <Backdrop />
    <HarnessTile x={16} y={26} harness={harness} exhausted />
    <path d="M64 48h68" className="pl-wire pl-flow" />
    <g transform="translate(142 30)">
      <ellipse cx="18" cy="18" rx="30" ry="22" fill="url(#pl-halo)" />
      <circle cx="18" cy="18" r="17" className="pl-plate pl-plate--live" />
      <path d="M19 8l-6.5 11h5.5l-1 8.5L24.5 16h-5.5z" className="pl-fill" />
      <circle className="pl-ping" cx="18" cy="18" r="18" />
    </g>
    <path d="M178 48h90" className="pl-wire pl-flow" />
    {destination !== harness
      ? <g transform="translate(272 26)"><rect width="44" height="44" rx="8" className="pl-plate pl-plate--live" /><Glyph harness={destination} x={12} y={12} /><circle className="pl-ping" cx="22" cy="22" r="25" /></g>
      : <SessionTile x={272} y={26} />}
    <path d="M64 56C112 90 222 90 272 64" className="pl-dashed" />
  </>;
}

function Local() {
  return <>
    <Backdrop />
    <SessionTile x={18} y={26} live={false} />
    <path d="M62 48h54" className="pl-wire pl-flow" />
    <g transform="translate(126 16)">
      <ellipse cx="38" cy="30" rx="46" ry="34" fill="url(#pl-halo)" />
      <rect x="8" y="0" width="60" height="60" rx="8" className="pl-plate pl-plate--live" />
      <rect x="24" y="16" width="28" height="28" rx="4" className="pl-plate" />
      <rect className="pl-chip pl-glow" x="31" y="23" width="14" height="14" rx="2" />
      <path d="M24 10V3M32 10V3M42 10V3M50 10V3M24 50v7M32 50v7M42 50v7M50 50v7" className="pl-stroke pl-stroke--faint" />
    </g>
    <path d="M194 48h78" className="pl-wire pl-flow" />
    <SessionTile x={272} y={26} />
  </>;
}

function Key({ harness }: { harness: string }) {
  return <>
    <Backdrop />
    <HarnessTile x={18} y={26} harness={harness} />
    <path d="M62 48h60" className="pl-wire pl-flow" />
    <g transform="translate(132 26)">
      <rect width="72" height="44" rx="8" className="pl-plate pl-plate--live" />
      <g className="pl-tilt" transform="translate(14 13)">
        <circle cx="8" cy="9" r="6.5" className="pl-stroke" />
        <path d="M13 11l9 6M18 14.5l3 2M21 16.2l2.8-2" className="pl-stroke" />
      </g>
      <path d="M46 16h12M46 22h8M46 28h10" className="pl-stroke pl-stroke--faint" />
    </g>
    <path d="M204 48h68" className="pl-wire pl-flow" />
    <SessionTile x={272} y={26} />
  </>;
}

function Handoff({ harness, destination }: { harness: string; destination: string }) {
  return <>
    <Backdrop />
    <g transform="translate(16 20)">
      <rect width="96" height="56" rx="8" className="pl-plate" />
      <Glyph harness={harness} x={10} y={10} scale={1.1} />
      <path d="M36 16h44M36 24h30M36 32h38M36 40h22" className="pl-lines" />
    </g>
    <g transform="translate(224 20)">
      <ellipse cx="48" cy="28" rx="62" ry="40" fill="url(#pl-halo)" />
      <rect width="96" height="56" rx="8" className="pl-plate pl-plate--live" />
      <Glyph harness={destination} x={10} y={10} scale={1.1} />
      <path d="M36 16h44M36 24h30M36 32h38" className="pl-lines pl-lines--live" />
    </g>
    <path d="M112 34C154 10 182 10 224 34" className="pl-wire pl-flow" />
    <path d="M112 48h112" className="pl-wire pl-flow pl-flow--slow" />
    <path d="M112 62C154 86 182 86 224 62" className="pl-dashed" />
    <rect className="pl-bob" x="146" y="29" width="18" height="5" rx="2.5" />
    <rect className="pl-bob pl-bob--2" x="166" y="44" width="14" height="5" rx="2.5" />
    <rect className="pl-bob pl-bob--3" x="184" y="30" width="11" height="5" rx="2.5" />
  </>;
}

/** The gauge fills with the chosen amount, so the slider has a visible result. */
function TopUp({ fill }: { fill: number }) {
  const width = Math.max(8, Math.min(152, fill * 152));
  return <>
    <Backdrop />
    <g transform="translate(18 26)">
      <rect width="44" height="44" rx="8" className="pl-plate pl-plate--warn" />
      <rect x="11" y="15" width="20" height="16" rx="3" className="pl-stroke pl-stroke--warn" />
      <path d="M31 21h3v4h-3" className="pl-stroke pl-stroke--warn" />
      <rect x="14" y="19" width="5" height="8" rx="1" className="pl-fill--warn" />
    </g>
    <path d="M62 48h24" className="pl-wire pl-flow" />
    <g transform="translate(90 38)">
      <rect width="156" height="20" rx="10" className="pl-track" />
      <rect x="2" y="2" width={width} height="16" rx="8" className="pl-gauge" />
      <circle className="pl-pulse" cx={Math.min(150, width)} cy="10" r="3" />
      <path d="M12 0v-5M78 0v-4M144 0v-5M12 20v5M78 20v4M144 20v5" className="pl-stroke pl-stroke--faint" />
    </g>
    <path d="M246 48h26" className="pl-wire pl-flow" />
    <SessionTile x={272} y={26} />
  </>;
}

function SignIn({ harness }: { harness: string }) {
  return <>
    <Backdrop />
    <HarnessTile x={16} y={26} harness={harness} exhausted />
    <path d="M64 48h76" className="pl-dashed" />
    <g transform="translate(144 22)">
      <ellipse cx="24" cy="26" rx="40" ry="32" fill="url(#pl-halo)" />
      <rect width="48" height="52" rx="10" className="pl-plate pl-plate--live" />
      <circle cx="24" cy="20" r="7" className="pl-stroke" />
      <path d="M12 40c2.5-7 7-10 12-10s9.5 3 12 10" className="pl-stroke" />
      <circle className="pl-ping" cx="24" cy="26" r="26" />
    </g>
    <path d="M192 48h76" className="pl-wire pl-flow" />
    <SessionTile x={272} y={26} />
  </>;
}

function Active({ harness, fill }: { harness: string; fill: number }) {
  const sweep = Math.max(0.02, Math.min(0.98, fill));
  const angle = sweep * Math.PI * 2 - Math.PI / 2;
  const end = `${String(24 + 16 * Math.cos(angle))} ${String(30 + 16 * Math.sin(angle))}`;
  return <>
    <Backdrop />
    <HarnessTile x={18} y={26} harness={harness} />
    <path d="M62 48h72" className="pl-wire pl-flow" />
    <g transform="translate(144 18)">
      <circle cx="24" cy="30" r="24" className="pl-plate pl-plate--live" />
      <circle cx="24" cy="30" r="16" className="pl-track-ring" />
      <path d={`M24 14A16 16 0 ${sweep > 0.5 ? "1" : "0"} 1 ${end}`} className="pl-stroke pl-stroke--bold" />
      <circle className="pl-pulse" cx="24" cy="30" r="23" />
    </g>
    <path d="M192 48h64" className="pl-wire pl-flow" />
    <SessionTile x={264} y={26} />
    <path d="M62 80h202" className="pl-dashed" />
  </>;
}

function Wait() {
  return <>
    <ellipse cx="168" cy="48" rx="132" ry="30" className="pl-dashed pl-flow pl-flow--slow" />
    <ellipse cx="168" cy="48" rx="92" ry="20" className="pl-orbit" />
    <g transform="translate(144 24)">
      <circle cx="24" cy="24" r="22" className="pl-plate pl-plate--live" />
      <path d="M24 11v13l8 5" className="pl-stroke" />
      <circle className="pl-pulse" cx="24" cy="24" r="27" />
    </g>
    <circle className="pl-dot pl-pulse" cx="36" cy="48" r="4" />
    <circle className="pl-dot pl-pulse pl-pulse--late" cx="300" cy="48" r="4" />
  </>;
}

function Unavailable({ harness }: { harness: string }) {
  return <>
    <Backdrop />
    <HarnessTile x={18} y={26} harness={harness} />
    <path d="M62 48h54" className="pl-wire-error" />
    <path d="M130 42l10 12M140 42l-10 12" className="pl-stroke pl-stroke--error" />
    <g transform="translate(156 32)">
      <circle cx="16" cy="16" r="16" className="pl-plate pl-plate--error" />
      <path d="M16 8v10M16 23v.5" className="pl-stroke pl-stroke--error" />
    </g>
    <path d="M188 48h40" className="pl-wire-error" />
    <path d="M228 48c11-13 30-13 42 0" className="pl-wire pl-flow" />
    <SessionTile x={272} y={26} live={false} />
  </>;
}

export function RouteIllustration({ kind, harness, destination = harness, fill = 0, label }: { kind: IllustrationKind; harness: string; destination?: string; fill?: number; label: string }) {
  const body = {
    credits: <Credits harness={harness} destination={destination} />,
    local: <Local />,
    key: <Key harness={destination} />,
    handoff: <Handoff harness={harness} destination={destination} />,
    topup: <TopUp fill={fill} />,
    signin: <SignIn harness={harness} />,
    active: <Active harness={harness} fill={fill} />,
    wait: <Wait />,
    unavailable: <Unavailable harness={harness} />,
  }[kind];
  return <svg className="pl-illustration" viewBox="0 0 336 96" role="img" aria-label={label} data-illustration={kind}>{body}</svg>;
}
