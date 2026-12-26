import type { IsoDate } from "./time";

/**
 * Review's view models and the hand-drawn chart geometry (v4 08-review.js),
 * as pure functions. Figures come from the review engine; nothing here
 * decides what counts, it only places marks.
 */

/* ------------------------------------------------------------ week chart */

export type WeekDay = { date: IsoDate; planned: number; focus: number; logged: number; today: boolean };

export type WeekBar = {
  day: WeekDay;
  date: IsoDate;
  today: boolean;
  cx: number;
  /** Slot hit area. */
  hit: { x: number; y: number; w: number; h: number };
  planned: { x: number; y: number; w: number; h: number };
  done: { x: number; y: number; w: number; h: number };
  /** The line between focus (below) and logged time (above). */
  focusMark: number;
  over: { x: number; y: number; w: number; h: number } | null;
  labelY: number;
  doneMinutes: number;
};

export type WeekChart = {
  w: number;
  h: number;
  left: number;
  axisY: number;
  grid: { minutes: number; y: number }[];
  bars: WeekBar[];
  /** The average line; null with no days. */
  avg: { minutes: number; y: number } | null;
};

const WEEK_DIMS = { desktop: { w: 640, h: 250, left: 40 }, phone: { w: 380, h: 240, left: 34 } } as const;
const BOTTOM = 34;
const TOP = 22;
/** v4's scale: 0–8 h in four steps; taller weeks get coarser whole-hour steps. */
const GRID_STEPS = 4;
const MIN_GRID_STEP = 120;

/** The Y-axis step in minutes: a whole hour count, at least two hours. */
export function gridStep(maxMinutes: number): number {
  return Math.max(MIN_GRID_STEP, Math.ceil(maxMinutes / GRID_STEPS / 60) * 60);
}

export function weekChart(days: readonly WeekDay[], device: "desktop" | "phone", averageMinutes: number | null): WeekChart {
  const { w, h, left } = WEEK_DIMS[device];
  const peak = Math.max(0, ...days.map((d) => Math.max(d.planned, d.focus + d.logged)));
  const step = gridStep(peak);
  const max = step * GRID_STEPS;
  const y = (v: number) => TOP + (1 - v / max) * (h - BOTTOM - TOP);
  const n = Math.max(1, days.length);
  const slot = (w - left - 10) / n;
  const bw = Math.min(54, slot * 0.5);
  const base = y(0);
  const bars = days.map((d, i): WeekBar => {
    const cx = left + slot * i + slot / 2;
    const x = cx - bw / 2;
    const done = d.focus + d.logged;
    const inPlan = Math.min(done, d.planned);
    const over = Math.max(0, done - d.planned);
    return {
      day: d, date: d.date, today: d.today, cx, doneMinutes: done,
      hit: { x: left + slot * i + 4, y: TOP - 10, w: slot - 8, h: h - BOTTOM - TOP + 10 },
      planned: { x: x - 6, y: y(d.planned), w: bw + 12, h: base - y(d.planned) },
      done: { x, y: y(inPlan), w: bw, h: base - y(inPlan) },
      focusMark: y(d.focus),
      over: over ? { x, y: y(done), w: bw, h: y(d.planned) - y(done) + 6 } : null,
      labelY: y(Math.max(done, d.planned)) - 9,
    };
  });
  return {
    w, h, left, axisY: h - 12,
    grid: Array.from({ length: GRID_STEPS + 1 }, (_, i) => ({ minutes: i * step, y: y(i * step) })),
    bars,
    avg: averageMinutes === null || !days.length ? null : { minutes: averageMinutes, y: y(averageMinutes) },
  };
}

/** One line about the week: which days ran over and which fell short. */
export type WeekStory = { over: { date: IsoDate; minutes: number }[]; short: IsoDate[] };
/** A finished day below this share of its plan "fell short". */
const SHORT_SHARE = 0.6;

export function weekStory(days: readonly WeekDay[]): WeekStory {
  const past = days.filter((d) => !d.today);
  return {
    over: days.filter((d) => d.focus + d.logged > d.planned).map((d) => ({ date: d.date, minutes: d.focus + d.logged - d.planned })),
    short: past.filter((d) => d.planned > 0 && d.focus + d.logged < d.planned * SHORT_SHARE).map((d) => d.date),
  };
}

/* ----------------------------------------------------------------- donut */

export type DonutPart = { key: string; minutes: number; color: string };
export type DonutArc = DonutPart & { dash: string; offset: number };

const DONUT_R = 62;
/** Gap between arcs, in stroke length. */
const DONUT_GAP = 3;
export const DONUT = { size: 160, r: DONUT_R, stroke: 16 } as const;

export function donutArcs(parts: readonly DonutPart[]): { arcs: DonutArc[]; total: number } {
  const total = parts.reduce((a, p) => a + p.minutes, 0);
  const c = 2 * Math.PI * DONUT_R;
  let acc = 0;
  const arcs = total > 0 ? parts.filter((p) => p.minutes > 0).map((p) => {
    const len = (p.minutes / total) * c;
    const arc = { ...p, dash: `${Math.max(0, len - DONUT_GAP)} ${c}`, offset: -acc };
    acc += len;
    return arc;
  }) : [];
  return { arcs, total };
}

/* ----------------------------------------------------------------- swarm */

export type Ratio = { id: string; title: string; ratio: number };
export type KindRow = { kind: string; count: number; median: number; lower: number; upper: number; ratios: Ratio[] };

export type SwarmDot = { id: string; title: string; ratio: number; cx: number; cy: number; tone: "over" | "under" | "close"; delay: number };
export type SwarmRow = { kind: string; count: number; cy: number; iqr: { x: number; w: number }; median: { x: number; value: number }; dots: SwarmDot[] };
export type Swarm = { w: number; h: number; zone: { x: number; w: number }; ideal: number; ticks: { value: number; x: number }[]; rows: SwarmRow[] };

const SWARM = { w: 620, rowH: 62, left: 96, right: 14 } as const;
/** Log scale from 0.5× to 2×. */
const SWARM_TICKS = [0.5, 0.75, 1, 1.5, 2] as const;
const DOT_GAP = 9;
const DOT_STEP = 6.5;
const DOT_TRIES = 12;
/** Entrance stagger between dots (v4). */
const DOT_DELAY_MS = 18;

const clampRatio = (v: number) => Math.min(2, Math.max(0.5, v));

/** Beeswarm placement: each dot moves up/down alternately until it clears its neighbours. */
export function swarm(rows: readonly KindRow[], tolerance: number): Swarm {
  const { w, rowH, left, right } = SWARM;
  const h = rows.length * rowH + 30;
  const lx = (v: number) => left + ((Math.log2(clampRatio(v)) + 1) / 2) * (w - left - right);
  let order = 0;
  return {
    w, h,
    zone: { x: lx(1 - tolerance), w: lx(1 + tolerance) - lx(1 - tolerance) },
    ideal: lx(1),
    ticks: SWARM_TICKS.map((value) => ({ value, x: lx(value) })),
    rows: rows.map((row, r) => {
      const cy = r * rowH + rowH / 2;
      const placed: [number, number][] = [];
      const dots = row.ratios.map((d): SwarmDot => {
        const x = lx(d.ratio);
        let yy = cy;
        for (let j = 0; j < DOT_TRIES && placed.some(([px, py]) => Math.hypot(px - x, py - yy) < DOT_GAP);) {
          j += 1;
          yy = cy + (j % 2 ? 1 : -1) * Math.ceil(j / 2) * DOT_STEP;
        }
        placed.push([x, yy]);
        const tone = d.ratio > 1 + tolerance ? "over" : d.ratio < 1 - tolerance ? "under" : "close";
        return { id: d.id, title: d.title, ratio: d.ratio, cx: x, cy: yy, tone, delay: order++ * DOT_DELAY_MS };
      });
      return {
        kind: row.kind, count: row.count, cy,
        iqr: { x: lx(row.lower), w: lx(row.upper) - lx(row.lower) },
        median: { x: lx(row.median), value: row.median },
        dots,
      };
    }),
  };
}

/* ----------------------------------------------------------------- trend */

export type TrendPoint = { week: IsoDate; pct: number };
export type Trend = {
  w: number;
  h: number;
  line: string;
  area: string;
  grid: { pct: number; y: number }[];
  points: { week: IsoDate; pct: number; x: number; y: number; label: boolean }[];
  top: number;
  bottom: number;
};

const TREND = { w: 300, h: 150, left: 8, right: 12, top: 14, bottom: 24 } as const;
/** v4's band is 40–90%; weeks outside it widen it in tens. */
const TREND_LO = 40;
const TREND_HI = 90;

export function trend(points: readonly TrendPoint[]): Trend {
  const { w, h, left, right, top, bottom } = TREND;
  const lo = Math.min(TREND_LO, ...points.map((p) => Math.floor(p.pct / 10) * 10));
  const hi = Math.max(TREND_HI, ...points.map((p) => Math.ceil(p.pct / 10) * 10));
  const n = points.length;
  const x = (i: number) => (n > 1 ? left + (i * (w - left - right)) / (n - 1) : (left + w - right) / 2);
  const y = (v: number) => top + (1 - (v - lo) / (hi - lo)) * (h - top - bottom);
  const line = points.map((p, i) => {
    const previous = points[i - 1];
    if (!previous) return `M${x(0)} ${y(p.pct)}`;
    const px = x(i - 1);
    const py = y(previous.pct);
    const cx = (px + x(i)) / 2;
    return `C${cx} ${py} ${cx} ${y(p.pct)} ${x(i)} ${y(p.pct)}`;
  }).join(" ");
  const grid: { pct: number; y: number }[] = [];
  for (let v = lo + 10; v <= hi; v += 20) grid.push({ pct: v, y: y(v) });
  return {
    w, h, line,
    area: n ? `${line} L${x(n - 1)} ${h - bottom} L${x(0)} ${h - bottom}Z` : "",
    grid,
    points: points.map((p, i) => ({ week: p.week, pct: p.pct, x: x(i), y: y(p.pct), label: i % 2 === 0 })),
    top, bottom: h - bottom,
  };
}

/* ------------------------------------------------------------- next week */

export type CapacityDay = { date: IsoDate; dayOff: boolean; hours: number; busy: number; buffer: number; toPlan: number; planned: number };
export type NextWeek = { first: IsoDate | null; last: IsoDate | null; contiguous: boolean; days: IsoDate[]; hours: number; busy: number; buffer: number; toPlan: number; planned: number };

/** Adds up the capacity engine's per-day figures over the working days of a week. */
export function nextWeekOf(days: readonly CapacityDay[]): NextWeek {
  const on = days.filter((d) => !d.dayOff && d.hours > 0);
  const sum = (k: "hours" | "busy" | "buffer" | "toPlan" | "planned") => on.reduce((a, d) => a + d[k], 0);
  const indexes = on.map((d) => days.indexOf(d));
  return {
    first: on[0]?.date ?? null,
    last: on.at(-1)?.date ?? null,
    contiguous: indexes.every((v, i) => !i || v === (indexes[i - 1] ?? -2) + 1),
    days: on.map((d) => d.date),
    hours: sum("hours"), busy: sum("busy"), buffer: sum("buffer"), toPlan: sum("toPlan"), planned: sum("planned"),
  };
}
