/** Original inline artwork for creatures that visit the water around islands. */

const STROKE = '#233356'
const STROKE_WIDTH = 2.6

export function FishSprite() {
  return (
    <svg viewBox="0 0 48 28" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH} strokeLinejoin="round" strokeLinecap="round">
        <path d="M8 14 Q17 5 29 12 Q34 14 38 14 Q34 16 29 18 Q17 24 8 14 Z" fill="#ff9a62" />
        <path d="M8 14 Q4 9 2 8 Q4 12 4 14 Q4 16 2 20 Q4 19 8 14 Z" fill="#ffbf86" />
        <path d="M18 9 Q23 4 27 9" fill="#ffbf86" />
        <circle cx="32" cy="12" r="1.6" fill={STROKE} stroke="none" />
        <path d="M36 12 q2 2 0 4" fill="none" />
      </g>
    </svg>
  )
}

export function DolphinSprite() {
  return (
    <svg viewBox="0 0 76 50" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH} strokeLinejoin="round" strokeLinecap="round">
        <path d="M8 29 Q18 24 25 14 Q34 2 58 8 Q49 15 48 21 Q63 25 68 39 Q51 33 37 39 Q22 44 8 29 Z" fill="#7db7e8" />
        <path d="M25 14 Q29 6 36 5 Q32 10 31 16 Z" fill="#a9d2f3" />
        <path d="M37 39 Q42 45 51 44 Q45 38 41 35 Z" fill="#5f9fd4" />
        <path d="M18 31 Q28 28 37 33 Q29 38 18 31 Z" fill="#e5f4ff" />
        <circle cx="53" cy="14" r="1.8" fill={STROKE} stroke="none" />
        <path d="M58 16 q4 2 2 5" fill="none" />
        <path d="M2 38 Q15 30 28 36" fill="none" opacity=".65" />
      </g>
    </svg>
  )
}

export function WhaleSprite() {
  return (
    <svg viewBox="0 0 124 68" aria-hidden="true" focusable="false">
      <g stroke={STROKE} strokeWidth={STROKE_WIDTH} strokeLinejoin="round" strokeLinecap="round">
        <path d="M14 38 Q20 17 55 15 Q92 14 107 34 Q113 43 112 50 Q85 61 52 55 Q24 51 14 38 Z" fill="#6d8fc9" />
        <path d="M18 39 Q34 49 58 51 Q40 59 19 55 Q10 50 8 42 Q14 44 18 39 Z" fill="#93b2e1" />
        <path d="M50 54 Q58 64 72 63 Q64 55 60 51 Z" fill="#5578b2" />
        <path d="M35 43 Q62 43 88 36 Q70 52 38 51 Z" fill="#d7e7fb" />
        <path d="M22 45 Q67 68 106 49" fill="none" opacity=".55" />
        <circle cx="93" cy="34" r="2.1" fill={STROKE} stroke="none" />
        <path d="M99 38 q4 2 2 5" fill="none" />
        <path d="M24 16 Q20 9 26 4 M24 16 Q31 10 36 14 M25 15 Q28 7 33 6" fill="none" opacity=".7" />
      </g>
    </svg>
  )
}
