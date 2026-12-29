/** Original inline artwork for the living world: wildlife, visitors and the explorer. */

const STROKE = '#233356'
const STROKE_WIDTH = 3.4

export function FoxSprite() {
  return (
    <svg viewBox="0 0 88 84" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH} strokeLinejoin="round" strokeLinecap="round">
        <g className="pm-fox-tail">
          <path d="M31 57 Q10 64 6 35 Q18 43 29 39 L35 49 Z" fill="#ff8a3d" />
          <path d="M6 35 Q16 41 23 39 L20 49 Q13 47 11 51 Z" fill="#fff4d6" />
        </g>
        <rect x="31" y="58" width="10" height="17" rx="5" fill="#4a3552" />
        <rect x="52" y="59" width="10" height="16" rx="5" fill="#4a3552" />
        <path d="M27 59 Q25 38 46 36 Q63 40 63 60 Q45 69 27 59 Z" fill="#ff8a3d" />
        <path d="M41 53 Q48 46 58 50 L57 61 L45 60 Z" fill="#fff4d6" />
        <g className="pm-fox-head">
          <path d="M27 34 L23 10 Q35 10 43 20 Q51 18 57 20 L73 10 L69 35 Q73 48 49 51 Q25 48 21 38 Z" fill="#ff8a3d" />
          <path d="M28 16 L37 23 L28 26 Z" fill="#7a4350" />
          <path d="M65 23 L70 16 L69 27 Z" fill="#7a4350" />
          <path d="M24 38 Q35 32 49 39 Q63 32 71 37 Q63 49 48 48 Q31 47 24 38 Z" fill="#fff4dc" />
          <path d="M36 31 v5 M57 31 v5" fill="none" />
          <path d="M43 42 q4 4 8 0" fill="none" />
          <circle cx="48" cy="39" r="2.4" fill={STROKE} stroke="none" />
        </g>
      </g>
    </svg>
  )
}

export function BunnySprite() {
  return (
    <svg viewBox="0 0 64 66" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH - 0.4} strokeLinejoin="round" strokeLinecap="round">
        <ellipse cx="52" cy="48" rx="7" ry="6" fill="#fffaf0" />
        <g className="pm-bunny-ears">
          <ellipse cx="25" cy="12" rx="4.8" ry="13" transform="rotate(-10 25 12)" fill="#fffaf0" />
          <ellipse cx="38" cy="12" rx="4.8" ry="13" transform="rotate(10 38 12)" fill="#fffaf0" />
          <ellipse cx="25" cy="13" rx="2" ry="8" transform="rotate(-10 25 13)" fill="#ffb3c6" stroke="none" />
          <ellipse cx="38" cy="13" rx="2" ry="8" transform="rotate(10 38 13)" fill="#ffb3c6" stroke="none" />
        </g>
        <rect x="21" y="52" width="9" height="8" rx="4.5" fill="#fffaf0" />
        <rect x="34" y="52" width="9" height="8" rx="4.5" fill="#fffaf0" />
        <ellipse cx="31" cy="48" rx="16" ry="11" fill="#fffaf0" />
        <circle cx="31" cy="33" r="13.5" fill="#fffaf0" />
        <circle cx="26" cy="31" r="2" fill={STROKE} stroke="none" />
        <circle cx="36" cy="31" r="2" fill={STROKE} stroke="none" />
        <path d="M29 37 q2.5 2.5 5 0" fill="none" />
        <circle cx="23" cy="36" r="2.4" fill="#ffb3c6" stroke="none" opacity=".85" />
        <circle cx="39" cy="36" r="2.4" fill="#ffb3c6" stroke="none" opacity=".85" />
      </g>
    </svg>
  )
}

export function AlienSprite() {
  return (
    <svg viewBox="0 0 96 88" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH} strokeLinejoin="round" strokeLinecap="round">
        <g className="pm-alien-body">
          <path d="M35 29 L31 10" fill="none" />
          <circle cx="30" cy="8" r="4.5" fill="#ffe36b" />
          <path d="M61 29 L65 10" fill="none" />
          <circle cx="66" cy="8" r="4.5" fill="#ffe36b" />
          <path d="M24 56 Q22 29 48 29 Q74 29 72 56 Z" fill="#a98bff" />
          <ellipse cx="40" cy="43" rx="6" ry="8" fill="#211f48" stroke="none" />
          <ellipse cx="56" cy="43" rx="6" ry="8" fill="#211f48" stroke="none" />
          <circle cx="42" cy="40" r="2.2" fill="#c9fffb" stroke="none" />
          <circle cx="58" cy="40" r="2.2" fill="#c9fffb" stroke="none" />
          <path d="M43 52 q5 4 10 0" fill="none" />
        </g>
        <g className="pm-alien-saucer">
          <ellipse cx="48" cy="64" rx="38" ry="14" fill="#8a6ff0" />
          <path d="M14 64 Q48 80 82 64 Q76 74 48 77 Q20 74 14 64 Z" fill="#c3aaff" />
          <path d="M25 56 Q48 48 71 56" fill="none" stroke="#c9fffb" strokeWidth="2.4" />
          <circle cx="25" cy="68" r="3.2" fill="#ffe36b" stroke="none" />
          <circle cx="48" cy="72" r="3.2" fill="#ffe36b" stroke="none" />
          <circle cx="71" cy="68" r="3.2" fill="#ffe36b" stroke="none" />
        </g>
      </g>
    </svg>
  )
}

export function ExplorerSprite() {
  return (
    <svg viewBox="0 0 64 78" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH + 0.4} strokeLinejoin="round" strokeLinecap="round">
        <path d="M32 5 Q13 5 12 26 Q12 43 32 66 Q52 43 52 26 Q51 5 32 5 Z" fill="#ffcc56" />
        <circle cx="32" cy="27" r="15" fill="#fffdf4" />
        <path d="M24 26 q3 -4 6 0 M34 26 q3 -4 6 0" fill="none" />
        <path d="M27 34 q5 4 10 0" fill="none" />
        <path d="M18 20 Q32 13 46 20" fill="none" stroke="#e0a52e" />
        <circle cx="32" cy="66" r="5" fill="#fffdf4" />
      </g>
    </svg>
  )
}
