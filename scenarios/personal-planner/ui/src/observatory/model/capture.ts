import { addDays, weekdayIndex, type IsoDate } from "./time";

/**
 * Natural-language capture. "lunch with lia tue 1pm 1h #planner" becomes a
 * title plus chips: day, time, length, goal, due date and repeat. Each chip
 * remembers the words it came from, so the input can highlight them and a
 * dismissed chip gives its words back to the title.
 */

export type ChipKind = "day" | "time" | "len" | "goal" | "due" | "rep";
export const CHIP_ORDER: readonly ChipKind[] = ["day", "time", "len", "goal", "due", "rep"];
/** Chips the palette offers to add when missing. */
export const ADDABLE_CHIPS: readonly ChipKind[] = ["day", "time", "len", "goal"];

export type ChipValue = { day: IsoDate; time: number; len: number; goal: string; due: IsoDate; rep: string };
export type Token<K extends ChipKind = ChipKind> = { kind: K; start: number; end: number; raw: string; value: ChipValue[K] };

export type CaptureContext = { today: IsoDate; goals: ReadonlyArray<{ id: string; title: string }> };

const WEEKDAYS: Record<string, number> = { mon: 0, monday: 0, tue: 1, tues: 1, tuesday: 1, wed: 2, wednesday: 2, thu: 3, thurs: 3, thursday: 3, fri: 4, friday: 4, sat: 5, saturday: 5, sun: 6, sunday: 6 };
const MONTHS: Record<string, number> = { jan: 1, feb: 2, mar: 3, apr: 4, may: 5, jun: 6, jul: 7, aug: 8, sep: 9, sept: 9, oct: 10, nov: 11, dec: 12 };

/** The next date strictly after `today` that falls on `weekday`. */
function nextWeekday(today: IsoDate, weekday: number): IsoDate {
  const ahead = ((weekday - weekdayIndex(today) + 7) % 7) || 7;
  return addDays(today, ahead);
}

/** The next occurrence (today or later) of a month and day. */
function nextMonthDay(today: IsoDate, month: number, day: number): IsoDate | null {
  if (day < 1 || day > 31) return null;
  const year = Number(today.slice(0, 4));
  const fmt = (y: number) => `${y}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
  return fmt(year) >= today ? fmt(year) : fmt(year + 1);
}

function dayWord(word: string, today: IsoDate): IsoDate | null {
  const w = word.toLowerCase();
  if (w === "today" || w === "tonight") return today;
  if (w === "tomorrow" || w === "tmrw") return addDays(today, 1);
  const wd = WEEKDAYS[w];
  return wd === undefined ? null : nextWeekday(today, wd);
}

type Rule = { kind: ChipKind; pattern: string; read: (m: RegExpExecArray, ctx: CaptureContext) => ChipValue[ChipKind] | null };

const MONTH_WORDS = "jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?";
const WEEKDAY_WORDS = "mon(?:day)?|tue(?:s(?:day)?)?|wed(?:nesday)?|thu(?:rs(?:day)?)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?";

/** Ordered: earlier rules claim their words first. */
const RULES: readonly Rule[] = [
  { kind: "rep", pattern: `\\bevery (day|week|${WEEKDAY_WORDS})\\b`, read: (m) => `every ${(m[1] ?? "").toLowerCase()}` },
  { kind: "due", pattern: `\\bby (${MONTH_WORDS}) (\\d{1,2})\\b`, read: (m, ctx) => nextMonthDay(ctx.today, MONTHS[(m[1] ?? "").slice(0, 3).toLowerCase()] ?? 0, Number(m[2])) },
  { kind: "day", pattern: `\\b(?:on |next )?(today|tonight|tomorrow|tmrw|${WEEKDAY_WORDS})\\b`, read: (m, ctx) => dayWord(m[1] ?? "", ctx.today) },
  {
    kind: "time", pattern: "\\b(?:at )?(\\d{1,2})(?::(\\d{2}))? ?(am|pm)\\b", read: (m) => {
      let h = Number(m[1]);
      const pm = (m[3] ?? "").toLowerCase() === "pm";
      if (h > 12) return null;
      if (pm && h < 12) h += 12;
      if (!pm && h === 12) h = 0;
      return h * 60 + Number(m[2] ?? 0);
    },
  },
  { kind: "time", pattern: "\\b(?:at )?([01]?\\d|2[0-3]):([0-5]\\d)\\b", read: (m) => Number(m[1]) * 60 + Number(m[2]) },
  { kind: "time", pattern: "\\b(?:at )?noon\\b", read: () => 720 },
  {
    kind: "len", pattern: "\\b(?:for )?(\\d+(?:\\.\\d+)?) ?(h|hr|hrs|hours?|m|min|mins|minutes)\\b", read: (m) => {
      const n = parseFloat(m[1] ?? "0");
      return Math.round(/^h/i.test(m[2] ?? "") ? n * 60 : n);
    },
  },
  {
    kind: "goal", pattern: "#(\\w+)", read: (m, ctx) => {
      const w = (m[1] ?? "").toLowerCase();
      const goal = ctx.goals.find((g) => g.title.toLowerCase().split(/\W+/).some((word) => word.startsWith(w)));
      return goal ? goal.id : null;
    },
  },
];

/** Finds at most one token per rule, never overlapping an earlier token. */
export function parseTokens(text: string, ctx: CaptureContext): Token[] {
  const found: Token[] = [];
  for (const rule of RULES) {
    if (found.some((t) => t.kind === rule.kind)) continue;
    const re = new RegExp(rule.pattern, "gi");
    let m: RegExpExecArray | null;
    while ((m = re.exec(text))) {
      const start = m.index;
      const end = start + m[0].length;
      if (found.some((t) => start < t.end && end > t.start)) continue;
      const value = rule.read(m, ctx);
      if (value != null) {
        found.push({ kind: rule.kind, start, end, raw: m[0], value });
        break;
      }
    }
  }
  return found.sort((a, b) => a.start - b.start);
}

/** Per-chip overrides: a value the user picked, or "dismissed" (keep the words as text). */
export type ChipOverrides = Partial<{ [K in ChipKind]: ChipValue[K] | "dismissed" }>;

export type Chip<K extends ChipKind = ChipKind> = { value: ChipValue[K]; auto: boolean };
export type CaptureState = { tokens: Token[]; chips: Partial<{ [K in ChipKind]: Chip<K> }>; title: string };

const DANGLING_CONNECTOR = /(^|\s)(at|on|for|by)\s*$/i;

export function readCapture(text: string, overrides: ChipOverrides, ctx: CaptureContext): CaptureState {
  const tokens = parseTokens(text, ctx);
  const chips: Record<string, Chip> = {};
  for (const t of tokens) if (overrides[t.kind] !== "dismissed") chips[t.kind] = { value: t.value, auto: true };
  for (const kind of CHIP_ORDER) {
    const o = overrides[kind];
    if (o !== undefined && o !== "dismissed") chips[kind] = { value: o, auto: false };
  }
  let title = text;
  for (const t of [...tokens].reverse()) {
    if (overrides[t.kind] === "dismissed") continue;
    // A connector left dangling right before a removed phrase ("… at" + "1pm") goes with it.
    const before = title.slice(0, t.start).replace(DANGLING_CONNECTOR, "");
    title = `${before} ${title.slice(t.end)}`;
  }
  title = title.replace(/\s+/g, " ").trim();
  title = title.replace(/\bwith (\w)/i, (_m, c: string) => `with ${c.toUpperCase()}`);
  if (title) title = title.charAt(0).toUpperCase() + title.slice(1);
  return { tokens, chips, title };
}

/* ---------------------------------------------------------------------------
 * Chip editing. The palette's editors offer fixed choices; the maths lives here
 * so the component only renders.
 * ------------------------------------------------------------------------- */

/** Length assumed when a capture names a day but no length. */
export const DEFAULT_CAPTURE_MINUTES = 30;
/** The day editor offers today and the next seven days. */
export const DAY_CHOICE_COUNT = 8;
/** The time editor offers half hours from 08:00 to 19:30. */
export const TIME_CHOICES: readonly number[] = Array.from({ length: 24 }, (_, i) => 480 + i * 30);
export const LENGTH_CHOICES: readonly number[] = [5, 10, 15, 20, 30, 45, 60, 90, 120, 150, 180, 240];

export function dayChoices(today: IsoDate): IsoDate[] {
  return Array.from({ length: DAY_CHOICE_COUNT }, (_, i) => addDays(today, i));
}

/** Tab walks the addable chips in order, wrapping. */
export function nextEditableChip(current: ChipKind | null): ChipKind {
  const i = current ? ADDABLE_CHIPS.indexOf(current) : -1;
  return ADDABLE_CHIPS[(i + 1) % ADDABLE_CHIPS.length] ?? "day";
}

export function setChip<K extends ChipKind>(overrides: ChipOverrides, kind: K, value: ChipValue[K]): ChipOverrides {
  return { ...overrides, [kind]: value };
}

/**
 * Removing a chip that came from typed words strikes those words (they stay
 * in the title); removing one the user picked simply forgets the pick.
 */
export function removeChip(overrides: ChipOverrides, tokens: readonly Token[], kind: ChipKind): ChipOverrides {
  return { ...overrides, [kind]: tokens.some((t) => t.kind === kind) ? "dismissed" : undefined };
}

/* ---------------------------------------------------------------------------
 * What Enter does.
 * ------------------------------------------------------------------------- */

/** ISO weekday numbers, Monday = 1 … Sunday = 7 (the wire encoding, D5). */
export type IsoWeekday = 1 | 2 | 3 | 4 | 5 | 6 | 7;

const REPEAT_WEEKDAYS: Record<string, readonly IsoWeekday[]> = {
  day: [1, 2, 3, 4, 5, 6, 7],
  mon: [1], tue: [2], wed: [3], thu: [4], fri: [5], sat: [6], sun: [7],
};

/** "every monday" → [1]; "every week" repeats on the start day's weekday. */
export function repeatWeekdays(rep: string, startDate: IsoDate): IsoWeekday[] {
  const word = rep.replace(/^every\s+/i, "").toLowerCase();
  if (word === "week") return [(weekdayIndex(startDate) + 1) as IsoWeekday];
  const key = word === "day" ? "day" : word.slice(0, 3);
  return [...(REPEAT_WEEKDAYS[key] ?? [])];
}

export type CaptureCommand = {
  title: string;
  /** Estimate; also the reservation length when placed. 0 = no estimate. */
  minutes: number;
  goalId: string;
  /** Empty when there is no due date. */
  dueDate: IsoDate;
  /** Absent: the work goes to the Inbox. */
  placement?: { date: IsoDate; start?: number };
  /** A repeating capture becomes a routine instead of a single task. */
  repeat?: { weekdays: IsoWeekday[]; startDate: IsoDate; start: number };
};

/** Why Enter cannot commit yet. */
export type CaptureBlock = "empty" | "repeatNeedsTime";

export function captureCommand(state: CaptureState, today: IsoDate): CaptureCommand | CaptureBlock {
  const { chips, title } = state;
  if (!title) return "empty";
  const day = chips.day?.value;
  const time = chips.time?.value;
  const base = {
    title,
    goalId: chips.goal?.value ?? "",
    dueDate: chips.due?.value ?? "",
  } as const;
  if (chips.rep) {
    if (time === undefined) return "repeatNeedsTime";
    const startDate = day ?? today;
    return { ...base, minutes: chips.len?.value ?? DEFAULT_CAPTURE_MINUTES, repeat: { weekdays: repeatWeekdays(chips.rep.value, startDate), startDate, start: time } };
  }
  if (day === undefined) return { ...base, minutes: chips.len?.value ?? 0 };
  return { ...base, minutes: chips.len?.value ?? DEFAULT_CAPTURE_MINUTES, placement: time === undefined ? { date: day } : { date: day, start: time } };
}

/* ---------------------------------------------------------------------------
 * "Fits?" — the destination line's verdict. The capacity engine owns `free`;
 * this only compares the capture against it.
 * ------------------------------------------------------------------------- */

export type BusyInterval = { title: string; start: number; end: number };

export type FitVerdict =
  | { kind: "overlap"; title: string; start: number; end: number }
  | { kind: "freeThen"; keeps: number }
  | { kind: "fits"; free: number }
  | { kind: "full"; over: number };

export function fitVerdict(input: { free: number; busy: readonly BusyInterval[]; start?: number; minutes: number }): FitVerdict {
  const { free, busy, start, minutes } = input;
  if (start !== undefined) {
    const clash = busy.find((b) => start < b.end && start + minutes > b.start);
    return clash ? { kind: "overlap", title: clash.title, start: clash.start, end: clash.end } : { kind: "freeThen", keeps: Math.max(0, free - minutes) };
  }
  return free - minutes >= 0 ? { kind: "fits", free } : { kind: "full", over: minutes - free };
}

/* ---------------------------------------------------------------------------
 * Search: "go to inbox", "cal" … match page names by prefix.
 * ------------------------------------------------------------------------- */

export function matchingPages<P extends { label: string }>(query: string, pages: readonly P[]): P[] {
  const q = query.trim().toLowerCase().replace(/^go (to )?/, "");
  return pages.filter((p) => p.label.toLowerCase().startsWith(q));
}
