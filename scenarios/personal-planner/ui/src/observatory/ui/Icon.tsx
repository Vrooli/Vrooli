import type { ReactNode } from "react";

/**
 * The Observatory icon set, drawn on a 24×24 grid. Outline icons share one
 * stroke style; a few are filled glyphs. Shapes are copied from the approved
 * proposal (v4 `01-core.js`) so the product matches it exactly.
 */
type IconDef = { body: ReactNode; strokeWidth?: number; filled?: boolean };

const ICONS = {
  today: { body: <><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" /></> },
  inbox: { body: <><path d="M3 13l3-8h12l3 8v6H3z" /><path d="M3 13h5l1.5 2.5h5L16 13h5" /></> },
  cal: { body: <><rect x="3" y="5" width="18" height="16" rx="2.5" /><path d="M3 10h18M8 3v4M16 3v4" /></> },
  goals: { body: <><circle cx="12" cy="12" r="9" /><circle cx="12" cy="12" r="5" /><circle cx="12" cy="12" r="1.3" fill="currentColor" /></> },
  review: { body: <><path d="M4 19V5M4 19h16" /><path d="M8 15l3-4 3 2 5-6" /></> },
  settings: { body: <><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z" /></> },
  plus: { body: <path d="M12 5v14M5 12h14" />, strokeWidth: 2 },
  play: { body: <path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.2-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z" />, filled: true },
  pause: { body: <><rect x="6" y="5" width="4" height="14" rx="1.2" /><rect x="14" y="5" width="4" height="14" rx="1.2" /></>, filled: true },
  check: { body: <path d="M5 12.5l4.5 4.5L19 7.5" />, strokeWidth: 3 },
  expand: { body: <path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" /> },
  x: { body: <path d="M6 6l12 12M18 6L6 18" />, strokeWidth: 2 },
  search: { body: <><circle cx="11" cy="11" r="7" /><path d="M20 20l-4-4" /></> },
  sun: { body: <><circle cx="12" cy="12" r="4" /><path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M5.6 18.4L7 17M17 7l1.4-1.4" /></> },
  sunmoon: { body: <><path d="M3 17h18" /><path d="M7 17a5 5 0 0 1 10 0" /><path d="M12 6v2M5.6 9.6l1.4 1.4M18.4 9.6 17 11M12 21v-1" /></> },
  pin: { body: <><path d="M12 21s-6.5-5.6-6.5-11a6.5 6.5 0 0 1 13 0c0 5.4-6.5 11-6.5 11z" /><circle cx="12" cy="10" r="2.3" /></> },
  flag: { body: <><path d="M5 21V4" /><path d="M5 4h11l-2 4 2 4H5" /></> },
  moon: { body: <path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z" /> },
  user: { body: <><circle cx="12" cy="8" r="4" /><path d="M4 21c1.5-4 5-5.5 8-5.5s6.5 1.5 8 5.5" /></> },
  chev: { body: <path d="M9 6l6 6-6 6" />, strokeWidth: 2 },
  chevl: { body: <path d="M15 6l-6 6 6 6" />, strokeWidth: 2 },
  clock: { body: <><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></> },
  timer: { body: <><circle cx="12" cy="13" r="8" /><path d="M12 9v4l2.5 1.5M9 2h6" /></> },
  day: { body: <><rect x="4" y="3" width="16" height="18" rx="2.5" /><path d="M4 8h16M9 12h6M9 16h4" /></> },
  week: { body: <><rect x="3" y="4" width="18" height="16" rx="2.5" /><path d="M3 9h18M8.5 9v11M13 9v11M17.5 9v11" /></> },
  month: { body: <><rect x="3" y="4" width="18" height="16" rx="2.5" /><path d="M3 9h18M3 13.5h18M3 17h18M9 9v11M15 9v11" /></> },
  filter: { body: <path d="M4 5h16l-6.5 8v5.5l-3 1.5v-7z" /> },
  layers: { body: <><path d="M12 3l9 5-9 5-9-5z" /><path d="M3 13l9 5 9-5" /></> },
  sliders: { body: <><path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0" /><circle cx="16" cy="6" r="2" /><circle cx="10" cy="12" r="2" /><circle cx="18" cy="18" r="2" /></> },
  eye: { body: <><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></> },
  cpu: { body: <><rect x="6" y="6" width="12" height="12" rx="2" /><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4" /></> },
  bell: { body: <><path d="M6 9a6 6 0 1 1 12 0c0 5 2 6 2 6H4s2-1 2-6" /><path d="M10 19a2 2 0 0 0 4 0" /></> },
  hand: { body: <path d="M8 13V5.5a1.5 1.5 0 0 1 3 0V12M11 11V4a1.5 1.5 0 0 1 3 0v7M14 11V5.5a1.5 1.5 0 0 1 3 0V14c0 4-2.5 7-6.5 7S5 18.5 4 16l-1.6-3.4a1.4 1.4 0 0 1 2.4-1.4L8 15" /> },
  tag: { body: <><path d="M3 12V4a1 1 0 0 1 1-1h8l9 9-9 9z" /><circle cx="7.5" cy="7.5" r="1.3" /></> },
  star: { body: <path d="M12 2.8l2.7 6 6.5.6-4.9 4.3 1.5 6.4L12 16.8 6.2 20.1l1.5-6.4L2.8 9.4l6.5-.6z" />, filled: true },
  sched: { body: <><rect x="3" y="5" width="18" height="16" rx="2.5" /><path d="M3 10h18M8 3v4M16 3v4M12 13v5M9.5 15.5h5" /></> },
  later: { body: <><path d="M3 12a9 9 0 1 0 3-6.7L3 8" /><path d="M3 3v5h5M12 7v5l3 2" /></> },
  trash: { body: <path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" /> },
  arrowr: { body: <path d="M5 12h14M13 6l6 6-6 6" /> },
  link: { body: <><path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 1 0-5.7-5.7l-1 1" /><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 1 0 5.7 5.7l1-1" /></> },
  note: { body: <><path d="M5 4h10l4 4v12H5z" /><path d="M14 4v5h5M8 13h8M8 17h5" /></> },
  spark: { body: <path d="M12 3v4M12 17v4M3 12h4M17 12h4M6 6l2.5 2.5M15.5 15.5L18 18M6 18l2.5-2.5M15.5 8.5L18 6" /> },
  more: { body: <><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></>, filled: true },
  calm: { body: <path d="M3 12c3-4 6-4 9 0s6 4 9 0" /> },
  undo: { body: <><path d="M9 14L4 9l5-5" /><path d="M4 9h10a6 6 0 0 1 0 12h-3" /></> },
  save: { body: <><path d="M5 4h11l3 3v13H5z" /><path d="M8 4v5h7V4M8 20v-6h8v6" /></> },
  repeat: { body: <><path d="M17 2l4 4-4 4" /><path d="M3 11V9a3 3 0 0 1 3-3h15M7 22l-4-4 4-4" /><path d="M21 13v2a3 3 0 0 1-3 3H3" /></> },
  where: { body: <path d="M4 4h16v6H4zM4 14h10v6H4z" /> },
  hourglass: { body: <path d="M6 3h12M6 21h12M7 3c0 5 10 5 10 9s-10 4-10 9M17 3c0 5-10 5-10 9" /> },
} satisfies Record<string, IconDef>;

export type IconName = keyof typeof ICONS;

export function Icon({ name, size, className, style }: { name: IconName; size?: number; className?: string; style?: React.CSSProperties }) {
  const def: IconDef = ICONS[name];
  const shape = def.filled
    ? { fill: "currentColor" }
    : { fill: "none", stroke: "currentColor", strokeWidth: def.strokeWidth ?? 1.7, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} className={className} style={style} aria-hidden="true" focusable="false" {...shape}>
      {def.body}
    </svg>
  );
}
