import { createClient } from "@connectrpc/connect";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { CommitmentsService, type Commitment, type CommitmentRevision } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { GoalsService, type Goal, type GoalOutlook, type GoalOutlookMove } from "@vrooli/proto-types/personal-planner/v1/goals/goals_pb";

import { transport } from "../../api/client";
import { milestoneStates, pctOf, type FinishedGoal, type GoalView, type Outlook, type OutlookBasis, type OutlookState, type Progress } from "../model/goals";
import { isoOf, type IsoDate } from "../model/time";
import { refreshPlan, useActiveWork, useFinishedWork, useWorkRows, type Undo, type WorkRecord } from "./work";
import { goalKeys } from "./queryKeys";

/**
 * Goals, their landing outlooks, and promises to people. The goals engine
 * owns progress, pace, likely and cautious dates and why they moved; this
 * adapter only reshapes its answers into the Goals view models.
 */

const goals = createClient(GoalsService, transport);
const commitments = createClient(CommitmentsService, transport);

/* ------------------------------------------------------------- outlooks */

const STATES: readonly OutlookState[] = ["on_track", "at_risk", "no_target", "unknown", "finished"];
const BASES: readonly OutlookBasis[] = ["hours", "milestones", "none"];
const oneOf = <T extends string>(list: readonly T[], v: string, fallback: T): T => list.find((x) => x === v) ?? fallback;

export function outlookOf(o: GoalOutlook): Outlook {
  return {
    state: oneOf(STATES, o.state, "unknown"),
    basis: oneOf(BASES, o.basis, "none"),
    paceMinutes: Number(o.paceMinutesPerWeek),
    remainingMinutes: Number(o.remainingMinutes),
    unestimated: Number(o.unestimatedWorkCount),
    remainingMilestones: Number(o.remainingMilestones),
    weeksRemaining: o.weeksRemaining,
    likely: o.likelyFinish || undefined,
    cautious: o.cautiousFinish || undefined,
    target: o.targetDate || undefined,
    daysEarly: Number(o.daysEarly),
    weekMinutes: Number(o.weekMinutes),
    weekFinished: Number(o.weekFinishedCount),
    asOf: o.asOfLocalDate,
  };
}

/** Why the landing moved (GoalOutlookMove.reason). */
export type MoveReason =
  | "started" | "pace_changed" | "target_moved" | "scope_added" | "estimate_changed" | "finished_over" | "finished_under"
  | "slow_week" | "fast_week" | "milestone_late" | "milestone_early";
const MOVE_REASONS: readonly MoveReason[] = [
  "started", "pace_changed", "target_moved", "scope_added", "estimate_changed", "finished_over", "finished_under",
  "slow_week", "fast_week", "milestone_late", "milestone_early",
];
export type OutlookMove = {
  date: IsoDate;
  reason: MoveReason;
  subject: string;
  shiftDays: number;
  from?: IsoDate;
  to?: IsoDate;
  fromMinutes: number;
  toMinutes: number;
  fromTarget?: IsoDate;
  toTarget?: IsoDate;
};

const moveOf = (m: GoalOutlookMove): OutlookMove => ({
  date: m.localDate,
  reason: oneOf(MOVE_REASONS, m.reason, "started"),
  subject: m.subject,
  shiftDays: m.shiftDays,
  from: m.previousFinish || undefined,
  to: m.finish || undefined,
  fromMinutes: Number(m.previousMinutes),
  toMinutes: Number(m.minutes),
  fromTarget: m.previousTargetDate || undefined,
  toTarget: m.targetDate || undefined,
});

/* ---------------------------------------------------------------- goals */

function progressOf(g: Goal, milestones: { done: boolean }[]): Progress {
  const pct = pctOf(Number(g.progressBasisPoints ?? 0n));
  if (g.progressMethod === "hours") return { kind: "hours", doneMinutes: Number(g.doneMinutes), totalMinutes: Number(g.totalMinutes), pct };
  if (g.progressMethod === "milestones" && milestones.length) return { kind: "milestones", done: milestones.filter((m) => m.done).length, total: milestones.length, pct };
  return { kind: "percent", pct };
}

const MILESTONE_DONE = "complete";

/** A goal's theme token ("src-tasks") as a CSS colour; unset goals use Planner's own. */
export const goalColor = (token: string) => `var(--${token || "src-tasks"})`;

export type GoalsOverview = { active: GoalView[]; finished: FinishedGoal[] };

const compareBig = (a: bigint, b: bigint) => (a < b ? -1 : a > b ? 1 : 0);

/** Every active goal with its milestones and outlook, plus finished goals newest first. */
export function useGoalsOverview() {
  return useQuery({
    queryKey: goalKeys.overview,
    queryFn: async (): Promise<GoalsOverview> => {
      const [{ goals: list }, { outlooks }] = await Promise.all([goals.listGoals({}), goals.listGoalOutlooks({})]);
      const byGoal = new Map(outlooks.map((o) => [o.goalId, outlookOf(o)]));
      // The server lists by last update; cards keep the order goals were made in (then by target), so editing one never reshuffles the page.
      const active = list
        .filter((g) => g.status === "active")
        .sort((a, b) => compareBig(a.createdAtUnixSeconds, b.createdAtUnixSeconds) || (a.targetDate || "9999").localeCompare(b.targetDate || "9999"));
      const withMilestones = await Promise.all(active.map(async (g) => ({
        g,
        milestones: (await goals.listMilestones({ goalId: g.id })).milestones
          .map((m) => ({ id: m.id, title: m.title, due: m.dueDate || undefined, done: m.status === MILESTONE_DONE }))
          .sort((a, b) => (a.due ?? "9999").localeCompare(b.due ?? "9999")),
      })));
      return {
        active: withMilestones.map(({ g, milestones }): GoalView => ({
          id: g.id,
          title: g.title,
          why: g.purpose,
          color: goalColor(g.colorToken),
          target: g.targetDate || undefined,
          paceMinutes: Number(g.paceMinutesPerWeek),
          revision: g.revision,
          progress: progressOf(g, milestones),
          milestones: milestoneStates(milestones),
          outlook: byGoal.get(g.id) ?? null,
        })),
        finished: list
          .filter((g) => g.status === "complete")
          .map((g): FinishedGoal => ({
            id: g.id, title: g.title, finished: g.completedDate, lesson: g.lesson,
            varianceDays: g.finishVarianceDays === undefined ? undefined : Number(g.finishVarianceDays),
          }))
          .sort((a, b) => b.finished.localeCompare(a.finished)),
      };
    },
  });
}

/**
 * The server's landing for one goal with why it moved; with `pace` set, a
 * preview at that pace ("Try a different pace") that saves nothing.
 */
export function useGoalOutlook(id: string, paceMinutes: number | null) {
  return useQuery({
    queryKey: goalKeys.outlook(id, paceMinutes),
    enabled: !!id,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const { outlook } = await goals.getGoalOutlook({ goalId: id, paceMinutesPerWeek: paceMinutes === null ? undefined : BigInt(paceMinutes) });
      if (!outlook) throw new Error("The server returned no outlook");
      return { outlook: outlookOf(outlook), moves: outlook.moves.map(moveOf) };
    },
  });
}

/** Saves a goal's weekly pace; the undo restores the previous pace. */
export function useSetPace() {
  const client = useQueryClient();
  return useMemo(() => {
    const save = async (id: string, revision: bigint, minutes: number) => {
      const { goal } = await goals.updateGoal({ id, expectedRevision: revision, paceMinutesPerWeek: BigInt(minutes) });
      await refreshPlan(client);
      return goal?.revision ?? revision + 1n;
    };
    return async (goal: Pick<GoalView, "id" | "revision" | "paceMinutes">, minutes: number): Promise<Undo> => {
      const revision = await save(goal.id, goal.revision, minutes);
      return async () => { await save(goal.id, revision, goal.paceMinutes); };
    };
  }, [client]);
}

/** Work filed under a goal, open first then finished, as shared rows. */
export function useLinkedWork(goalId: string) {
  const active = useActiveWork();
  const finished = useFinishedWork();
  const rowOf = useWorkRows();
  return useMemo(() => {
    const mine = (r: WorkRecord) => r.goalId === goalId && r.triage !== "dropped";
    const records = [...(active.data?.values() ?? [])].filter(mine).concat((finished.data ?? []).filter(mine));
    return { items: records.map((record) => ({ record, row: rowOf(record) })), loading: active.isLoading || finished.isLoading };
  }, [active, finished, rowOf, goalId]);
}

/* ------------------------------------------------------------- promises */

export type PromiseStatus = "onTrack" | "revised" | "sourceChanged";
export type PromiseLine =
  | { kind: "promised"; on: IsoDate; due: IsoDate }
  | { kind: "accepted"; on: IsoDate; due: IsoDate }
  | { kind: "moved"; on: IsoDate; due: IsoDate; reason: string }
  | { kind: "kept"; on: IsoDate; due: IsoDate };
export type Upstream = { kind: "changed" | "withdrawn" | "omitted"; date?: IsoDate };
export type PromiseView = {
  id: string;
  title: string;
  to: string;
  due: IsoDate;
  goalId?: string;
  revision: bigint;
  status: PromiseStatus;
  upstream: Upstream | null;
  history: PromiseLine[];
};

const OPEN = new Set(["proposed", "active"]);
const UPSTREAM: readonly Upstream["kind"][] = ["changed", "withdrawn", "omitted"];
const dayOf = (unixSeconds: bigint) => isoOf(new Date(Number(unixSeconds) * 1000));

/** History lines from the revision record, oldest first: the promise, then each move or keep. */
export function promiseHistory(c: Pick<Commitment, "portfolioRef">, revisions: readonly Pick<CommitmentRevision, "promisedBoundary" | "reason" | "createdAtUnixSeconds" | "revision">[]): PromiseLine[] {
  const sorted = [...revisions].sort((a, b) => Number(a.revision - b.revision));
  return sorted.map((r, i): PromiseLine => {
    const on = dayOf(r.createdAtUnixSeconds);
    const previous = sorted[i - 1];
    if (!previous) return c.portfolioRef ? { kind: "accepted", on, due: r.promisedBoundary } : { kind: "promised", on, due: r.promisedBoundary };
    return r.promisedBoundary === previous.promisedBoundary
      ? { kind: "kept", on, due: r.promisedBoundary }
      : { kind: "moved", on, due: r.promisedBoundary, reason: r.reason };
  });
}

export function promiseOf(c: Commitment, revisions: readonly CommitmentRevision[]): PromiseView {
  const history = promiseHistory(c, revisions);
  const upstream = c.upstream ? { kind: oneOf(UPSTREAM, c.upstream.kind, "changed"), date: c.upstream.boundary || undefined } : null;
  return {
    id: c.id, title: c.result, to: c.beneficiary, due: c.promisedBoundary, goalId: c.goalId || undefined, revision: c.revision,
    status: upstream ? "sourceChanged" : history.some((h) => h.kind === "moved") ? "revised" : "onTrack",
    upstream,
    history,
  };
}

/** Open promises to people, with their history, soonest first. */
export function usePromises() {
  return useQuery({
    queryKey: goalKeys.promises,
    queryFn: async () => {
      const open = (await commitments.listCommitments({})).commitments.filter((c) => OPEN.has(c.state));
      const views = await Promise.all(open.map(async (c) => promiseOf(c, (await commitments.listCommitmentRevisions({ commitmentId: c.id })).revisions)));
      return views.sort((a, b) => (a.due || "9999").localeCompare(b.due || "9999"));
    },
  });
}

/** Answers "Source changed": take Portfolio's date, or keep the promised one. */
export function useResolveUpstream() {
  const client = useQueryClient();
  return async (p: Pick<PromiseView, "id" | "revision">, choice: "accept" | "keep") => {
    try {
      await commitments.resolveUpstreamChange({ id: p.id, choice, expectedRevision: p.revision });
    } finally {
      await refreshPlan(client);
    }
  };
}

/* ------------------------------------------------------------- new goal */

export type NewGoal = { title: string; why: string; target?: IsoDate; paceMinutes: number; colorToken: string };
/** New goals measure hours on linked work (D7), so the outlook can date them. */
const NEW_GOAL_METHOD = "hours";
const FULL = 10000n;

export function useCreateGoal() {
  const client = useQueryClient();
  return async (g: NewGoal) => {
    const { goal } = await goals.createGoal({
      title: g.title.trim(), purpose: g.why.trim(), progressMethod: NEW_GOAL_METHOD, targetBasisPoints: FULL,
      targetDate: g.target ?? "", paceMinutesPerWeek: BigInt(g.paceMinutes), colorToken: g.colorToken,
    });
    await refreshPlan(client);
    return goal?.id ?? null;
  };
}
