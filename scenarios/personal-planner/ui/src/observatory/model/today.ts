import type { WorkRow } from "./items";
import type { IsoDate } from "./time";

/**
 * Today's view models. The capacity engine owns every figure (hours,
 * meetings, planned, buffer, free, over-by, free intervals); these functions
 * only arrange what it reported into the fit card, the four groups and the
 * agenda.
 */

/** A half-open minute interval on one civil day. */
export type Span = readonly [start: number, end: number];

/** One day's capacity as the engine reported it (ListDayCapacity). */
export type DayFigures = {
  date: IsoDate;
  /** Working hours after protected time. */
  hours: number;
  /** Busy time that counts against the day (meetings). */
  meetings: number;
  planned: number;
  buffer: number;
  /** Spare minutes after everything; negative by the over-by amount. */
  free: number;
  dayOff: boolean;
  windows: Span[];
  freeIntervals: Span[];
};

export type FitKey = "ev" | "pl" | "bu" | "fr";
export type FitPart = { key: FitKey; minutes: number };

export type FitView = {
  state: "off" | "fits" | "over";
  parts: FitPart[];
  /** Free minutes (0 when over). */
  free: number;
  overBy: number;
  planned: number;
  hours: number;
  dayStart: number;
  dayEnd: number;
  /** Where "now" sits on the bar, 0–100. */
  nowPct: number;
};

export function fitOf(day: DayFigures, now: number): FitView {
  const dayStart = day.windows[0]?.[0] ?? 0;
  const dayEnd = day.windows[day.windows.length - 1]?.[1] ?? dayStart;
  const span = Math.max(1, dayEnd - dayStart);
  const free = Math.max(0, day.free);
  return {
    state: day.dayOff ? "off" : day.free >= 0 ? "fits" : "over",
    parts: [
      { key: "ev", minutes: day.meetings },
      { key: "pl", minutes: day.planned },
      { key: "bu", minutes: day.buffer },
      { key: "fr", minutes: free },
    ],
    free,
    overBy: Math.max(0, -day.free),
    planned: day.planned,
    hours: day.hours,
    dayStart,
    dayEnd,
    nowPct: Math.max(0, Math.min(1, (now - dayStart) / span)) * 100,
  };
}

/** Accepted time reserved for a piece of work (a calendar allocation). */
export type Placement = {
  allocationId: string;
  revision: bigint;
  workItemId: string;
  date: IsoDate;
  /** Clock start; undefined = any time that day. */
  start?: number;
  minutes: number;
  completed: boolean;
  sourceId: string;
  link: string;
  /** The block's time passed with its work still open: kept as history, not counted. */
  missed?: boolean;
};

/** A row on Today: the work, plus the reservation that put it there (if any). */
export type TodayEntry = { key: string; row: WorkRow; placement: Placement | null };

export type TodayGroups = {
  slipped: TodayEntry[];
  scheduled: TodayEntry[];
  anyTime: TodayEntry[];
  done: TodayEntry[];
};

/**
 * Sorts reservations into Today's four groups.
 * - Slipped: an earlier reservation, not finished, for work that is still
 *   open. A block the server kept as "missed" always shows (even when its
 *   work was booked again), carrying where it moved to; a plain earlier
 *   reservation shows only while the work has nothing booked from today on.
 *   One row per work item, dated by its latest missed day.
 * - Scheduled / Any time: today's open reservations with and without a time.
 * - Done: today's finished reservations, then other work finished today.
 */
export function groupToday({ today, placements, rowOf, finishedToday, latestReserved }: {
  today: IsoDate;
  placements: readonly Placement[];
  /** The open or finished work behind a reservation; undefined hides it (dropped, snoozed). */
  rowOf: (workItemId: string) => WorkRow | undefined;
  /** Work finished today with no reservation today. */
  finishedToday: readonly WorkRow[];
  /** The server's latest reserved day per work item, which reaches past the placements read. */
  latestReserved?: (workItemId: string) => IsoDate | undefined;
}): TodayGroups {
  const accepted = placements.filter((p) => !p.missed);
  const bookedToday = accepted.filter((p) => p.date >= today);
  const booked = new Set(bookedToday.map((p) => p.workItemId));
  const bookedLater = (id: string) => booked.has(id) || (latestReserved?.(id) ?? "") >= today;
  /** Where work now sits from today on: the soonest accepted booking, then the server's latest reserved day. */
  const movedTo = (id: string): TodayEntry["row"]["slippedTo"] => {
    const next = bookedToday.filter((p) => p.workItemId === id).sort((a, b) => a.date.localeCompare(b.date) || (a.start ?? 0) - (b.start ?? 0))[0];
    if (next) return { date: next.date, start: next.start };
    const latest = latestReserved?.(id);
    return latest && latest >= today ? { date: latest } : undefined;
  };
  const missed = new Map<string, Placement>();
  for (const p of placements) {
    const open = !p.completed && !rowOf(p.workItemId)?.done;
    if (!open) continue;
    const isMissed = p.missed === true || (p.date < today && !bookedLater(p.workItemId));
    if (!isMissed) continue;
    const seen = missed.get(p.workItemId);
    if (!seen || seen.date < p.date) missed.set(p.workItemId, p);
  }
  const entry = (p: Placement, extra: Partial<WorkRow> = {}): TodayEntry | null => {
    const row = rowOf(p.workItemId);
    return row ? { key: p.allocationId, row: { ...row, ...extra }, placement: p } : null;
  };
  const present = (e: TodayEntry | null): e is TodayEntry => e !== null;
  const todays = accepted.filter((p) => p.date === today);
  const open = todays.filter((p) => !p.completed && !rowOf(p.workItemId)?.done);
  const finished = todays.filter((p) => p.completed || rowOf(p.workItemId)?.done);
  const finishedIds = new Set(finished.map((p) => p.workItemId));
  return {
    slipped: [...missed.values()]
      .sort((a, b) => a.date.localeCompare(b.date) || (a.start ?? 0) - (b.start ?? 0))
      .map((p) => entry(p, { slippedFrom: p.date, slippedTo: movedTo(p.workItemId), date: p.date, start: p.start })).filter(present),
    scheduled: open.filter((p) => p.start !== undefined).sort((a, b) => (a.start ?? 0) - (b.start ?? 0))
      .map((p) => entry(p, { date: today, start: p.start })).filter(present),
    anyTime: open.filter((p) => p.start === undefined).map((p) => entry(p, { date: today })).filter(present),
    done: [
      ...dedupe(finished).sort((a, b) => (a.start ?? 1440) - (b.start ?? 1440)).map((p) => entry(p, { date: today, start: p.start, done: true })).filter(present),
      ...finishedToday.filter((r) => !finishedIds.has(r.id)).map((row): TodayEntry => ({ key: `done:${row.id}`, row: { ...row, done: true }, placement: null })),
    ],
  };
}

/** One finished row per work item (a split task finishes once). */
function dedupe(placements: readonly Placement[]): Placement[] {
  const seen = new Set<string>();
  return placements.filter((p) => (seen.has(p.workItemId) ? false : (seen.add(p.workItemId), true)));
}

/** Minutes the "Any time today" group adds up to. */
export const totalMinutes = (entries: readonly TodayEntry[]) => entries.reduce((sum, e) => sum + e.row.estimateMinutes, 0);

/** The next reservation that has not started yet, for the "Up next" card. */
export function nextUp(scheduled: readonly TodayEntry[], now: number): TodayEntry | null {
  return scheduled.find((e) => (e.placement?.start ?? -1) >= now) ?? null;
}

/** Greeting band for the kicker: before noon, before 18:00, evening. */
export function greetingOf(now: number): "morning" | "afternoon" | "evening" {
  return now < 720 ? "morning" : now < 1080 ? "afternoon" : "evening";
}

/* ----------------------------------------------------------------- agenda */

/** Vertical scale of the agenda, pixels per minute (v4 PXM). */
export const AGENDA_PX_PER_MINUTE = 1.15;
/** Gaps shorter than this are not offered on the agenda (v4 `gaps`). */
const AGENDA_MIN_GAP = 20;
/** Blocks shorter than this many pixels show title and time on one line. */
const ONE_LINE_PX = 50;
/** Gaps shorter than this many pixels are not drawn. */
const MIN_GAP_PX = 22;

export type AgendaBlock = {
  key: string;
  kind: "event" | "work";
  title: string;
  start: number;
  end: number;
  /** CSS colour for events. */
  color?: string;
  done?: boolean;
  /** A block whose time passed un-finished, kept as history. */
  missed?: boolean;
  inFocus?: boolean;
  /** Work item for work blocks; feed item id for events. */
  ref: string;
};

export type AgendaLayout = {
  startHour: number;
  endHour: number;
  height: number;
  hours: { hour: number; top: number }[];
  gaps: { start: number; end: number; top: number; height: number }[];
  blocks: (AgendaBlock & { top: number; height: number; oneLine: boolean })[];
  now: { minute: number; top: number } | null;
};

/**
 * The agenda's hour range: one hour either side of your hours (08–19 for
 * 09–18). When `now` is given its hour is always included, so the now line can
 * never fall outside the agenda (an early morning still shows where now is).
 */
export function agendaHours(fit: Pick<FitView, "dayStart" | "dayEnd" | "state">, now?: number): [number, number] {
  let from = 8;
  let until = 19;
  if (fit.state !== "off" && fit.dayEnd > fit.dayStart) {
    from = Math.max(0, Math.floor(fit.dayStart / 60) - 1);
    until = Math.min(24, Math.ceil(fit.dayEnd / 60) + 1);
  }
  if (now !== undefined) {
    from = Math.max(0, Math.min(from, Math.floor(now / 60)));
    until = Math.min(24, Math.max(until, Math.ceil((now + 1) / 60)));
  }
  return [from, until];
}

/**
 * Positions hour lines, free gaps (the engine's free intervals from now on),
 * blocks and the now line on the agenda.
 */
export function layoutAgenda({ startHour, endHour, blocks, freeIntervals, now }: {
  startHour: number;
  endHour: number;
  blocks: readonly AgendaBlock[];
  freeIntervals: readonly Span[];
  /** Minute of day when the agenda is today's; null otherwise. */
  now: number | null;
}): AgendaLayout {
  const s0 = startHour * 60;
  const e0 = endHour * 60;
  const y = (m: number) => (m - s0) * AGENDA_PX_PER_MINUTE;
  const hours = [];
  for (let hour = startHour; hour <= endHour; hour++) hours.push({ hour, top: y(hour * 60) });
  const gaps = [];
  if (now !== null) {
    for (const [a, b] of freeIntervals) {
      const start = Math.max(a, now);
      if (b - start < AGENDA_MIN_GAP) continue;
      const height = (b - start) * AGENDA_PX_PER_MINUTE;
      if (height < MIN_GAP_PX) continue;
      gaps.push({ start, end: b, top: y(start) + 2, height: height - 4 });
    }
  }
  const placed = blocks
    .filter((b) => b.end > s0 && b.start < e0)
    .map((b) => {
      const height = (Math.min(b.end, e0) - Math.max(b.start, s0)) * AGENDA_PX_PER_MINUTE;
      return { ...b, top: y(Math.max(b.start, s0)) + 1, height: height - 2, oneLine: height < ONE_LINE_PX };
    });
  return {
    startHour, endHour, height: (endHour - startHour) * 60 * AGENDA_PX_PER_MINUTE, hours, gaps,
    // Events first, then work, as v4 paints them.
    blocks: [...placed.filter((b) => b.kind === "event"), ...placed.filter((b) => b.kind === "work")],
    now: now === null ? null : { minute: now, top: Math.max(0, Math.min(y(now), (endHour - startHour) * 60 * AGENDA_PX_PER_MINUTE)) },
  };
}

/* ------------------------------------------------------------ civil time */

/** The civil date and minute of day at `at` in `timeZone` (the workspace's zone). */
export function civilNow(at: Date, timeZone: string): { date: IsoDate; minute: number } {
  let parts: Intl.DateTimeFormatPart[];
  try {
    parts = new Intl.DateTimeFormat("en-CA", { timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(at);
  } catch {
    parts = new Intl.DateTimeFormat("en-CA", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(at);
  }
  const get = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? "00";
  return { date: `${get("year")}-${get("month")}-${get("day")}`, minute: (Number(get("hour")) % 24) * 60 + Number(get("minute")) };
}
