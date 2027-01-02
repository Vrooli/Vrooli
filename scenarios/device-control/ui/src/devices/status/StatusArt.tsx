import { useId } from "react";
import type { ArtKey, Tone } from "./situation";
import "./status.css";

// Small, animated illustrations that make each device situation readable at a
// glance. They share one visual language with the connect-flow scenes: a soft
// field, a dark phone body, and one accent that carries the meaning. Motion is
// decorative and is disabled under prefers-reduced-motion (see status.css).

function Phone({ x = 78, y = 34, w = 44, h = 72, r = 11 }: { x?: number; y?: number; w?: number; h?: number; r?: number }) {
  return (
    <g>
      <rect className="sa-body" x={x} y={y} width={w} height={h} rx={r} />
      <rect className="sa-screen" x={x + 4} y={y + 5} width={w - 8} height={h - 10} rx={r - 5} />
      <circle className="sa-notch" cx={x + w / 2} cy={y + 8} r="1.7" />
    </g>
  );
}

function Wifi({ x = 100, y = 24, r = 0.82, muted = false }: { x?: number; y?: number; r?: number; muted?: boolean }) {
  return (
    <g transform={`translate(${x} ${y}) scale(${r})`} className={muted ? "sa-wifi sa-muted" : "sa-wifi"}>
      <path className="sa-arc sa-arc-1" d="M-26 -8a36 36 0 0 1 52 0" />
      <path className="sa-arc sa-arc-2" d="M-17 -1a23 23 0 0 1 34 0" />
      <path className="sa-arc sa-arc-3" d="M-8 6a11 11 0 0 1 16 0" />
      <circle className="sa-dot" cx="0" cy="12" r="2.4" />
    </g>
  );
}

export function StatusArt({ kind, tone }: { kind: ArtKey; tone: Tone }) {
  const id = useId().replace(/:/g, "");
  return (
    <div className="status-art" data-tone={tone} data-kind={kind} aria-hidden="true">
      <svg viewBox="0 0 200 120" fill="none">
        <defs>
          <linearGradient id={id + "edge"} x1="0" y1="0" x2="1" y2="1">
            <stop stopColor="#415b5c" />
            <stop offset=".6" stopColor="#15272b" />
            <stop offset="1" stopColor="#0c161a" />
          </linearGradient>
          <radialGradient id={id + "shade"}>
            <stop stopColor="#183137" stopOpacity=".26" />
            <stop offset="1" stopColor="#24322f" stopOpacity="0" />
          </radialGradient>
        </defs>
        <ellipse className="sa-shadow" cx="100" cy="110" rx="52" ry="7" fill={`url(#${id}shade)`} />

        {kind === "ready" && (
          <>
            <Wifi />
            <Phone />
            <path className="sa-check" d="M90 66l7 8 15-18" />
            <circle className="sa-ping" cx="100" cy="24" r="6" />
          </>
        )}

        {kind === "wirelessOff" && (
          <>
            <Wifi muted />
            <path className="sa-slash" d="M78 10l44 26" />
            <Phone />
            <path className="sa-cable" d="M100 106v2q0 6-8 6H72" />
            <rect className="sa-plug" x="62" y="106" width="10" height="12" rx="3" />
            <path className="sa-check" d="M90 66l7 8 15-18" />
          </>
        )}

        {kind === "phoneSetup" && (
          <>
            <Phone />
            <g className="sa-bubble">
              <rect className="sa-bubble-body" x="112" y="34" width="70" height="42" rx="12" />
              <path className="sa-bubble-tail" d="M124 74l-4 10 14-6z" />
              <rect className="sa-bubble-btn" x="122" y="56" width="34" height="12" rx="6" />
              <path className="sa-bubble-check" d="M130 62l4 4 7-8" />
              <rect className="sa-bubble-line" x="122" y="43" width="46" height="5" rx="2.5" />
            </g>
            <path className="sa-shield" d="M100 96l9 4v6c0 5-4 8-9 10-5-2-9-5-9-10v-6z" />
          </>
        )}

        {kind === "cable" && (
          <>
            <Phone x={86} />
            <rect className="sa-plug" x="46" y="62" width="18" height="16" rx="4" />
            <rect className="sa-plug-tip" x="62" y="66" width="8" height="8" rx="2" />
            <path className="sa-dashes" d="M72 70h12" />
            <path className="sa-arrow" d="M112 70h12" />
            <circle className="sa-ping" cx="130" cy="70" r="4" />
          </>
        )}

        {kind === "tools" && (
          <>
            <rect className="sa-window" x="46" y="30" width="108" height="66" rx="10" />
            <rect className="sa-titlebar" x="46" y="30" width="108" height="14" rx="10" />
            <circle className="sa-window-dot" cx="56" cy="37" r="2" />
            <circle className="sa-window-dot" cx="64" cy="37" r="2" />
            <circle className="sa-window-dot" cx="72" cy="37" r="2" />
            <path className="sa-caret" d="M58 56h10l-5 6z" />
            <rect className="sa-line" x="74" y="54" width="60" height="5" rx="2.5" />
            <rect className="sa-line sa-line-dim" x="58" y="68" width="48" height="5" rx="2.5" />
            <rect className="sa-line sa-line-dim" x="58" y="80" width="70" height="5" rx="2.5" />
          </>
        )}

        {kind === "replug" && (
          <>
            <Phone />
            <path className="sa-cable" d="M100 106v2q0 6-9 6H64" />
            <rect className="sa-plug" x="54" y="106" width="10" height="12" rx="3" />
            <g className="sa-spin" style={{ transformOrigin: "150px 60px" }}>
              <path className="sa-ring" d="M150 42a18 18 0 1 1-15 8" />
              <path className="sa-ring-head" d="M134 46l2 8 8-4" />
            </g>
          </>
        )}

        {kind === "reconnect" && (
          <>
            <Phone />
            <circle className="sa-search" cx="100" cy="60" r="34" />
            <circle className="sa-search-dot" cx="100" cy="60" r="5" />
            <path className="sa-slash" d="M126 88l12 12" />
          </>
        )}

        {kind === "offline" && (
          <>
            <Phone />
            <path className="sa-zzz" d="M118 34h16l-16 16h16" />
            <circle className="sa-sleep" cx="100" cy="60" r="30" />
          </>
        )}
      </svg>
    </div>
  );
}
