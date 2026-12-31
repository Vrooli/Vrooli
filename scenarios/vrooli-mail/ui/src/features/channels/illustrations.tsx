import type { CSSProperties } from "react";


/**
 * Animated, dependency-free SVG illustrations for the channel setup flow.
 *
 * Everything is inline SVG plus CSS keyframes from `channel-setup.css`. There
 * are no images, fonts or paid assets to fetch, so the flow renders identically
 * offline and in a screenshot.
 *
 * Accessibility: each illustration is decorative. The step's own title and
 * "why" line carry the meaning, so the SVGs are `aria-hidden` and never the
 * only source of information. The hero is the exception: it is the one picture
 * that explains the whole model, so it is exposed as an image with a label.
 *
 * Motion: every animated element's resting style is its final, visible state,
 * and the keyframes animate *from* an off-screen or transparent state. Under
 * `prefers-reduced-motion` the animation is switched off and the illustration
 * still reads correctly.
 */

/** Inline style carrying CSS custom properties (used for travel distances). */
function vars(value: Record<string, string>): CSSProperties {
  return value;
}

export type NodeKind = "phone" | "android" | "mac" | "computer" | "app";

const HERO_VIEW_WIDTH = 640;
const HERO_PAD = 16;
const HERO_GAP = 88;
const HERO_NODE_H = 88;
const HERO_NODE_Y = 40;
const HERO_RAIL_Y = HERO_NODE_Y + HERO_NODE_H / 2;

/**
 * Node geometry. Three nodes fill the frame; two nodes keep a fixed, readable
 * width and are centred, rather than stretching into two mostly-empty slabs.
 */
function heroLayout(count: number): { width: number; x: (index: number) => number } {
  const width = count >= 3 ? (HERO_VIEW_WIDTH - HERO_PAD * 2 - HERO_GAP * (count - 1)) / count : 200;
  const total = count * width + HERO_GAP * (count - 1);
  const start = Math.max(HERO_PAD, (HERO_VIEW_WIDTH - total) / 2);
  return { width, x: (index: number) => start + index * (width + HERO_GAP) };
}

/** Small device glyph drawn inside a hero node. */
function NodeGlyph({ kind, done }: { kind: NodeKind; done: boolean }) {
  const ink = done ? "var(--color-success-foreground)" : "var(--color-muted-foreground)";
  const surface = done
    ? "color-mix(in srgb, var(--color-success) 16%, var(--color-surface))"
    : "var(--color-surface-muted)";
  return (
    <g fill="none" stroke={ink} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      {kind === "phone" || kind === "android" ? (
        <>
          <rect x="-11" y="-16" width="22" height="32" rx="5" fill={surface} />
          <path d="M-4 12h8" />
          {kind === "android" ? <path d="M-7 -20v-4M7 -20v-4" /> : <path d="M-3 -12h6" />}
        </>
      ) : null}
      {kind === "mac" ? (
        <>
          <rect x="-16" y="-14" width="32" height="22" rx="3" fill={surface} />
          <path d="M-20 12h40" />
        </>
      ) : null}
      {kind === "computer" ? (
        <>
          <rect x="-17" y="-15" width="34" height="23" rx="3" fill={surface} />
          <path d="M-8 12h16M0 8v4" />
        </>
      ) : null}
      {kind === "app" ? (
        <>
          <rect x="-14" y="-14" width="28" height="28" rx="7" fill={surface} />
          <path d="M-7 -4h14M-7 2h9" />
          <circle cx="4" cy="8" r="1.6" fill={ink} stroke="none" />
        </>
      ) : null}
    </g>
  );
}

export interface SignalPathIllustrationProps {
  /** One label per hop node, already translated. */
  readonly nodes: readonly { kind: NodeKind; label: string }[];
  /** Whether each node's part of the path is confirmed. */
  readonly done: readonly boolean[];
  /** Accessible name for the whole picture. */
  readonly label: string;
  readonly testId?: string;
}

/**
 * The hero: the path a message takes from the phone into this app, lighting up
 * as the live status confirms each hop. This is the one picture that explains
 * the model, so the whole figure is exposed to assistive technology as an image
 * with a name.
 *
 * The node labels are HTML rather than SVG text on purpose: text inside a
 * `viewBox` scales with the drawing, so the same label is legible in a desktop
 * column and unreadable on a phone. Real text holds its size in both.
 */
export function SignalPathIllustration({ nodes, done, label, testId }: SignalPathIllustrationProps) {
  const { width: nodeWidth, x: nodeX } = heroLayout(nodes.length);
  const hops = nodes.slice(0, -1).map((_, index) => {
    const start = nodeX(index) + nodeWidth;
    return { start, length: HERO_GAP, active: done[index] === true };
  });
  return (
    <figure className="csp-hero__figure" role="img" aria-label={label} data-testid={testId}>
      <svg
        className="csp-illu csp-illu--hero csp-hero__svg"
        viewBox="0 0 640 150"
        aria-hidden="true"
        focusable="false"
        preserveAspectRatio="xMidYMid meet"
      >
        {hops.map((hop, index) => (
          <g key={index}>
            <line
              x1={hop.start}
              y1={HERO_RAIL_Y}
              x2={hop.start + hop.length}
              y2={HERO_RAIL_Y}
              stroke="var(--color-border)"
              strokeWidth="2"
              strokeLinecap="round"
            />
            {hop.active ? (
              <line
                x1={hop.start}
                y1={HERO_RAIL_Y}
                x2={hop.start + hop.length}
                y2={HERO_RAIL_Y}
                stroke="var(--color-primary)"
                strokeWidth="2"
                strokeLinecap="round"
              />
            ) : null}
            <circle
              cx={hop.start}
              cy={HERO_RAIL_Y}
              r="4.5"
              fill={hop.active ? "var(--color-primary)" : "var(--color-border)"}
              className={hop.active ? "csp-anim-travel" : undefined}
              style={hop.active ? vars({ "--csp-travel": `${hop.length - 8}px` }) : undefined}
            />
          </g>
        ))}
        {nodes.map((node, index) => {
          const x = nodeX(index);
          const isDone = done[index] === true;
          const isCurrent = !isDone && done.slice(0, index).every(Boolean);
          return (
            <g key={`${node.kind}-${index}`} transform={`translate(${x}, ${HERO_NODE_Y})`}>
              <rect
                width={nodeWidth}
                height={HERO_NODE_H}
                rx="12"
                fill={
                  isDone
                    ? "color-mix(in srgb, var(--color-success) 9%, var(--color-surface))"
                    : "var(--color-surface)"
                }
                stroke={
                  isDone
                    ? "var(--color-success)"
                    : isCurrent
                      ? "var(--color-primary)"
                      : "var(--color-border)"
                }
                strokeWidth="2"
              />
              {isCurrent ? (
                <rect
                  width={nodeWidth}
                  height={HERO_NODE_H}
                  rx="12"
                  fill="none"
                  stroke="var(--color-primary)"
                  strokeWidth="2"
                  className="csp-anim-ring"
                />
              ) : null}
              <g transform={`translate(${nodeWidth / 2}, ${HERO_NODE_H / 2 - 8})`}>
                <NodeGlyph kind={node.kind} done={isDone} />
              </g>
              {isDone ? (
                <g transform={`translate(${nodeWidth - 24}, 14)`}>
                  <circle cx="0" cy="0" r="9" fill="var(--color-success)" />
                  <path
                    d="M-4 0l3 3l5 -6"
                    fill="none"
                    stroke="var(--color-primary-foreground)"
                    strokeWidth="2.4"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </g>
              ) : null}
            </g>
          );
        })}
      </svg>
      <ol
        className="csp-hero__nodes"
        style={vars({ "--csp-node-count": String(nodes.length) })}
        aria-hidden="true"
      >
        {nodes.map((node, index) => (
          <li
            key={`${node.kind}-${index}-label`}
            className={`csp-hero__node${done[index] === true ? " csp-hero__node--done" : ""}`}
          >
            {node.label}
          </li>
        ))}
      </ol>
    </figure>
  );
}

/* ── Per-step illustrations ───────────────────────────────────────────── */

const STEP_SVG_PROPS = {
  className: "csp-illu",
  viewBox: "0 0 120 96",
  "aria-hidden": true,
  focusable: false,
} as const;

/** Step 1 — sign in to Messages on the Mac; a message lands on the screen. */
export function MacSignedInIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="10"
        y="20"
        width="70"
        height="46"
        rx="5"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <path d="M4 70h82" stroke="var(--color-border)" strokeWidth="4" strokeLinecap="round" />
      <path d="M20 34h28M20 44h18" stroke="var(--color-border-strong)" strokeWidth="3" strokeLinecap="round" />
      <g className="csp-anim-pop csp-delay-2">
        <rect x="60" y="30" width="50" height="32" rx="9" fill="var(--color-primary)" />
        <path d="M72 62l0 9 11-9z" fill="var(--color-primary)" />
        <path
          d="M74 46l5 5 11-12"
          fill="none"
          stroke="var(--color-primary-foreground)"
          strokeWidth="3.4"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </g>
    </svg>
  );
}

/** Step 2 — grant Full Disk Access; the lock over the message store opens. */
export function FullDiskAccessIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <g fill="none" stroke="var(--color-border-strong)" strokeWidth="2">
        <ellipse cx="40" cy="26" rx="22" ry="8" fill="var(--color-surface)" />
        <path d="M18 26v40M62 26v40" />
        <ellipse cx="40" cy="46" rx="22" ry="8" />
        <ellipse cx="40" cy="66" rx="22" ry="8" />
      </g>
      <g className="csp-anim-sweep">
        <rect x="18" y="40" width="44" height="4" rx="2" fill="var(--color-primary)" />
      </g>
      <g className="csp-anim-pop csp-delay-2">
        <path
          d="M88 30V24a10 10 0 0 1 20 0v6"
          fill="none"
          stroke="var(--color-success)"
          strokeWidth="3"
          strokeLinecap="round"
        />
        <rect x="80" y="30" width="36" height="32" rx="7" fill="var(--color-success)" />
        <circle cx="98" cy="44" r="4" fill="var(--color-primary-foreground)" />
        <path d="M98 47v7" stroke="var(--color-primary-foreground)" strokeWidth="3" strokeLinecap="round" />
      </g>
    </svg>
  );
}

/** Step 3 — Text Message Forwarding; the toggle turns on and the signal leaves. */
export function ForwardingIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="12"
        y="12"
        width="44"
        height="72"
        rx="9"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <rect x="19" y="22" width="30" height="38" rx="4" fill="var(--color-surface-muted)" />
      <rect x="22" y="66" width="24" height="12" rx="6" fill="var(--color-success)" />
      <circle cx="40" cy="72" r="5" fill="var(--color-primary-foreground)" className="csp-anim-knob" style={vars({ "--csp-knob": "14px" })} />
      <g fill="none" stroke="var(--color-primary)" strokeWidth="2.6" strokeLinecap="round">
        <path d="M62 44h6" className="csp-anim-ring" />
        <path d="M66 34a16 16 0 0 1 0 20" className="csp-anim-ring csp-delay-2" />
        <path d="M72 28a24 24 0 0 1 0 32" className="csp-anim-ring csp-delay-4" />
      </g>
      <rect
        x="86"
        y="34"
        width="28"
        height="20"
        rx="3"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <path d="M82 58h36" stroke="var(--color-border)" strokeWidth="4" strokeLinecap="round" />
    </svg>
  );
}

const CODE_TILE_X = [8, 16.6, 25.2, 35.2, 43.8, 52.4];
const CODE_DIGITS = ["8", "4", "7", "2", "9", "1"];

/**
 * Step 4 — the pairing code. Drawn on the Mac (left) and typed on the iPhone
 * (right), which is the part people get backwards. The digits appear in the
 * 3 + 3 grouping the code is read in.
 */
export function ForwardingCodeIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="2"
        y="24"
        width="66"
        height="40"
        rx="5"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <path d="M-2 68h74" stroke="var(--color-border)" strokeWidth="4" strokeLinecap="round" />
      {CODE_DIGITS.map((digit, index) => (
        <g key={`${digit}-${index}`}>
          <rect
            x={CODE_TILE_X[index]}
            y="38"
            width="7"
            height="14"
            rx="2"
            fill="var(--color-surface-muted)"
            className={`csp-anim-pop csp-delay-${index + 1}`}
          />
          <text
            className={`csp-code-digit csp-anim-rise csp-delay-${index + 1}`}
            x={(CODE_TILE_X[index] ?? 0) + 3.5}
            y="49"
            textAnchor="middle"
          >
            {digit}
          </text>
        </g>
      ))}
      <path
        d="M72 46h12"
        stroke="var(--color-primary)"
        strokeWidth="2.6"
        strokeLinecap="round"
        className="csp-anim-slide csp-delay-4"
      />
      <path
        d="M80 41l6 5-6 5"
        fill="none"
        stroke="var(--color-primary)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeLinejoin="round"
        className="csp-anim-slide csp-delay-4"
      />
      <rect
        x="90"
        y="16"
        width="28"
        height="64"
        rx="7"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <g fill="var(--color-surface-muted)">
        <rect x="96" y="52" width="16" height="5" rx="2.5" />
        <rect x="96" y="60" width="16" height="5" rx="2.5" />
        <rect x="96" y="68" width="16" height="5" rx="2.5" />
      </g>
      <g className="csp-anim-ring csp-delay-5">
        <circle cx="104" cy="40" r="6" fill="var(--color-primary)" />
      </g>
    </svg>
  );
}

/** Step 5 — a real message arrives, with its code, and is read. */
export function CodeReceivedIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <g className="csp-anim-slide">
        <rect x="10" y="30" width="72" height="34" rx="10" fill="var(--color-primary)" />
        <path d="M24 64v10l12-10z" fill="var(--color-primary)" />
        <text className="csp-bubble-text" x="46" y="52" textAnchor="middle">
          847 291
        </text>
      </g>
      <g className="csp-anim-pop csp-delay-3">
        <circle cx="92" cy="30" r="15" fill="var(--color-success)" />
        <path
          d="M85 30l5 5 10-11"
          fill="none"
          stroke="var(--color-primary-foreground)"
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </g>
    </svg>
  );
}

/** iOS-only step 1 — one automation watching for new texts. */
export function ShortcutsAutomationIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="12"
        y="18"
        width="96"
        height="60"
        rx="13"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <circle cx="38" cy="48" r="10" fill="var(--color-primary)" />
      <path
        d="M31 48l5 5 10-11"
        fill="none"
        stroke="var(--color-primary-foreground)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path d="M50 48h26" stroke="var(--color-border-strong)" strokeWidth="2" strokeDasharray="4 4" />
      <circle
        cx="50"
        cy="48"
        r="4"
        fill="var(--color-primary)"
        className="csp-anim-travel"
        style={vars({ "--csp-travel": "22px" })}
      />
      <circle cx="84" cy="48" r="10" fill="var(--color-surface-muted)" stroke="var(--color-border-strong)" strokeWidth="2" />
      <path d="M80 48h8M84 44v8" stroke="var(--color-border-strong)" strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}

/** iOS-only step 2 — the automation posts each new text to the address. */
export function ShortcutsWebhookIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="10"
        y="26"
        width="34"
        height="52"
        rx="7"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <rect x="16" y="36" width="22" height="26" rx="3" fill="var(--color-surface-muted)" />
      <path
        d="M50 46h18"
        stroke="var(--color-primary)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeDasharray="6 5"
      />
      <circle
        cx="50"
        cy="46"
        r="4"
        fill="var(--color-primary)"
        className="csp-anim-travel"
        style={vars({ "--csp-travel": "16px" })}
      />
      <path
        d="M62 40l6 6-6 6"
        fill="none"
        stroke="var(--color-primary)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <g fill="var(--color-surface)" stroke="var(--color-border-strong)" strokeWidth="2">
        <rect x="76" y="26" width="34" height="22" rx="4" />
        <rect x="76" y="54" width="34" height="22" rx="4" />
      </g>
      <g fill="var(--color-success)">
        <circle cx="84" cy="37" r="3" />
        <circle cx="84" cy="65" r="3" />
      </g>
      <path d="M92 37h12M92 65h12" stroke="var(--color-border)" strokeWidth="3" strokeLinecap="round" />
    </svg>
  );
}

/** Android step 1 — pair the phone with this computer. */
export function KdeConnectPairIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="8"
        y="24"
        width="34"
        height="52"
        rx="7"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <path d="M20 66h10" stroke="var(--color-border-strong)" strokeWidth="2.6" strokeLinecap="round" />
      <rect
        x="78"
        y="26"
        width="36"
        height="26"
        rx="4"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <path d="M70 60h52" stroke="var(--color-border)" strokeWidth="4" strokeLinecap="round" />
      <g className="csp-anim-pop csp-delay-1">
        <path
          d="M46 42a10 10 0 0 1 0 12M52 36a18 18 0 0 1 0 24"
          fill="none"
          stroke="var(--color-primary)"
          strokeWidth="2.6"
          strokeLinecap="round"
        />
        <path
          d="M74 42a10 10 0 0 0 0 12M68 36a18 18 0 0 0 0 24"
          fill="none"
          stroke="var(--color-primary)"
          strokeWidth="2.6"
          strokeLinecap="round"
        />
      </g>
      <g className="csp-anim-pop csp-delay-3">
        <circle cx="60" cy="48" r="7" fill="var(--color-success)" />
        <path
          d="M56 48l3 3 6-6"
          fill="none"
          stroke="var(--color-primary-foreground)"
          strokeWidth="2.4"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </g>
    </svg>
  );
}

/** Android step 2 — allow the paired device to read messages. */
export function SmsAccessIllustration() {
  return (
    <svg {...STEP_SVG_PROPS}>
      <rect
        x="16"
        y="14"
        width="88"
        height="68"
        rx="10"
        fill="var(--color-surface)"
        stroke="var(--color-border-strong)"
        strokeWidth="2"
      />
      <rect x="28" y="28" width="52" height="5" rx="2.5" fill="var(--color-border)" className="csp-anim-rise" />
      <rect x="28" y="42" width="38" height="5" rx="2.5" fill="var(--color-border)" className="csp-anim-rise csp-delay-2" />
      <rect x="28" y="62" width="44" height="12" rx="6" fill="var(--color-success)" />
      <circle
        cx="60"
        cy="68"
        r="5"
        fill="var(--color-primary-foreground)"
        className="csp-anim-knob"
        style={vars({ "--csp-knob": "12px" })}
      />
      <rect x="86" y="24" width="10" height="34" rx="3" fill="var(--color-surface-muted)" className="csp-anim-rise csp-delay-3" />
    </svg>
  );
}
