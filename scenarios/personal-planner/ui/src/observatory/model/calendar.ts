/**
 * Calendar view model: what each day column, month cell and header shows for
 * the owner's lens, hidden sources and display choices. Pure: the data layer
 * supplies feed items, sources and the capacity engine's figures; nothing
 * here recomputes capacity.
 */
import { BUILT_IN_VIEWS, DEFAULT_CALENDAR, type CalendarLens, type CalendarPrefs, type FyiDisplay, type SavedView } from "../state/preferences";
import type { InboxItemKind } from "./inbox";
import { laneLayout, segmentsOn, type Laned, type Segment } from "./layout";
import { addDays, MINUTES_PER_DAY, monthGrid, sameMonth, weekdayIndex, weekOf, type IsoDate, type WeekStartDay } from "./time";

/* ------------------------------------------------------------------ items */

export type CalItemKind = "event" | "imported" | "routine" | "allocation" | "dateTag" | "activity";

/** One feed item in civil time. `end` is minutes after `date`'s midnight, past 1440 when it runs overnight. */
export type CalItem = {
  id: string;
  kind: CalItemKind;
  sourceId: string;
  title: string;
  location: string;
  date: IsoDate;
  start: number;
  end: number;
  /** Date-only items: the exclusive last date. */
  endDate: IsoDate;
  dateOnly: boolean;
  /** Planned work reserved for a day without a clock time. */
  anyTime: boolean;
  counts: boolean;
  readOnly: boolean;
  refId: string;
  workItemId: string;
  completed: boolean;
  /** The owner's app-relative route for this item. */
  link: string;
  /** Absolute address that opens the item in its owning app, resolved by the server; "" when none. */
  openUrl: string;
  status: string;
  revision: bigint;
  /** An allocation whose time passed with its work still open: kept as history. */
  missed?: boolean;
};

/** What the calendar needs to know about an item's source. */
export type CalSource = { id: string; color: string; kind: "me" | "fyi"; locked: boolean };
export type SourceOf = (id: string) => CalSource | undefined;

/** The Inbox item behind an app's date tag, keyed by the feed id prefix the server gives each kind. */
const DATE_TAG_ORIGINS: Readonly<Record<string, InboxItemKind>> = { intake: "source", portfolio: "portfolio" };
export type InboxRef = { kind: InboxItemKind; id: string };

/** Which Inbox item a date tag stands for, so giving it a time decides that item (its origin kept). */
export function inboxRefOf(item: Pick<CalItem, "kind" | "id" | "refId">): InboxRef | null {
  if (item.kind !== "dateTag" || !item.refId) return null;
  const kind = DATE_TAG_ORIGINS[item.id.slice(0, item.id.indexOf(":"))];
  return kind ? { kind, id: item.refId } : null;
}

/** Planner's own sources; their ids are fixed by the server. */
export const OWN_SOURCES = { tasks: "planner.tasks", routines: "planner.routines" } as const;
/** Before sources load an item is neutral rather than borrowing another source's colour. */
const FALLBACK_COLOR = "var(--muted)";

/** Every item wears its own source's colour, as data/sources.ts reports it. */
export const colorOf = (item: CalItem, sourceOf: SourceOf) => sourceOf(item.sourceId)?.color ?? FALLBACK_COLOR;

/** "Just so I know": the source's kind; machine activity is FYI even before sources load. */
export function isFyi(item: CalItem, sourceOf: SourceOf): boolean {
  const source = sourceOf(item.sourceId);
  return source ? source.kind === "fyi" : item.kind === "activity";
}

/** Planned work and routines take the owner's time, whatever their source's kind. */
const isPlanned = (item: CalItem) => item.kind === "allocation" || item.kind === "routine";

/** A block whose time passed with its work still open, kept as non-counting history. */
export const isMissed = (item: CalItem) => item.missed === true;

/** Shown unless its source is hidden; locked sources are always shown. */
export function isVisible(item: CalItem, hidden: ReadonlySet<string>, sourceOf: SourceOf): boolean {
  return !hidden.has(item.sourceId) || !!sourceOf(item.sourceId)?.locked;
}

/* ------------------------------------------------------------------ hours */

export type HourRange = readonly [number, number];
/** Shown when the workspace has no working hours to go by (v4's fixed 07–21). */
export const DEFAULT_HOURS: HourRange = [7, 21];
export const FULL_DAY: HourRange = [0, 24];

/**
 * "Yours": whole hours spanning the visible days' working windows and every
 * timed item that needs you, so nothing that takes your time falls off the
 * grid. FYI items outside it show as edge markers instead.
 */
export function hourRange(mode: CalendarPrefs["hours"], windows: ReadonlyArray<readonly [number, number]>, mine: ReadonlyArray<{ start: number; end: number }>): HourRange {
  if (mode === "full") return FULL_DAY;
  const spans = [...windows, ...mine.map((m) => [m.start, Math.min(m.end, MINUTES_PER_DAY)] as const)].filter(([s, e]) => e > s);
  if (!spans.length) return DEFAULT_HOURS;
  const from = Math.floor(Math.min(...spans.map(([s]) => s)) / 60);
  const until = Math.ceil(Math.max(...spans.map(([, e]) => e)) / 60);
  return [Math.max(0, from), Math.min(24, Math.max(until, from + 1))];
}

/** Pixels per hour: v4 `HPX()`. Day view is a quarter taller. */
export const hourHeight = (density: CalendarPrefs["density"], day = false) => (density === "compact" ? 30 : 44) * (day ? 1.25 : 1);

/* ----------------------------------------------------------------- column */

export type BlockKind = "ev" | "pl" | "rt";
export type Block = { item: CalItem; kind: BlockKind; start: number; end: number; fromPreviousDay: boolean };
export type FyiSegment = Segment<CalItem>;

export type DayColumn = {
  /** Events, planned work and routines inside the range, in side-by-side lanes. */
  blocks: Laned<Block>[];
  /** FYI items inside the range. */
  fyi: FyiSegment[];
  /** FYI items wholly before / after the range. */
  before: FyiSegment[];
  after: FyiSegment[];
  /** FYI items on the day at all (decides the lane's right padding). */
  hasFyi: boolean;
};

const blockKind = (item: CalItem): BlockKind => (item.kind === "allocation" ? "pl" : item.kind === "routine" ? "rt" : "ev");
const timed = (item: CalItem) => !item.dateOnly && !item.anyTime;

/** One day's timed items split into lanes and FYI markers, for a visible hour range. */
export function dayColumn(items: readonly CalItem[], date: IsoDate, range: HourRange, sourceOf: SourceOf): DayColumn {
  const [from, until] = [range[0] * 60, range[1] * 60];
  const segments = segmentsOn(items.filter(timed), date);
  const inRange = (s: { start: number; end: number }) => s.end > from && s.start < until;
  const mine = segments.filter((s) => isPlanned(s.item) || !isFyi(s.item, sourceOf));
  const fyi = segments.filter((s) => !isPlanned(s.item) && isFyi(s.item, sourceOf));
  return {
    blocks: laneLayout(mine.filter(inRange).map((s): Block => ({ item: s.item, kind: blockKind(s.item), start: s.start, end: s.end, fromPreviousDay: s.fromPreviousDay }))),
    fyi: fyi.filter(inRange),
    before: fyi.filter((s) => s.end <= from),
    after: fyi.filter((s) => s.start >= until),
    hasFyi: fyi.length > 0,
  };
}

/** Date-only items (app dates, all-day events) on a day. "Needs me" hides FYI ones. */
export function dateTagsOn(items: readonly CalItem[], date: IsoDate, lens: CalendarLens, sourceOf: SourceOf): CalItem[] {
  return items.filter((i) => i.dateOnly && i.date <= date && date < i.endDate && !(lens === "me" && isFyi(i, sourceOf)));
}

/** How FYI items draw: the "Just so I know" lens always uses blocks; "Needs me" never shows them. */
export function fyiMode(lens: CalendarLens, display: FyiDisplay): FyiDisplay {
  if (lens === "me") return "hidden";
  return lens === "fyi" ? "blocks" : display;
}

/** Opacity for blocks that need you while the FYI lens is on. */
export const dimmed = (lens: CalendarLens) => lens === "fyi";

/* --------------------------------------------------------------- capacity */

/** The capacity engine's figures for one day, as the calendar shows them. */
export type DayLoad = {
  date: IsoDate;
  /** Working hours. */
  total: number;
  meetings: number;
  planned: number;
  buffer: number;
  /** Spare time after everything above; 0 when the day is over. */
  free: number;
  overBy: number;
  dayOff: boolean;
  windows: Array<readonly [number, number]>;
  /** Protected time (meals, sleep) clipped to the hours; hours minus this is what can hold work. */
  protected: number;
  /** Open stretches inside the hours, as the engine computed them. */
  freeIntervals: Array<readonly [number, number]>;
};

/** Bar widths (percent of the day's hours) for meetings, planned and buffer. */
export function loadBars(load: DayLoad): { meetings: number; planned: number; buffer: number } {
  const total = Math.max(1, load.total);
  const pct = (v: number) => Math.round((Math.max(0, v) / total) * 1000) / 10;
  return { meetings: pct(load.meetings), planned: pct(load.planned), buffer: pct(load.buffer) };
}

/** Share of the day already taken by meetings and planned work, 0–1. */
export const fullness = (load: DayLoad) => Math.min(1, (load.meetings + load.planned) / Math.max(1, load.total));

/* ------------------------------------------------------------------ month */

export type MonthCell = { date: IsoDate; inMonth: boolean; tags: CalItem[]; tasks: CalItem[]; events: CalItem[]; fyi: CalItem[] };
const MONTH_LIMITS = { tags: 1, tasks: 2, events: 3, fyi: 4 } as const;

/** v4 month cells: the first date tag, two planned tasks, three events that need you and FYI ticks. */
export function monthCells(items: readonly CalItem[], anchor: IsoDate, lens: CalendarLens, display: FyiDisplay, sourceOf: SourceOf, first: WeekStartDay): MonthCell[] {
  return monthGrid(anchor, first).map((date) => {
    const today = segmentsOn(items.filter(timed), date).filter((s) => !s.fromPreviousDay).map((s) => s.item);
    const events = today.filter((i) => !isPlanned(i) && !isFyi(i, sourceOf));
    const fyi = today.filter((i) => !isPlanned(i) && isFyi(i, sourceOf));
    return {
      date,
      inMonth: sameMonth(date, anchor),
      tags: items.filter((i) => i.dateOnly && i.date <= date && date < i.endDate).slice(0, MONTH_LIMITS.tags),
      tasks: today.filter((i) => i.kind === "allocation").slice(0, MONTH_LIMITS.tasks),
      events: lens === "fyi" ? [] : events.slice(0, MONTH_LIMITS.events),
      fyi: fyiMode(lens, display) === "hidden" ? [] : fyi.slice(0, MONTH_LIMITS.fyi),
    };
  });
}

/** Days in the mini month that hold open planned work (v4's dot). */
export function daysWithOpenWork(items: readonly CalItem[]): Set<IsoDate> {
  return new Set(items.filter((i) => i.kind === "allocation" && !i.completed).map((i) => i.date));
}

/* ------------------------------------------------------------- navigation */

export type CalView = CalendarPrefs["view"];

/** The days a view shows around its anchor, weeks starting on `first`. Week view drops Saturday and Sunday when weekends are off. */
export function visibleDays(view: CalView, anchor: IsoDate, weekends: boolean, first: WeekStartDay): IsoDate[] {
  if (view === "day") return [anchor];
  if (view === "month") return monthGrid(anchor, first);
  const week = weekOf(anchor, first);
  return weekends ? week : week.filter((d) => weekdayIndex(d) < 5);
}

/** Inclusive date range a view reads: week and day read their week (the phone strip shows it), month its grid. */
export function viewRange(view: CalView, anchor: IsoDate, first: WeekStartDay): readonly [IsoDate, IsoDate] {
  return spanOf(view === "month" ? monthGrid(anchor, first) : weekOf(anchor, first));
}

/** First and last of a run of days (both `""` for none). */
export function spanOf(days: readonly IsoDate[]): readonly [IsoDate, IsoDate] {
  return [days[0] ?? "", days[days.length - 1] ?? ""];
}

/** Previous / next page of a view. Month pages land on the first of the month. */
export function step(view: CalView, anchor: IsoDate, direction: 1 | -1): IsoDate {
  if (view === "day") return addDays(anchor, direction);
  if (view === "week") return addDays(anchor, 7 * direction);
  const first = `${anchor.slice(0, 7)}-01`;
  return `${(direction > 0 ? addDays(first, 32) : addDays(first, -1)).slice(0, 7)}-01`;
}

/* ------------------------------------------------------------ saved views */

export type ViewFilter = Pick<CalendarPrefs, "lens" | "hidden" | "fyi">;

export function allViews(custom: readonly SavedView[]): SavedView[] {
  return [...BUILT_IN_VIEWS, ...custom.filter((v) => !BUILT_IN_VIEWS.some((b) => b.id === v.id))];
}

/** Switching to a saved view replaces the filter and remembers the view. */
export function applyView(view: SavedView): Partial<CalendarPrefs> {
  return { lens: view.lens, hidden: [...view.hidden], fyi: view.fyi, savedView: view.id };
}

/** Any filter change leaves the saved view ("Custom view"). */
export function changeFilter(patch: Partial<ViewFilter>): Partial<CalendarPrefs> {
  return { ...patch, savedView: null };
}

/** Saves the current filter as "My view N"; returns the new view's prefs. */
export function saveView(prefs: CalendarPrefs, id: string, name: string): Partial<CalendarPrefs> {
  const view: SavedView = { id, name, lens: prefs.lens, hidden: [...prefs.hidden], fyi: prefs.fyi };
  return { views: [...prefs.views, view], savedView: id };
}

/** The next free "My view N" number. */
export function nextViewNumber(custom: readonly SavedView[]): number {
  return custom.length + 1;
}

export function toggleHidden(hidden: readonly string[], id: string): string[] {
  return hidden.includes(id) ? hidden.filter((h) => h !== id) : [...hidden, id];
}

/** "only": hide every other source that can be hidden. */
export function onlySource(sources: readonly CalSource[], id: string): string[] {
  return sources.filter((s) => s.id !== id && !s.locked).map((s) => s.id);
}

/** The filter button's badge: hidden sources plus one for a narrowed lens. */
export const filterCount = (prefs: Pick<CalendarPrefs, "hidden" | "lens">) => prefs.hidden.length + (prefs.lens !== "all" ? 1 : 0);

/** Reset (Display panel): every calendar choice back to its default; saved views stay. */
export const resetCalendar = (prefs: CalendarPrefs): CalendarPrefs => ({ ...DEFAULT_CALENDAR, views: prefs.views });

/* ----------------------------------------------------------- civil time */

/** Offset of `zone` from UTC at `ms`, in minutes (east positive). */
function zoneOffset(ms: number, zone: string): number {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: zone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit",
  }).formatToParts(ms);
  const part = (type: Intl.DateTimeFormatPartTypes) => Number(parts.find((p) => p.type === type)?.value ?? 0);
  const asUtc = Date.UTC(part("year"), part("month") - 1, part("day"), part("hour"), part("minute"), part("second"));
  return Math.round((asUtc - ms) / 60_000);
}

/** RFC 3339 instant (with the zone's offset) for a civil date and minute in an IANA zone. */
export function civilInstant(date: IsoDate, minute: number, zone: string): string {
  const [y, m, d] = date.split("-").map(Number) as [number, number, number];
  const wall = Date.UTC(y, m - 1, d, 0, minute);
  let offset = zoneOffset(wall, zone);
  offset = zoneOffset(wall - offset * 60_000, zone);
  const local = new Date(wall);
  const sign = offset < 0 ? "-" : "+";
  const abs = Math.abs(offset);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${local.getUTCFullYear()}-${pad(local.getUTCMonth() + 1)}-${pad(local.getUTCDate())}T${pad(local.getUTCHours())}:${pad(local.getUTCMinutes())}:00${sign}${pad(Math.floor(abs / 60))}:${pad(abs % 60)}`;
}
