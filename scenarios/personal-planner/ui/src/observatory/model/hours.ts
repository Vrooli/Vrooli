/**
 * "Your hours": one working span per weekday (Monday first). An off day keeps
 * its last span, so turning it back on restores it.
 */

export type DayHours = { on: boolean; start: number; end: number };
export type WeekHours = readonly DayHours[];

/** The editor's track, step and limits, in minutes. */
export const HOURS_TRACK = { min: 300, max: 1380, step: 15, minLength: 60, magnet: 12 } as const;

export const DEFAULT_START = 540;
export const DEFAULT_END = 1080;

/** A weekend day: off, remembering a late-morning span. */
const DEFAULT_OFF: DayHours = { on: false, start: 600, end: 840 };

export function defaultWeekHours(): DayHours[] {
  return Array.from({ length: 7 }, (_, i) => (i < 5 ? { on: true, start: DEFAULT_START, end: DEFAULT_END } : { ...DEFAULT_OFF }));
}

/** Day `i` of a week (Monday = 0); outside the week reads as a day off. */
export const dayAt = (week: WeekHours, i: number): DayHours => week[i] ?? DEFAULT_OFF;

export const spanLength = (h: DayHours) => (h.on ? h.end - h.start : 0);

/** Hours that bound a date: [start, end]; an off day has zero length. */
export function boundsOf(h: DayHours): [number, number] {
  return h.on ? [h.start, h.end] : [h.start, h.start];
}

export type HoursEdit = "start" | "end" | "move";

/** Applies one drag or key step to a day, keeping it on the track and at least the minimum length. */
export function editDay(h: DayHours, mode: HoursEdit, value: number): DayHours {
  const { min, max, minLength } = HOURS_TRACK;
  if (mode === "start") return { ...h, start: Math.max(min, Math.min(value, h.end - minLength)) };
  if (mode === "end") return { ...h, end: Math.min(max, Math.max(value, h.start + minLength)) };
  const length = h.end - h.start;
  const start = Math.max(min, Math.min(value, max - length));
  return { ...h, start, end: start + length };
}

/** Rounds a raw minute to the step, or pulls it to another working day's edge when close. */
export function snapEdge(raw: number, week: WeekHours, except: number): { value: number; matched: boolean } {
  const edges = week.flatMap((h, i) => (i !== except && h.on ? [h.start, h.end] : []));
  const near = edges.find((e) => Math.abs(e - raw) <= HOURS_TRACK.magnet);
  if (near !== undefined) return { value: near, matched: true };
  return { value: Math.round(raw / HOURS_TRACK.step) * HOURS_TRACK.step, matched: false };
}

/** Turns an off day on, centred where it was pressed, keeping its remembered length. */
export function openDayAt(h: DayHours, centre: number): DayHours {
  const length = Math.max(HOURS_TRACK.minLength, h.end - h.start);
  const c = Math.round(centre / HOURS_TRACK.step) * HOURS_TRACK.step;
  return editDay({ on: true, start: c - length / 2, end: c + length / 2 }, "move", c - length / 2);
}

export function weeklySummary(week: WeekHours, bufferMinutes: number) {
  const working = week.filter((h) => h.on);
  const total = working.reduce((a, h) => a + spanLength(h), 0);
  const average = working.length ? total / working.length : 0;
  const plannablePerDay = Math.round(Math.max(0, average - bufferMinutes) / 15) * 15;
  return { total, days: working.length, plannablePerDay };
}

/** Position on the track as a CSS percentage. */
export function trackPercent(minute: number): string {
  return `${(((minute - HOURS_TRACK.min) / (HOURS_TRACK.max - HOURS_TRACK.min)) * 100).toFixed(3)}%`;
}

/** Where the value bubble points for an edit: the moved edge, or the span's middle. */
export function anchorOf(h: DayHours, mode: HoursEdit): number {
  return mode === "start" ? h.start : mode === "end" ? h.end : (h.start + h.end) / 2;
}

/** Arrow keys step 15 minutes, or an hour with Shift; anything else is not an edit. */
export function keyDirection(key: string): -1 | 0 | 1 {
  if (key === "ArrowRight" || key === "ArrowUp") return 1;
  if (key === "ArrowLeft" || key === "ArrowDown") return -1;
  return 0;
}

/** One key press on a handle (start/end) or on the span itself (move). */
export function stepDay(h: DayHours, mode: HoursEdit, direction: -1 | 1, shift: boolean): DayHours {
  const step = shift ? 60 : HOURS_TRACK.step;
  return editDay(h, mode, (mode === "end" ? h.end : h.start) + direction * step);
}

/** Rounds a dragged start to the step (moving a whole day never snaps to other days). */
export const roundToStep = (minute: number) => Math.round(minute / HOURS_TRACK.step) * HOURS_TRACK.step;

/** Pressing empty track pulls the nearer end there, snapped like a drag. */
export function pullNearestEnd(week: WeekHours, day: number, raw: number): { mode: HoursEdit; hours: DayHours } {
  const h = dayAt(week, day);
  const mode: HoursEdit = raw < h.start ? "start" : "end";
  return { mode, hours: editDay(h, mode, snapEdge(raw, week, day).value) };
}

/** Tue–Fri take Monday's hours (or its day off). */
export function copyMondayToWeekdays(week: WeekHours): DayHours[] {
  const monday = dayAt(week, 0);
  return week.map((h, i) => (i >= 1 && i <= 4 ? { ...monday } : h));
}

export const sameHours = (a: DayHours, b: DayHours) => a.on === b.on && (!a.on || (a.start === b.start && a.end === b.end));

/** Weekdays (Monday = 0) whose working span differs. */
export function changedDays(before: WeekHours, after: WeekHours): number[] {
  return after.flatMap((h, i) => (sameHours(dayAt(before, i), h) ? [] : [i]));
}

/** A stored working span on a weekday (Monday = 0). */
export type DaySpan = { day: number; start: number; end: number };

/**
 * Builds the editor's week from stored spans. A day with several spans shows
 * their outer bounds; a day without spans is off and keeps `remembered`'s span
 * (or the default) so turning it on restores something sensible.
 */
export function weekFromSpans(spans: readonly DaySpan[], remembered: WeekHours = defaultWeekHours()): DayHours[] {
  return remembered.map((r, day) => {
    const own = spans.filter((s) => s.day === day);
    if (!own.length) return { on: false, start: r.start, end: r.end };
    return { on: true, start: Math.min(...own.map((s) => s.start)), end: Math.max(...own.map((s) => s.end)) };
  });
}
