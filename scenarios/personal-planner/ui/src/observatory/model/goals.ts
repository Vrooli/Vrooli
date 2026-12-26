import { addDays, daysBetween, type IsoDate } from "./time";

/**
 * Goal view models and the pure geometry the Goals pages draw. Every figure
 * (progress, likely and cautious dates, days early, week minutes) comes from
 * the server's goal outlook; this file only shapes and places them.
 */

/** Server outlook states (GoalOutlook.state). */
export type OutlookState = "on_track" | "at_risk" | "no_target" | "unknown" | "finished";
/** What the landing date is measured from (GoalOutlook.basis). */
export type OutlookBasis = "hours" | "milestones" | "none";

export type MilestoneState = "done" | "cur" | "";
export type MilestoneView = { id: string; title: string; due?: IsoDate; state: MilestoneState };

export type Outlook = {
  state: OutlookState;
  basis: OutlookBasis;
  paceMinutes: number;
  remainingMinutes: number;
  /** Open linked work with no estimate; outside the dates. */
  unestimated: number;
  remainingMilestones: number;
  weeksRemaining: number;
  likely?: IsoDate;
  cautious?: IsoDate;
  target?: IsoDate;
  /** Positive = early, negative = late. */
  daysEarly: number;
  weekMinutes: number;
  weekFinished: number;
  asOf: IsoDate;
};

/** How a goal measures progress on its card. `pct` is the engine's whole percent. */
export type Progress =
  | { kind: "hours"; doneMinutes: number; totalMinutes: number; pct: number }
  | { kind: "milestones"; done: number; total: number; pct: number }
  | { kind: "percent"; pct: number };

export type GoalView = {
  id: string;
  title: string;
  why: string;
  /** CSS colour value for the goal. */
  color: string;
  target?: IsoDate;
  paceMinutes: number;
  revision: bigint;
  progress: Progress;
  milestones: MilestoneView[];
  outlook: Outlook | null;
};

export type FinishedGoal = { id: string; title: string; finished: IsoDate; varianceDays?: number; lesson: string };

/** Milestone states for the bar notches and timeline: done, the first open one is current. */
export function milestoneStates(list: readonly { id: string; title: string; due?: IsoDate; done: boolean }[]): MilestoneView[] {
  const current = list.findIndex((m) => !m.done);
  return list.map((m, i) => ({ id: m.id, title: m.title, due: m.due, state: m.done ? "done" : i === current ? "cur" : "" }));
}

/** Notch positions along the progress bar (v4: one between each pair of milestones). */
export function notches(milestones: readonly MilestoneView[]): { left: number; state: MilestoneState }[] {
  const n = milestones.length;
  return milestones.slice(0, -1).map((m, k) => ({ left: ((k + 1) / n) * 100, state: m.state }));
}

/** Whole percent from basis points (0–10000), clamped. */
export const pctOf = (basisPoints: number) => Math.max(0, Math.min(100, Math.round(basisPoints / 100)));

/** Hours shown on a card: whole hours below 10 keep one decimal when it matters ("2.5"), otherwise whole. */
export function hoursFigure(minutes: number): number {
  const h = minutes / 60;
  return h < 10 && Math.round(h) !== h ? Math.round(h * 10) / 10 : Math.round(h);
}

/**
 * How late a goal is, in the coarse words v4 uses: "about a week" for five to
 * nine days, whole weeks after that, days below.
 */
export type Lateness = { unit: "days"; n: number } | { unit: "week" } | { unit: "weeks"; n: number };
export function latenessOf(daysLate: number): Lateness {
  const d = Math.max(1, Math.round(daysLate));
  if (d < 5) return { unit: "days", n: d };
  if (d < 10) return { unit: "week" };
  return { unit: "weeks", n: Math.round(d / 7) };
}

/** The landing timeline: today on the left, past the later of cautious and target. */
export type LandingLine = {
  late: boolean;
  /** Percent positions along the track. */
  likely: number;
  cautious: number;
  target: number | null;
  months: { date: IsoDate; left: number }[];
};

/** v4 adds this share of the span after the last mark so nothing sits on the edge. */
const LAND_TAIL = 0.08;

export function landingLine({ today, likely, cautious, target, daysEarly }: { today: IsoDate; likely: IsoDate; cautious: IsoDate; target?: IsoDate; daysEarly: number }): LandingLine {
  const last = target && target > cautious ? target : cautious;
  const span = Math.max(1, daysBetween(today, last));
  const total = span * (1 + LAND_TAIL);
  const x = (d: IsoDate) => Math.round((daysBetween(today, d) / total) * 10000) / 100;
  const months: { date: IsoDate; left: number }[] = [];
  const endDate = addDays(today, Math.ceil(total));
  for (let m = firstOfNextMonth(today); m < endDate; m = firstOfNextMonth(m)) months.push({ date: m, left: x(m) });
  return { late: daysEarly < 0, likely: x(likely), cautious: x(cautious), target: target ? x(target) : null, months };
}

function firstOfNextMonth(d: IsoDate): IsoDate {
  const y = Number(d.slice(0, 4));
  const m = Number(d.slice(5, 7));
  return m === 12 ? `${y + 1}-01-01` : `${y}-${String(m + 1).padStart(2, "0")}-01`;
}

/** Pace slider bounds in hours a week (v4: 1–14), widened to include the stored pace. */
export function paceRange(paceMinutes: number): { min: number; max: number } {
  return { min: 1, max: Math.max(14, Math.ceil(paceMinutes / 60)) };
}

/** Theme tokens a new goal can take, in the order v4 assigns them. */
export const GOAL_COLORS = ["src-tasks", "src-portfolio", "src-health", "src-content", "src-personal", "src-nooch", "src-work", "src-family"] as const;

/** The first colour no active goal uses; cycles once every colour is taken. */
export function nextGoalColor(used: readonly string[]): string {
  return GOAL_COLORS.find((c) => !used.includes(`var(--${c})`)) ?? GOAL_COLORS[used.length % GOAL_COLORS.length] ?? GOAL_COLORS[0];
}
