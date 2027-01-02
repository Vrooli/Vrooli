import { createClient } from "@connectrpc/connect";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { CalendarService } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { FocusService } from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";
import { ReviewService, type WeeklySummary } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import { WorkService } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";

import { transport } from "../../api/client";
import type { Move } from "../model/closeDay";
import type { OutlookState } from "../model/goals";
import type { WorkKind } from "../model/items";
import type { CapacityDay, DonutPart, KindRow, TrendPoint, WeekDay } from "../model/review";
import { addDays, type IsoDate } from "../model/time";
import { commandKey } from "./commandKey";
import { goalColor } from "./goals";
import { refreshPlan, type Undo } from "./work";
import { reviewKeys } from "./queryKeys";

/**
 * Review: the week as the review engine summarises it, estimate ratios by
 * kind, the padding offer, next week's capacity and top three, and closing
 * the day. Every figure is the engine's; this file only reshapes it.
 */

const review = createClient(ReviewService, transport);
const calendar = createClient(CalendarService, transport);
const focus = createClient(FocusService, transport);
const work = createClient(WorkService, transport);

/* ----------------------------------------------------------------- week */

/** Colours for time on work with no goal, by kind, and for time on no work at all (v4 donut). */
export const KIND_COLOR: Record<WorkKind | "unattributed", string> = {
  deep: "var(--src-work)",
  admin: "var(--src-agent)",
  errand: "var(--src-nooch)",
  other: "var(--src-train)",
  unattributed: "var(--src-routine)",
};
const KINDS: readonly WorkKind[] = ["deep", "admin", "errand", "other"];
const kindOf = (k: string): WorkKind => KINDS.find((x) => x === k) ?? "other";

export type WeekGoal = { id: string; title: string; color: string; minutes: number; state: OutlookState; daysEarly: number };
/** A slice of "Where the time went": a goal (titled), a kind of unlinked work, or unattributed time. */
export type TimePart = DonutPart & ({ type: "goal"; title: string } | { type: "kind"; kind: WorkKind } | { type: "unattributed" });

export type WeekReview = {
  start: IsoDate;
  days: WeekDay[];
  planDonePct: number;
  averageMinutes: number;
  overDays: number;
  parts: TimePart[];
  goals: WeekGoal[];
};

const STATES: readonly OutlookState[] = ["on_track", "at_risk", "no_target", "unknown", "finished"];

export function weekReviewOf(s: WeeklySummary): WeekReview {
  const days = s.days
    .filter((d) => d.dayState !== "future")
    .map((d): WeekDay => ({ date: d.localDate, planned: Number(d.plannedMinutes), focus: Number(d.focusMinutes), logged: Number(d.loggedMinutes), today: d.dayState === "today" }));
  const parts: TimePart[] = [
    ...s.goalTime.map((g): TimePart => ({ type: "goal", key: `goal:${g.goalId}`, title: g.title, minutes: Number(g.minutes), color: goalColor(g.colorToken) })),
    ...s.unlinkedTime.map((k): TimePart => ({ type: "kind", key: `kind:${k.kind}`, kind: kindOf(k.kind), minutes: Number(k.minutes), color: KIND_COLOR[kindOf(k.kind)] })),
    { type: "unattributed" as const, key: "unattributed", minutes: Number(s.unattributedMinutes), color: KIND_COLOR.unattributed },
  ].filter((p) => p.minutes > 0);
  return {
    start: s.weekStartLocalDate,
    days,
    planDonePct: Math.round(Number(s.planDoneBasisPoints) / 100),
    averageMinutes: Number(s.averageRecordedMinutesPerDay),
    overDays: Number(s.overPlanDayCount),
    parts,
    goals: s.goalTime.map((g) => ({
      id: g.goalId, title: g.title, color: goalColor(g.colorToken), minutes: Number(g.minutes),
      state: STATES.find((x) => x === g.outlookState) ?? "unknown", daysEarly: Number(g.daysEarly),
    })),
  };
}

/** The review engine's summary of a workspace week (Monday start date). */
export function useWeekReview(weekStart: IsoDate) {
  return useQuery({
    queryKey: reviewKeys.week(weekStart),
    queryFn: async () => {
      const { summary } = await review.getWeeklySummary({ weekStartLocalDate: weekStart });
      if (!summary) throw new Error("The server returned no weekly summary");
      return weekReviewOf(summary);
    },
  });
}

/** The capacity engine's figures for each day of a range, as Review adds them up. */
export function useCapacityDays(from: IsoDate, to: IsoDate) {
  return useQuery({
    queryKey: reviewKeys.capacity(from, to),
    queryFn: async () => (await calendar.listDayCapacity({ startLocalDate: from, endLocalDate: to })).days.map((d): CapacityDay => {
      const w = d.wholeDay;
      return {
        date: d.localDate,
        dayOff: d.dayOff,
        hours: (w?.availabilityMinutes ?? 0) - (w?.protectedMinutes ?? 0),
        busy: w?.fixedBusyMinutes ?? 0,
        buffer: w?.reserveMinutes ?? 0,
        toPlan: w?.allocatableBudgetMinutes ?? 0,
        planned: w?.plannedOccupancyMinutes ?? 0,
      };
    }),
  });
}

/* ------------------------------------------------------------ priorities */

export type Priority = { kind: "work" | "goal"; id: string; title: string };
export type WeekPriorities = { week: IsoDate; items: Priority[]; revision: bigint };
export const MAX_PRIORITIES = 3;

/** The week's top three (D6), for any date in that week. */
export function useWeeklyPriorities(date: IsoDate) {
  const client = useQueryClient();
  const query = useQuery({
    queryKey: reviewKeys.priorities(date),
    queryFn: async (): Promise<WeekPriorities> => {
      const { priorities } = await review.getWeeklyPriorities({ localDate: date });
      return {
        week: priorities?.weekStartLocalDate ?? date,
        items: (priorities?.items ?? []).map((p) => ({ kind: p.kind === "goal" ? "goal" : "work", id: p.id, title: p.title })),
        revision: priorities?.revision ?? 0n,
      };
    },
  });
  const save = async (items: readonly Priority[], revision: bigint) => {
    try {
      await review.setWeeklyPriorities({ localDate: date, items: items.map((p) => ({ kind: p.kind, id: p.id, title: "" })), expectedRevision: revision });
    } finally {
      await client.invalidateQueries({ queryKey: reviewKeys.root });
    }
  };
  return { ...query, save };
}

/* ------------------------------------------------------------- estimates */

export type PadOffer = { kind: WorkKind; multiplier: number };
export type Estimates = {
  tolerance: number;
  rows: KindRow[];
  trend: TrendPoint[];
  withinPct: number | null;
  /** Kinds with enough history that usually finish quicker than planned. */
  quicker: WorkKind[];
  offer: PadOffer | null;
};

const ROW_ORDER: readonly WorkKind[] = ["deep", "admin", "errand", "other"];

export function useEstimates() {
  return useQuery({
    queryKey: reviewKeys.estimates,
    queryFn: async (): Promise<Estimates> => {
      const r = await review.listEstimateRatios({ weeks: 0 });
      const tolerance = Number(r.toleranceBasisPoints) / 10000;
      const rows = r.kinds
        .filter((k) => k.count > 0)
        .map((k): KindRow => ({
          kind: kindOf(k.kind), count: k.count, median: k.medianRatio, lower: k.lowerQuartileRatio, upper: k.upperQuartileRatio,
          ratios: r.ratios.filter((x) => x.kind === k.kind).map((x) => ({ id: x.workItemId, title: x.title, ratio: x.ratio })),
        }))
        .sort((a, b) => ROW_ORDER.indexOf(a.kind as WorkKind) - ROW_ORDER.indexOf(b.kind as WorkKind));
      const offer = r.offer && r.offer.kind && !r.offer.enabled && r.offer.enoughEvidence
        ? { kind: kindOf(r.offer.kind), multiplier: Number(r.offer.multiplierBasisPoints) / 10000 }
        : null;
      return {
        tolerance,
        rows,
        trend: r.weeks.filter((w) => w.sampleCount > 0).map((w) => ({ week: w.weekStartLocalDate, pct: Math.round(Number(w.withinBasisPoints) / 100) })),
        withinPct: r.sampleCount > 0 ? Math.round(Number(r.withinBasisPoints) / 100) : null,
        quicker: r.kinds.filter((k) => k.enoughEvidence && k.medianRatio < 1 - tolerance).map((k) => kindOf(k.kind)),
        offer,
      };
    },
  });
}

type PaddingChoice = { kind: WorkKind; enabled?: boolean; dismissOffer?: boolean };

/** One padding save at the revision the server holds now, then fresh estimates and padding everywhere. */
function usePaddingSave() {
  const client = useQueryClient();
  return useMemo(() => async (choice: PaddingChoice) => {
    const { padding } = await review.getEstimatePadding({});
    await review.setEstimatePadding({ choices: [choice], expectedRevision: padding?.revision ?? 0n });
    await client.invalidateQueries({ predicate: (q) => q.queryKey[0] === "review" || (q.queryKey[0] === "work" && q.queryKey[1] === "padding") });
  }, [client]);
}

/** Switches estimate padding for one kind on; the undo switches it back off. */
export function useAcceptPadding() {
  const save = usePaddingSave();
  return useMemo(() => async (kind: WorkKind): Promise<Undo> => {
    await save({ kind, enabled: true });
    return () => save({ kind, enabled: false });
  }, [save]);
}

/** "Not now": the server stops offering padding for the kind until a later day's work brings new evidence. */
export function useDismissPaddingOffer() {
  const save = usePaddingSave();
  return useMemo(() => (kind: WorkKind) => save({ kind, dismissOffer: true }), [save]);
}

/* --------------------------------------------------------- close the day */

/** Focus-session minutes recorded on each piece of work on a day. */
export function useFocusMinutes(date: IsoDate) {
  return useQuery({
    queryKey: reviewKeys.focusToday(date),
    queryFn: async () => {
      const byWork = new Map<string, number>();
      for (const a of (await focus.listActuals({ localDate: date })).actuals) {
        if (a.workItemId && a.sessionId) byWork.set(a.workItemId, (byWork.get(a.workItemId) ?? 0) + Number(a.reportedMinutes));
      }
      return byWork;
    },
  });
}

/** Sends the day's moves, then records the day as closed with its optional line. */
export function useCloseDay() {
  const client = useQueryClient();
  return async (date: IsoDate, moves: readonly Move[], note: string) => {
    try {
      for (const m of moves) {
        if (m.kind === "carry") {
          // No start: the server puts timed work in the target day's first open slot.
          await calendar.carryForwardAllocation({ allocationId: m.item.allocationId, targetLocalDate: m.date, reasonCode: m.reason });
        } else if (m.kind === "inbox") {
          await calendar.changeAllocation({ allocationId: m.item.allocationId, expectedRevision: m.item.revision, idempotencyKey: commandKey("inbox"), change: { case: "cancel", value: {} } });
        } else {
          await work.dropWork({ id: m.item.workItemId, expectedRevision: m.item.workRevision });
        }
      }
      await review.closeDay({ localDate: date, reflectionText: note.trim() });
    } finally {
      await refreshPlan(client);
    }
    const { days } = await calendar.listDayCapacity({ startLocalDate: addDays(date, 1), endLocalDate: addDays(date, 1) });
    const tomorrow = days[0];
    return tomorrow?.wholeDay ? tomorrow.wholeDay.safeSpareMinutes - tomorrow.overByMinutes : null;
  };
}
