import { timestampDate } from "@bufbuild/protobuf/wkt";
import { createClient } from "@connectrpc/connect";
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { CalendarService } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { CommitmentsService } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { ReviewService } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import {
  WorkHistoryKind, WorkItemListScope, WorkItemStatus, WorkKind as WireKind, WorkService, WorkTriageState,
  type SessionPolicy, type WorkHistoryEntry, type WorkItem,
} from "@vrooli/proto-types/personal-planner/v1/work/work_pb";

import { transport } from "../../api/client";
import { recordManualActual } from "../../api/focus";
import type { WorkKind, WorkRow } from "../model/items";
import { isoOf, type IsoDate } from "../model/time";
import { useCaptureGoals } from "./capture";
import { commandKey } from "./commandKey";
import { useSourceRefs } from "./sources";
import { workKeys } from "./queryKeys";

/**
 * Work items: the reads every page shares and every command that changes a
 * piece of work. Commands send the revision the owner saw and return an undo
 * that reverses exactly that command on the server.
 */

const work = createClient(WorkService, transport);
const calendar = createClient(CalendarService, transport);
const commitments = createClient(CommitmentsService, transport);
const review = createClient(ReviewService, transport);

/* ------------------------------------------------------------ view model */

export type TriageState = "inbox" | "planned" | "someday" | "dropped";

/** A work item as the UI uses it (one shape for rows, drawers and commands). */
export type WorkRecord = {
  id: string;
  title: string;
  notes: string;
  /** Remaining estimate, or the original one once finished. */
  estimate: number;
  original: number;
  kind?: WorkKind;
  dueDate?: IsoDate;
  goalId?: string;
  revision: bigint;
  readOnly: boolean;
  done: boolean;
  triage: TriageState;
  /** The calendar source row it wears (planner.tasks, app:<id>), named by the server. */
  sourceId: string;
  sourceLabel: string;
  completedAt?: Date;
  /** Day of the latest accepted reservation; open work before today has slipped. */
  latestReserved?: IsoDate;
  steps: { total: number; done: number };
};

const KINDS: ReadonlyArray<readonly [WorkKind, WireKind]> = [["deep", WireKind.DEEP], ["admin", WireKind.ADMIN], ["errand", WireKind.ERRAND], ["other", WireKind.OTHER]];
export const WORK_KINDS: readonly WorkKind[] = KINDS.map(([k]) => k);
const kindOf = (w: WireKind): WorkKind | undefined => KINDS.find(([, x]) => x === w)?.[0];
const wireKind = (k: WorkKind): WireKind => KINDS.find(([x]) => x === k)?.[1] ?? WireKind.UNSPECIFIED;

const TRIAGE: Partial<Record<WorkTriageState, TriageState>> = {
  [WorkTriageState.INBOX]: "inbox", [WorkTriageState.PLANNED]: "planned", [WorkTriageState.SOMEDAY]: "someday", [WorkTriageState.DROPPED]: "dropped",
};

export function workRecordOf(w: WorkItem): WorkRecord {
  const done = w.status === WorkItemStatus.COMPLETE || !!w.completedAt;
  return {
    id: w.id,
    title: w.title,
    notes: w.description,
    estimate: done || w.remainingMinutes <= 0 ? w.originalEstimateMinutes || w.remainingMinutes : w.remainingMinutes,
    original: w.originalEstimateMinutes,
    kind: kindOf(w.kind),
    dueDate: w.dueDate || undefined,
    goalId: w.goalId || undefined,
    revision: w.revision,
    readOnly: w.readOnly,
    done,
    triage: TRIAGE[w.triageState] ?? "planned",
    sourceId: w.calendarSourceId,
    sourceLabel: w.sourceLabel,
    completedAt: w.completedAt ? timestampDate(w.completedAt) : undefined,
    latestReserved: w.latestReservedDate || undefined,
    steps: { total: w.stepsTotal, done: w.stepsDone },
  };
}

/** The fields a command needs about the work it changes. */
export type WorkRef = Pick<WorkRecord, "id" | "title" | "revision" | "estimate">;

/** After a change, every view that projects work (capacity, feed, inbox, goals) reads again. */
export function refreshPlan(client: QueryClient) {
  return client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "health" && !(q.queryKey[0] === "workspace" && q.queryKey[1] === "preferences") });
}

/* ------------------------------------------------------------------ reads */

/** The most work one list read returns; more than this is not a personal plan. */
const LIST_LIMIT = 1000;

/** Open work (inbox, planned), keyed by id. */
export function useActiveWork() {
  return useQuery({
    queryKey: workKeys.active,
    queryFn: async () => new Map((await work.listWorkItems({ scope: WorkItemListScope.ACTIVE, limit: LIST_LIMIT })).workItems.map((w) => [w.id, workRecordOf(w)])),
  });
}

/** Finished work, newest first, for "Done today". */
export function useFinishedWork() {
  return useQuery({
    queryKey: workKeys.finished,
    queryFn: async () => (await work.listWorkItems({ scope: WorkItemListScope.COMPLETED, limit: LIST_LIMIT })).workItems.map(workRecordOf),
  });
}

export type WorkStep = { id: string; title: string; done: boolean };
export type WorkDetail = { record: WorkRecord; steps: WorkStep[] };

export function useWorkDetail(id: string | null) {
  return useQuery({
    queryKey: workKeys.detail(id ?? ""),
    enabled: !!id,
    queryFn: async (): Promise<WorkDetail> => {
      const { workItem, steps } = await work.getWorkItem({ id: id ?? "" });
      if (!workItem) throw new Error("The server returned no work item");
      return { record: workRecordOf(workItem), steps: steps.map((s) => ({ id: s.id, title: s.title, done: s.done })) };
    },
  });
}

export type HistoryKind = "created" | "estimate" | "snoozed" | "rescheduled" | "actual" | "completed" | "reopened" | "dropped" | "restored" | "someday" | "goal" | "edited";
export type HistoryLine = { kind: HistoryKind; at: Date | null; reason: string; from: number; to: number; fromDate: string; toDate: string; goalId: string };

const HISTORY: Partial<Record<WorkHistoryKind, HistoryKind>> = {
  [WorkHistoryKind.CREATED]: "created", [WorkHistoryKind.ESTIMATE_CHANGED]: "estimate", [WorkHistoryKind.SNOOZED]: "snoozed",
  [WorkHistoryKind.RESCHEDULED]: "rescheduled", [WorkHistoryKind.ACTUAL_RECORDED]: "actual", [WorkHistoryKind.COMPLETED]: "completed",
  [WorkHistoryKind.REOPENED]: "reopened", [WorkHistoryKind.DROPPED]: "dropped", [WorkHistoryKind.RESTORED]: "restored",
  [WorkHistoryKind.PUT_OFF_SOMEDAY]: "someday", [WorkHistoryKind.GOAL_CHANGED]: "goal", [WorkHistoryKind.EDITED]: "edited",
};

function historyOf(e: WorkHistoryEntry): HistoryLine | null {
  const kind = HISTORY[e.kind];
  if (!kind) return null;
  return {
    kind, at: e.at ? timestampDate(e.at) : null, reason: e.reason, from: e.previousMinutes, to: e.newMinutes,
    fromDate: e.fromDate, toDate: e.toDate, goalId: e.goalId,
  };
}

/** Newest first. */
export function useWorkHistory(id: string | null) {
  return useQuery({
    queryKey: workKeys.history(id ?? ""),
    enabled: !!id,
    queryFn: async () => (await work.listWorkHistory({ workItemId: id ?? "" })).entries
      .map(historyOf).filter((h): h is HistoryLine => h !== null)
      .sort((a, b) => (b.at?.getTime() ?? 0) - (a.at?.getTime() ?? 0)),
  });
}

export type WorkPromise = { id: string; title: string; to: string; /** Promised date; empty when open-ended. */ due: IsoDate };
const OPEN_PROMISES = new Set(["proposed", "active"]);

/** The promise each piece of work serves (open promises only), keyed by work id. */
export function usePromiseLinks() {
  return useQuery({
    queryKey: workKeys.promises,
    staleTime: 60_000,
    queryFn: async () => {
      const open = (await commitments.listCommitments({})).commitments.filter((c) => OPEN_PROMISES.has(c.state));
      const links = await Promise.all(open.map(async (c) => ({ c, ids: (await commitments.getCommitmentWorkLinks({ commitmentId: c.id })).links?.workItemIds ?? [] })));
      const byWork = new Map<string, WorkPromise>();
      for (const { c, ids } of links) for (const id of ids) byWork.set(id, { id: c.id, title: c.result, to: c.beneficiary, due: c.promisedBoundary });
      return byWork;
    },
  });
}

export type WorkRules = {
  revision: bigint;
  /** Other work this waits for (ids) and outside waits (labels). */
  after: (Prerequisite & { state: string })[];
  policy: SessionRules | null;
  policyRevision: bigint;
};

export function useWorkRules(id: string | null, enabled: boolean) {
  return useQuery({
    queryKey: workKeys.rules(id ?? ""),
    enabled: !!id && enabled,
    queryFn: async (): Promise<WorkRules> => {
      const [prereq, policy] = await Promise.all([
        work.getWorkPrerequisites({ workItemId: id ?? "" }),
        work.getWorkSessionPolicy({ workItemId: id ?? "" }),
      ]);
      return {
        revision: prereq.revision,
        after: prereq.prerequisites.map((p) => {
          const d = p.dependency?.prerequisite;
          return {
            workItemId: d?.case === "workItemId" ? d.value : undefined,
            label: d?.case === "passiveWait" ? d.value.label : undefined,
            lagMinutes: p.dependency?.lagMinutes ?? 0,
            state: p.state,
          };
        }),
        policy: policy.policy ?? null,
        policyRevision: policy.revision,
      };
    },
  });
}

/** History-derived multipliers per kind (10000 = 1×), only where there is enough evidence. */
export function useEstimatePadding() {
  return useQuery({
    queryKey: workKeys.padding,
    staleTime: 5 * 60_000,
    retry: false,
    queryFn: async () => new Map((await review.getEstimatePadding({})).padding?.kinds
      .filter((k) => k.enoughEvidence && k.multiplierBasisPoints > 0n)
      .map((k) => [k.kind, Number(k.multiplierBasisPoints) / 10000] as const) ?? []),
  });
}

/* ------------------------------------------------------------------- rows */

/** Planner's own work source; rows from it show no source chip (v4). */
export const PLANNER_TASKS_SOURCE = "planner.tasks";

export type RowOf = (record: WorkRecord, extra?: Partial<WorkRow>) => WorkRow;

/**
 * Builds the shared row view model (model/items WorkRow) for any work record:
 * goal chip, promise chip, source chip and the Planner-side fields.
 */
export function useWorkRows(): RowOf {
  const goals = useCaptureGoals();
  const sourceRef = useSourceRefs();
  const { data: promises } = usePromiseLinks();
  return useCallback((record, extra = {}) => {
    const src = record.sourceId;
    const goal = record.goalId ? goals.find((g) => g.id === record.goalId) : undefined;
    return {
      id: record.id,
      title: record.title,
      done: record.done,
      estimateMinutes: record.estimate,
      source: src === PLANNER_TASKS_SOURCE ? undefined : sourceRef(src),
      goal: goal ? { id: goal.id, title: goal.title } : undefined,
      promiseTo: promises?.get(record.id)?.to || undefined,
      due: record.dueDate,
      kind: record.kind,
      readOnly: record.readOnly,
      ...extra,
    };
  }, [goals, sourceRef, promises]);
}

/* --------------------------------------------------------------- commands */

export type Undo = () => Promise<void>;
/** Something work waits for: other work, or an outside wait with a label. */
export type Prerequisite = { workItemId?: string; label?: string; lagMinutes: number };
/** How the scheduler may cut the work into sessions. */
export type SessionRules = Omit<SessionPolicy, "$typeName" | "$unknown">;
export type WorkPatch = { title?: string; notes?: string; kind?: WorkKind; goalId?: string; dueDate?: string };
export type SnoozeTarget = { until: IsoDate } | { someday: true };

/** The work drawers and rows change; each returns an undo when the server gave one. */
export type WorkCommands = {
  complete: (w: WorkRef) => Promise<Undo | null>;
  reopen: (w: WorkRef) => Promise<Undo | null>;
  snooze: (w: WorkRef, target: SnoozeTarget) => Promise<Undo | null>;
  drop: (w: WorkRef) => Promise<Undo | null>;
  update: (w: WorkRef, patch: WorkPatch) => Promise<Undo | null>;
  setEstimate: (w: WorkRef, minutes: number) => Promise<Undo | null>;
  setSteps: (w: WorkRef, steps: readonly WorkStep[]) => Promise<void>;
  setStepDone: (workId: string, stepId: string, done: boolean) => Promise<void>;
  /** "It took about": records the owner's actual for finished work. */
  recordTook: (w: WorkRef, minutes: number, on: IsoDate) => Promise<void>;
  setPrerequisites: (workId: string, revision: bigint, after: readonly Prerequisite[]) => Promise<void>;
  setSessionPolicy: (workId: string, revision: bigint, policy: SessionRules | null) => Promise<void>;
};

export function useWorkCommands(): WorkCommands {
  const client = useQueryClient();
  return useMemo(() => {
    const undoOf = (token: string): Undo | null => (token ? async () => { await work.undoWorkCommand({ undoToken: token }); await refreshPlan(client); } : null);
    const run = async (send: () => Promise<{ undoToken: string }>) => {
      try {
        return undoOf((await send()).undoToken);
      } finally {
        await refreshPlan(client);
      }
    };
    return {
      complete: (w) => run(() => work.completeWork({ id: w.id, expectedRevision: w.revision })),
      reopen: (w) => run(() => work.reopenWork({ id: w.id, expectedRevision: w.revision })),
      snooze: (w, target) => run(() => work.snoozeWork({
        id: w.id, expectedRevision: w.revision, reason: "",
        target: "someday" in target ? { case: "someday", value: true } : { case: "untilDate", value: target.until },
      })),
      drop: (w) => run(() => work.dropWork({ id: w.id, expectedRevision: w.revision })),
      update: (w, p) => run(() => work.updateWorkItem({
        id: w.id, expectedRevision: w.revision,
        title: p.title, description: p.notes, kind: p.kind === undefined ? undefined : wireKind(p.kind), goalId: p.goalId, dueDate: p.dueDate,
      })),
      setEstimate: (w, minutes) => run(() => work.setWorkEstimate({ id: w.id, expectedRevision: w.revision, remainingMinutes: minutes, reason: "" })),
      setSteps: async (w, steps) => {
        try {
          await work.replaceWorkSteps({ workItemId: w.id, expectedRevision: w.revision, steps: steps.map((s) => ({ id: s.id, title: s.title, done: s.done })) });
        } finally {
          await refreshPlan(client);
        }
      },
      setStepDone: async (workId, stepId, done) => {
        try {
          await work.setWorkStepDone({ workItemId: workId, stepId, done });
        } finally {
          await refreshPlan(client);
        }
      },
      recordTook: async (w, minutes, on) => {
        await recordManualActual({ workItemId: w.id, title: w.title, localDate: on, reportedMinutes: minutes, idempotencyKey: commandKey("took") });
        await refreshPlan(client);
      },
      setPrerequisites: async (workId, revision, after) => {
        try {
          await work.setWorkPrerequisites({
            workItemId: workId, expectedRevision: revision, idempotencyKey: commandKey("prereq"),
            prerequisites: after.map((a) => ({
              lagMinutes: a.lagMinutes,
              prerequisite: a.workItemId
                ? { case: "workItemId" as const, value: a.workItemId }
                : { case: "passiveWait" as const, value: { label: a.label ?? "", releaseEarliest: "", releaseLatest: "" } },
            })),
          });
        } finally {
          await client.invalidateQueries({ queryKey: workKeys.rules(workId) });
        }
      },
      setSessionPolicy: async (workId, revision, policy) => {
        try {
          await work.setWorkSessionPolicy({
            workItemId: workId, expectedRevision: revision,
            change: policy ? { case: "policy", value: policy } : { case: "clear", value: true },
          });
        } finally {
          await client.invalidateQueries({ queryKey: workKeys.rules(workId) });
        }
      },
    };
  }, [client]);
}

/* ------------------------------------------------------------- placement */

export type Reservation = { allocationId: string; revision: bigint; date: IsoDate; start?: number; minutes: number };

/** Moves, places and cancels reserved time for work, each with an undo. */
export function usePlacementCommands() {
  const client = useQueryClient();
  const move = useCallback(async (r: Reservation, to: { date: IsoDate; start: number }) => {
    const { allocations } = await calendar.changeAllocation({
      allocationId: r.allocationId, expectedRevision: r.revision, idempotencyKey: commandKey("move"),
      change: { case: "move", value: { localDate: to.date, startMinutes: to.start } },
    });
    return allocations.find((a) => a.id === r.allocationId);
  }, []);

  return useMemo(() => ({
    /**
     * Moves reservations; undo moves each back where it was.
     */
    moveAll: async (moves: readonly { from: Reservation; to: { date: IsoDate; start: number } }[]): Promise<Undo> => {
      const done: { from: Reservation; revision: bigint }[] = [];
      try {
        for (const m of moves) {
          const moved = await move(m.from, m.to);
          done.push({ from: m.from, revision: moved?.revision ?? m.from.revision + 1n });
        }
      } finally {
        await refreshPlan(client);
      }
      return async () => {
        for (const d of done) await move({ ...d.from, revision: d.revision }, { date: d.from.date, start: d.from.start ?? 0 });
        await refreshPlan(client);
      };
    },
    /**
     * Gives work a time today. Work booked "any time" today is split into a
     * timed block; unbooked work gets a new block. Undo restores the before.
     */
    placeAt: async (w: WorkRef, at: { date: IsoDate; start: number }, anyTime: Reservation | null): Promise<Undo> => {
      try {
        if (anyTime) {
          const { allocations } = await calendar.changeAllocation({
            allocationId: anyTime.allocationId, expectedRevision: anyTime.revision, idempotencyKey: commandKey("fill"),
            change: { case: "split", value: { localDate: at.date, startMinutes: at.start, durationMinutes: anyTime.minutes, setupMinutes: 0 } },
          });
          const part = allocations.find((a) => a.id !== anyTime.allocationId);
          return async () => {
            if (part) await calendar.changeAllocation({ allocationId: part.id, expectedRevision: part.revision, idempotencyKey: commandKey("unfill"), change: { case: "cancel", value: {} } });
            await calendar.createAllocation({ workItemId: w.id, localDate: anyTime.date, startMinutes: 0, durationMinutes: anyTime.minutes, dated: true, idempotencyKey: commandKey("refill") });
            await refreshPlan(client);
          };
        }
        const { allocation } = await calendar.createAllocation({
          workItemId: w.id, localDate: at.date, startMinutes: at.start, durationMinutes: w.estimate, dated: false, idempotencyKey: commandKey("fill"),
        });
        return async () => {
          if (allocation) await calendar.changeAllocation({ allocationId: allocation.id, expectedRevision: allocation.revision, idempotencyKey: commandKey("unfill"), change: { case: "cancel", value: {} } });
          await refreshPlan(client);
        };
      } finally {
        await refreshPlan(client);
      }
    },
    /** The engine's best open start today for each piece of work, in order, without overlaps. */
    suggestToday: async (items: readonly { workItemId: string; minutes: number }[], today: IsoDate, now: number) => {
      const { suggestions } = await calendar.suggestSlots({
        items: items.map((i) => ({ workItemId: i.workItemId, durationMinutes: i.minutes })),
        fromLocalDate: today, startMinutes: now, horizonDays: 1, limit: 1,
      });
      return suggestions.map((s) => s.slots.find((slot) => slot.localDate === today) ?? null);
    },
  }), [client, move]);
}

/** Today's date as the browser sees it, for actuals recorded "today". */
export const browserToday = () => isoOf(new Date());
