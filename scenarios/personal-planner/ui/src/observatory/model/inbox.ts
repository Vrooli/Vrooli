import type { IconName } from "../ui/Icon";
import type { SourceRef } from "./items";
import { daysBetween, type IsoDate } from "./time";

/**
 * The Inbox as view models: rows, source groups, the suggested decision and
 * the one-at-a-time card stack's keys and gestures. Nothing here takes
 * calendar time; the server decides what each item allows.
 */

/**
 * Every decision an item can take. The first five place new work; `estimate`
 * gives a length the source did not; `keep`, `release`, `accept` and `move`
 * answer a change to time or dates already planned.
 */
export type TriageKey = "today" | "sched" | "goal" | "someday" | "drop" | "estimate" | "keep" | "release" | "accept" | "move";

/** Icon and keyboard letter per decision (v4 `TRI`, extended with the answers). */
export const TRIAGE: Readonly<Record<TriageKey, { icon: IconName; letter: string }>> = {
  today: { icon: "today", letter: "T" },
  sched: { icon: "sched", letter: "S" },
  goal: { icon: "goals", letter: "G" },
  someday: { icon: "later", letter: "L" },
  drop: { icon: "trash", letter: "D" },
  estimate: { icon: "hourglass", letter: "E" },
  keep: { icon: "pin", letter: "K" },
  release: { icon: "x", letter: "R" },
  accept: { icon: "check", letter: "A" },
  move: { icon: "arrowr", letter: "M" },
};

/** Row quick actions, the drawer's and the menu's order, and the card stack's button order. */
export const ROW_ACTIONS: readonly TriageKey[] = ["today", "sched", "someday"];
export const MENU_ACTIONS: readonly TriageKey[] = ["today", "sched", "goal", "someday", "drop"];
export const STACK_ACTIONS: readonly TriageKey[] = ["someday", "goal", "sched", "drop", "today"];
/** Answers, in button order. `move` is per booked block, so it lives with the blocks in the drawer. */
const ANSWER_ACTIONS: readonly TriageKey[] = ["accept", "keep", "release"];

/**
 * `owner`: Content Desk work waiting for its owner. `review`: booked time
 * whose request changed. `change`: Portfolio moved or withdrew something the
 * plan follows.
 */
export type InboxItemKind = "work" | "source" | "portfolio" | "owner" | "review" | "change";

/** Items that ask you to answer a change to what is already planned, not to place new work. */
export const isAnswer = (e: Pick<InboxEntry, "kind">) => e.kind === "review" || e.kind === "change";

/**
 * The decisions an item shows in a place. New work shows the fixed set (ones
 * it does not allow stay visible, disabled); an answer shows only its own.
 */
export function decisionsOf(e: InboxEntry, place: "row" | "menu" | "stack"): readonly TriageKey[] {
  if (isAnswer(e)) return ANSWER_ACTIONS.filter((a) => e.allowed.includes(a));
  return place === "row" ? ROW_ACTIONS : place === "menu" ? MENU_ACTIONS : STACK_ACTIONS;
}

/** Whether you give the length: the source did not say how long it takes. */
export const needsEstimate = (e: InboxEntry) => e.allowed.includes("estimate");

export const REVIEW_REASONS = ["changed", "withdrawn", "expired"] as const;
export type ReviewReason = (typeof REVIEW_REASONS)[number];
/** Booked source time whose request changed after you booked it. */
export type HeldTime = { reason: ReviewReason; date: IsoDate; start: number; minutes: number };

export const CHANGE_KINDS = ["changed", "withdrawn", "omitted"] as const;
export type ChangeKind = (typeof CHANGE_KINDS)[number];
/** A booked block of work that follows a Portfolio target. */
export type PlanBlock = { allocationId: string; workItemId: string; title: string; date: IsoDate; start: number; minutes: number };
/** Portfolio moved or withdrew something the plan follows. */
export type PlanChange = {
  kind: ChangeKind;
  /** The target the plan follows, and Portfolio's new one (changed only). */
  before?: IsoDate;
  after?: IsoDate;
  reason?: string;
  /** You accepted Portfolio's facts for this and they changed since. */
  baselineAccepted: boolean;
  promises: { id: string; result: string; date?: IsoDate }[];
  /** Booked blocks that now land after the target (or anywhere ahead, when withdrawn). */
  affected: PlanBlock[];
};

export type InboxEntry = {
  /** Stable key: kind + id. */
  key: string;
  kind: InboxItemKind;
  id: string;
  title: string;
  /** Captured here (Mine) or sent by an app. */
  mine: boolean;
  /** The calendar source this item belongs to. */
  source: SourceRef;
  /** The app's own line ("SEO: vrooli.com"). */
  line?: string;
  /** Your note on a capture. */
  note?: string;
  capturedOn?: IsoDate;
  /** The day the request is for (a day without a time unless `start` is set). */
  date?: IsoDate;
  /** True when `date` is before today. */
  late: boolean;
  /** Your own deadline on captured work: by then, not on that day. */
  due?: IsoDate;
  /** A time the item asked for, on `date`. */
  start?: number;
  estimate?: number;
  goalId?: string;
  /** Where the item is owned, as the server resolves it; empty when there is nowhere to open. */
  openUrl?: string;
  allowed: TriageKey[];
  /** `review` items: the held time and why it needs a look. */
  review?: HeldTime;
  /** `change` items: what moved and what follows it. */
  change?: PlanChange;
};

export type InboxTab = "all" | "mine" | "apps";

export type InboxGroup = { key: string; mine: boolean; source: SourceRef; entries: InboxEntry[] };

/** Entries for a tab, grouped by source in the server's order (yours first). */
export function groupInbox(entries: readonly InboxEntry[], tab: InboxTab): InboxGroup[] {
  const shown = entries.filter((e) => tab === "all" || (tab === "mine") === e.mine);
  const groups = new Map<string, InboxGroup>();
  for (const e of shown) {
    const key = e.mine ? "mine" : e.source.id;
    const group = groups.get(key) ?? { key, mine: e.mine, source: e.source, entries: [] };
    group.entries.push(e);
    groups.set(key, group);
  }
  return [...groups.values()];
}

/** Why a decision is suggested; `key` names a sentence in observatory.inbox.why. */
export type Suggestion = { action: TriageKey; why: { key: SuggestionReason; values: Record<string, string | number> } };
export type SuggestionReason = "notNeeded" | "late" | "dueToday" | "dueTomorrow" | "askedTime" | "wantedBy" | "fitsToday" | "filed" | "loose";

/** Small work that fits today's free time is suggested for today. */
const QUICK_MINUTES = 30;

/**
 * The suggested decision for an item, from what it carries: late or due
 * soon → Today; a requested time or later date → Schedule; small work that
 * fits today's free time → Today; filed under a goal → Goal; otherwise
 * Someday. Only decisions the item allows are suggested.
 */
export function suggestTriage(e: InboxEntry, today: IsoDate, todayFree: number | null): Suggestion | null {
  const pick = (action: TriageKey, key: SuggestionReason, values: Record<string, string | number> = {}): Suggestion | null =>
    (e.allowed.includes(action) ? { action, why: { key, values } } : null);
  // The length comes first; answers are yours, except time nobody needs any more.
  if (needsEstimate(e)) return null;
  if (isAnswer(e)) return e.review && e.review.reason !== "changed" ? pick("release", "notNeeded", { name: e.source.name }) : null;
  const candidates: (() => Suggestion | null)[] = [];
  const day = e.date ?? e.due;
  if (day) {
    const days = daysBetween(today, day);
    if (days < 0) candidates.push(() => pick("today", "late", { n: -days }));
    else if (e.start !== undefined) candidates.push(() => pick("sched", "askedTime", { date: day, start: e.start ?? 0 }));
    else if (days === 0) candidates.push(() => pick("today", "dueToday"));
    else if (days === 1) candidates.push(() => pick("today", "dueTomorrow"));
    else candidates.push(() => pick("sched", "wantedBy", { date: day }));
  }
  if (e.estimate !== undefined && todayFree !== null && e.estimate <= Math.min(QUICK_MINUTES, todayFree)) {
    candidates.push(() => pick("today", "fitsToday", { minutes: e.estimate ?? 0 }));
  }
  if (e.goalId) candidates.push(() => pick("goal", "filed"));
  candidates.push(() => pick("someday", "loose"));
  for (const c of candidates) {
    const s = c();
    if (s) return s;
  }
  return null;
}

/* --------------------------------------------------------- one at a time */

/** Keys that decide the top card (v4). */
const STACK_KEYS: Readonly<Record<string, TriageKey>> = {
  t: "today", s: "sched", g: "goal", l: "someday", d: "drop", k: "keep", r: "release", a: "accept",
  arrowright: "today", arrowleft: "someday", arrowup: "sched", backspace: "drop",
};

export function stackKey(key: string): TriageKey | null {
  return STACK_KEYS[key.toLowerCase()] ?? null;
}

export type Fly = "r" | "l" | "u" | "d";
/** Which way a decided card leaves. */
export const FLY: Readonly<Record<TriageKey, Fly>> = {
  today: "r", someday: "l", sched: "u", goal: "u", drop: "d", estimate: "u", accept: "r", keep: "l", release: "d", move: "u",
};

/** How far a card must be dragged to decide. */
const DRAG_DECIDES_PX = 110;

/** The decision a drag ends in: right Today, left Someday, up Schedule; null springs back. */
export function dragDecision(dx: number, dy: number): TriageKey | null {
  if (dx > DRAG_DECIDES_PX) return "today";
  if (dx < -DRAG_DECIDES_PX) return "someday";
  if (dy < -DRAG_DECIDES_PX) return "sched";
  return null;
}

/** Opacity of the three stamps while dragging (v4 `bindOat`). */
export function stampOpacity(dx: number, dy: number): { r: number; l: number; u: number } {
  const clip = (v: number) => Math.max(0, Math.min(1, v));
  return { r: clip(dx / 120), l: clip(-dx / 120), u: clip(-dy / 120 - Math.abs(dx) / 200) };
}

/** Progress through a one-at-a-time session. */
export function stackProgress(remaining: number, decided: number): { done: number; total: number; pct: number } {
  const total = remaining + decided;
  return { done: decided, total, pct: total ? (decided / total) * 100 : 100 };
}

/** The day chip a row shows: a day the request is for, or your own deadline. */
export type DayChip = { kind: "wasDue" | "dateOnly" | "due"; date: IsoDate; warn: boolean };
export function dayChipOf(e: InboxEntry, today: IsoDate): DayChip | null {
  if (e.date) return { kind: e.late ? "wasDue" : "dateOnly", date: e.date, warn: e.late };
  if (e.due) return e.due < today ? { kind: "wasDue", date: e.due, warn: true } : { kind: "due", date: e.due, warn: false };
  return null;
}

/** "captured today / yesterday / Dec 16" — which phrasing to use. */
export function capturedPhrase(capturedOn: IsoDate, today: IsoDate): "today" | "yesterday" | "date" {
  const days = daysBetween(capturedOn, today);
  return days <= 0 ? "today" : days === 1 ? "yesterday" : "date";
}
