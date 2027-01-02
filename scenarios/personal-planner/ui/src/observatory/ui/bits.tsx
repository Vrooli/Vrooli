import type { CSSProperties, ReactNode } from "react";
import { Icon } from "./Icon";

/** Shared SVG paint servers: chart gradients, hatches and the bar glow. Mounted once by the shell. */
export function SvgDefs() {
  return (
    <svg width="0" height="0" style={{ position: "absolute" }} aria-hidden="true">
      <defs>
        <linearGradient id="ringgrad" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style={{ stopColor: "var(--primary-2)" }} /><stop offset="1" style={{ stopColor: "var(--primary)" }} /></linearGradient>
        <linearGradient id="pathgrad" x1="0" x2="1"><stop offset="0" style={{ stopColor: "var(--success)" }} /><stop offset=".6" style={{ stopColor: "var(--primary)" }} /><stop offset="1" style={{ stopColor: "var(--primary-2)" }} /></linearGradient>
        <linearGradient id="bargrad" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style={{ stopColor: "var(--primary-2)" }} /><stop offset=".55" style={{ stopColor: "var(--primary)" }} /><stop offset="1" style={{ stopColor: "var(--primary)", stopOpacity: 0.55 }} /></linearGradient>
        <linearGradient id="trendline" x1="0" x2="1"><stop offset="0" style={{ stopColor: "var(--accent)" }} /><stop offset="1" style={{ stopColor: "var(--primary)" }} /></linearGradient>
        <linearGradient id="trendfill" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style={{ stopColor: "var(--primary)", stopOpacity: 0.32 }} /><stop offset=".7" style={{ stopColor: "var(--accent)", stopOpacity: 0.08 }} /><stop offset="1" style={{ stopColor: "var(--accent)", stopOpacity: 0 }} /></linearGradient>
        <linearGradient id="fanfill" x1="0" x2="1"><stop offset="0" style={{ stopColor: "var(--primary)", stopOpacity: 0.05 }} /><stop offset="1" style={{ stopColor: "var(--primary)", stopOpacity: 0.28 }} /></linearGradient>
        <pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" style={{ fill: "var(--fg)" }} fillOpacity=".03" /><line x1="0" y1="0" x2="0" y2="6" style={{ stroke: "var(--fg)" }} strokeOpacity=".12" strokeWidth="2" /></pattern>
        <pattern id="overhatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="5" height="5" style={{ fill: "var(--warning)" }} fillOpacity=".35" /><line x1="0" y1="0" x2="0" y2="5" style={{ stroke: "var(--warning)" }} strokeWidth="2.4" /></pattern>
        <filter id="barglow" x="-50%" y="-20%" width="200%" height="140%"><feGaussianBlur in="SourceGraphic" stdDeviation="4" result="b" /><feColorMatrix in="b" type="matrix" values="1 0 0 0 0  0 1 0 0 0  0 0 1 0 0  0 0 0 .45 0" result="g" /><feMerge><feMergeNode in="g" /><feMergeNode in="SourceGraphic" /></feMerge></filter>
      </defs>
    </svg>
  );
}

const BURST_ANGLES = [0, 45, 90, 135, 180, 225, 270, 315];

/**
 * Animated round checkbox. `popping` plays the ring pop and the eight-spark
 * burst; the check stroke draws itself when the row is `is-done`.
 */
export function Chk({ label, popping, onToggle }: { label: string; popping?: boolean; onToggle: () => void }) {
  return (
    <button type="button" className={`chk${popping ? " chk-pop" : ""}`} aria-label={label} onClick={(e) => { e.stopPropagation(); onToggle(); }}>
      <span className="ring" />
      <span className="burst">{BURST_ANGLES.map((a) => <i key={a} style={{ ["--a" as string]: `${a}deg` }} />)}</span>
      <Icon name="check" />
    </button>
  );
}

/** Progress ring with a centred label. */
export function Ring({ progress, size, stroke = 5, children }: { progress: number; size: number; stroke?: number; children?: ReactNode }) {
  const r = size / 2 - stroke;
  const c = 2 * Math.PI * r;
  const p = Math.max(0, Math.min(1, progress));
  return (
    <>
      <svg viewBox={`0 0 ${size} ${size}`}>
        <circle className="trk" cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={stroke} />
        <circle className="val" cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={stroke} strokeLinecap="round" strokeDasharray={c.toFixed(1)} strokeDashoffset={(c * (1 - p)).toFixed(1)} />
      </svg>
      <div className="mid">{children}</div>
    </>
  );
}

export function Chip({ tone, children, style, className }: { tone?: "warn" | "ok" | "pri" | "fyi"; children: ReactNode; style?: CSSProperties; className?: string }) {
  return <span className={`chip${tone ? ` ${tone}` : ""}${className ? ` ${className}` : ""}`} style={style}>{children}</span>;
}

/** A coloured source dot inside a chip. `color` is a CSS colour value. */
export function SourceChip({ color, label }: { color: string; label: string }) {
  return (
    <span className="chip">
      <span className="dot" style={{ background: color, color }} />
      {label}
    </span>
  );
}

/** Toggle switch. */
export function Switch({ on, label, onChange, disabled }: { on: boolean; label: string; onChange: (on: boolean) => void; disabled?: boolean }) {
  return <button type="button" role="switch" aria-checked={on} className={`sw-tog${on ? " on" : ""}`} aria-label={label} disabled={disabled} onClick={() => onChange(!on)} />;
}

/** Small segmented choice (no sliding thumb). */
export function MiniSeg<V extends string>({ value, options, onChange, label }: { value: V; options: ReadonlyArray<readonly [V, string]>; onChange: (v: V) => void; label: string }) {
  return (
    <span className="mini-seg" role="radiogroup" aria-label={label}>
      {options.map(([v, text]) => (
        <button type="button" role="radio" aria-checked={value === v} key={v} className={value === v ? "on" : ""} onClick={() => onChange(v)}>{text}</button>
      ))}
    </span>
  );
}
