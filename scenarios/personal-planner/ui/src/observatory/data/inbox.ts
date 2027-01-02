import { timestampDate } from "@bufbuild/protobuf/wkt";
import { createClient } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { CalendarService } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import {
  InboxItemKind, InboxService, InboxView, TriageAction, type AffectedBlock, type InboxItem, type ListInboxResponse, type PortfolioChange, type ReservationReview,
} from "@vrooli/proto-types/personal-planner/v1/inbox/inbox_pb";

import { transport } from "../../api/client";
import {
  CHANGE_KINDS, REVIEW_REASONS, type HeldTime, type InboxEntry, type InboxItemKind as Kind, type PlanBlock, type PlanChange, type TriageKey,
} from "../model/inbox";
import type { SourceRef } from "../model/items";
import { civilNow } from "../model/today";
import type { IsoDate } from "../model/time";
import { commandKey } from "./commandKey";
import { portfolioNoticeOf, type PortfolioNotice } from "./portfolioSync";
import { sourceColor, useSourceRefs } from "./sources";
import { useWorkspaceNow } from "./today";
import { refreshPlan, type Undo } from "./work";
import { inboxKeys } from "./queryKeys";

/**
 * The Inbox read model and triage. Everything waiting for a decision — your
 * captures, every app's requests, Content Desk's owner work, Portfolio's
 * actionable rows, booked time whose request changed and Portfolio changes
 * the plan follows — comes from one server list, composed with the decisions
 * each item allows. Decisions are durable; most are undoable.
 */

const inbox = createClient(InboxService, transport);
const calendar = createClient(CalendarService, transport);

/** Waiting items for the rail and tab-bar badges. */
export function useInboxCount(): number {
  const { data } = useQuery({ queryKey: inboxKeys.count, queryFn: async () => (await inbox.countInbox({})).count, refetchInterval: 60_000 });
  return data ?? 0;
}

const WIRE_KINDS: Record<Kind, InboxItemKind> = {
  work: InboxItemKind.WORK, source: InboxItemKind.SOURCE_REQUEST, portfolio: InboxItemKind.PORTFOLIO_ACTION,
  owner: InboxItemKind.OWNER_WORK, review: InboxItemKind.RESERVATION_REVIEW, change: InboxItemKind.PORTFOLIO_CHANGE,
};
const KINDS = new Map(Object.entries(WIRE_KINDS).map(([k, w]) => [w, k as Kind]));

const ACTIONS: ReadonlyArray<readonly [TriageKey, TriageAction]> = [
  ["today", TriageAction.TODAY], ["sched", TriageAction.SCHEDULE], ["goal", TriageAction.GOAL], ["someday", TriageAction.SOMEDAY], ["drop", TriageAction.DROP],
  ["estimate", TriageAction.ESTIMATE], ["keep", TriageAction.KEEP], ["release", TriageAction.RELEASE], ["accept", TriageAction.ACCEPT], ["move", TriageAction.MOVE],
];
const actionOf = (a: TriageAction) => ACTIONS.find(([, w]) => w === a)?.[0];
const wireAction = (k: TriageKey) => ACTIONS.find(([x]) => x === k)?.[1] ?? TriageAction.UNSPECIFIED;

const oneOf = <T extends string>(values: readonly T[], v: string, fallback: T): T => (values as readonly string[]).includes(v) ? v as T : fallback;

const heldOf = (r: ReservationReview): HeldTime => ({
  reason: oneOf(REVIEW_REASONS, r.reason, "changed"), date: r.localDate, start: r.startMinutes, minutes: r.durationMinutes,
});

export const blockOf = (b: AffectedBlock): PlanBlock => ({
  allocationId: b.allocationId, workItemId: b.workItemId, title: b.title, date: b.localDate, start: b.startMinutes, minutes: b.durationMinutes,
});

const changeOf = (c: PortfolioChange): PlanChange => ({
  kind: oneOf(CHANGE_KINDS, c.kind, "changed"),
  before: c.beforeTargetDate || undefined,
  after: c.afterTargetDate || undefined,
  reason: c.reason || undefined,
  baselineAccepted: c.baselineAccepted,
  promises: c.promises.map((p) => ({ id: p.id, result: p.result, date: p.promisedDate || undefined })),
  affected: c.affected.map(blockOf),
});

export function entryOf(i: InboxItem, sourceRef: (id: string) => SourceRef | undefined, timeZone: string): InboxEntry | null {
  const kind = i.ref ? KINDS.get(i.ref.kind) : undefined;
  if (!kind || !i.ref) return null;
  const sourceId = i.calendarSourceId;
  const mine = sourceId === "planner.tasks";
  return {
    key: `${kind}:${i.ref.id}`,
    kind,
    id: i.ref.id,
    title: i.title,
    mine,
    source: sourceRef(sourceId) ?? { id: sourceId, name: i.sourceLabel, color: sourceColor(""), kind: "me" },
    line: i.line || undefined,
    note: i.note || undefined,
    capturedOn: i.receivedAt ? civilNow(timestampDate(i.receivedAt), timeZone).date : undefined,
    date: i.date || undefined,
    late: i.late,
    due: i.dueDate || undefined,
    start: i.startMinutes,
    estimate: i.estimateMinutes,
    goalId: i.goalId || undefined,
    openUrl: i.openUrl || undefined,
    allowed: i.allowedActions.map(actionOf).filter((a): a is TriageKey => !!a),
    review: kind === "review" && i.review ? heldOf(i.review) : undefined,
    change: kind === "change" && i.portfolioChange ? changeOf(i.portfolioChange) : undefined,
  };
}

/** The last day a schedule may land on: the requested day or your deadline, when still ahead. */
const latestDay = (e: InboxEntry, today: IsoDate) => {
  const day = e.date ?? e.due;
  return day && day > today ? day : "";
};

/** One list read; several views of it (the entries, Portfolio's status) share it. */
const listQuery = (view: "inbox" | "someday") => ({
  queryKey: inboxKeys.list(view),
  queryFn: () => inbox.listInbox({ view: view === "someday" ? InboxView.SOMEDAY : InboxView.UNSPECIFIED }),
});

/** Items waiting for a decision (or put off to Someday), in the server's order. */
export function useInbox(view: "inbox" | "someday" = "inbox", enabled = true) {
  const sourceRef = useSourceRefs();
  const { timeZone } = useWorkspaceNow();
  return useQuery({
    ...listQuery(view),
    enabled,
    select: useCallback((r: ListInboxResponse) => r.items.map((i) => entryOf(i, sourceRef, timeZone)).filter((e): e is InboxEntry => e !== null), [sourceRef, timeZone]),
  });
}

/** How current the Inbox's Portfolio rows are; null when there is nothing to say. */
export function useInboxPortfolio(): PortfolioNotice | null {
  const { data } = useQuery({ ...listQuery("inbox"), select: (r: ListInboxResponse) => portfolioNoticeOf(r.portfolio) });
  return data ?? null;
}

/** The engine found no open time; `message` is its reason (may be empty). */
export class NothingFits extends Error {}

/**
 * Where a decision put the item, for the confirmation. No `undo` when the
 * decision answered a promise: the promise keeps that history instead.
 */
export type Triaged = { undo?: Undo; date?: IsoDate; start?: number };

/** Default length for work that arrives without an estimate (the server's default too). */
export const DEFAULT_MINUTES = 30;

/** A checked move of one booked block (PreviewInboxMove), applied by `move`. */
export type MoveProposal = { proposalId: string; revision: bigint; date: IsoDate; start: number };

/**
 * `at` schedules at a slot the owner chose (no `start`: that day, without a
 * time); `estimate` is the length the owner gave work that arrived without
 * one (and the answer of `estimate`); `move` is the checked move to apply.
 */
export type TriageOptions = { goalId?: string; dateOnly?: boolean; at?: { date: IsoDate; start?: number }; estimate?: number; move?: MoveProposal };

/**
 * Decides one item. Schedule takes the time the item asked for, else the
 * engine's best open slot (before the item's date when it has one).
 */
export function useTriage() {
  const client = useQueryClient();
  const { today } = useWorkspaceNow();
  return useCallback(async (e: InboxEntry, action: TriageKey, opts: TriageOptions = {}): Promise<Triaged> => {
    let date: IsoDate | undefined;
    let start: number | undefined;
    if (action === "today") date = today;
    if (action === "sched" && opts.at) {
      // The owner picked the slot (Calendar's Place drawer).
      date = opts.at.date;
      start = opts.at.start;
    } else if (action === "sched" && opts.dateOnly) {
      // The day the app gave (today if it has passed), without a time.
      date = e.date && e.date > today ? e.date : today;
    } else if (action === "sched") {
      if (e.date && e.start !== undefined && e.date >= today) {
        date = e.date;
        start = e.start;
      } else {
        const { suggestions } = await calendar.suggestSlots({
          items: [{ durationMinutes: e.estimate ?? DEFAULT_MINUTES, notAfterDate: latestDay(e, today) }],
          fromLocalDate: today, limit: 1,
        });
        const slot = suggestions[0]?.slots[0];
        if (!slot) throw new NothingFits(suggestions[0]?.blockedReason ?? "");
        date = slot.localDate;
        start = slot.startMinutes;
      }
    }
    if (action === "move" && !opts.move) throw new Error("move needs a checked proposal");
    const placing = action === "today" || action === "sched";
    try {
      const { undoToken } = await inbox.triageInboxItem({
        ref: { kind: WIRE_KINDS[e.kind], id: e.id }, action: wireAction(action), localDate: date ?? "", startMinutes: start,
        goalId: opts.goalId ?? "", idempotencyKey: commandKey("triage"),
        estimateMinutes: action === "estimate" ? opts.estimate : e.estimate === undefined && placing ? opts.estimate ?? DEFAULT_MINUTES : undefined,
        proposalId: opts.move?.proposalId ?? "", expectedScheduleRevision: opts.move?.revision ?? 0n,
      });
      return {
        date: opts.move?.date ?? date, start: opts.move?.start ?? start,
        undo: undoToken ? async () => {
          await inbox.undoTriage({ undoToken });
          await refreshPlan(client);
        } : undefined,
      };
    } finally {
      await refreshPlan(client);
    }
  }, [client, today]);
}

/** One waiting item, from the Inbox or Someday list; null once it is decided or gone. */
export function useInboxEntry(ref: { kind: Kind; id: string } | null): { entry: InboxEntry | null; pending: boolean } {
  const waiting = useInbox("inbox", !!ref);
  const someday = useInbox("someday", !!ref);
  const find = (list?: InboxEntry[]) => list?.find((e) => e.kind === ref?.kind && e.id === ref.id);
  const entry = find(waiting.data) ?? find(someday.data) ?? null;
  return { entry, pending: !!ref && !entry && (waiting.isPending || someday.isPending) };
}

export { needsEstimate } from "../model/inbox";

/**
 * Your estimate for an app's request or owner work of unknown length (the
 * Inbox's `estimate` decision); with it the item can be scheduled. Undo puts
 * the previous estimate back.
 */
export function useSetSourceEstimate() {
  const triage = useTriage();
  return useMutation({ mutationFn: ({ e, minutes }: { e: InboxEntry; minutes: number }) => triage(e, "estimate", { estimate: minutes }) });
}

/** Checks moving one booked block a Portfolio change affects; nothing changes until `move` applies it. */
export function useMovePreview(e: InboxEntry, block: PlanBlock | null, to: { date: IsoDate; start: number } | null) {
  return useQuery({
    queryKey: ["inbox", "move", e.key, block?.allocationId, to?.date, to?.start],
    enabled: !!block && !!to,
    queryFn: async () => {
      const r = await inbox.previewInboxMove({
        ref: { kind: WIRE_KINDS[e.kind], id: e.id }, allocationId: block?.allocationId ?? "", localDate: to?.date ?? "", startMinutes: to?.start ?? 0,
      });
      const proposal: MoveProposal = { proposalId: r.proposalId, revision: r.expectedScheduleRevision, date: r.localDate, start: r.startMinutes };
      return { feasible: r.feasible, reason: r.reason, minutes: r.durationMinutes, proposal };
    },
  });
}

/** Where a block could go: the engine's first open time for its length, by the new target when there is one. */
export function useMoveSuggestion(block: PlanBlock | null, notAfter: IsoDate | undefined) {
  const { today } = useWorkspaceNow();
  return useQuery({
    queryKey: ["inbox", "move-slot", block?.allocationId, notAfter, today],
    enabled: !!block,
    queryFn: async () => {
      const { suggestions } = await calendar.suggestSlots({
        items: [{ durationMinutes: block?.minutes ?? DEFAULT_MINUTES, notAfterDate: notAfter && notAfter >= today ? notAfter : "" }],
        fromLocalDate: today, limit: 1,
      });
      const slot = suggestions[0]?.slots[0];
      return slot ? { date: slot.localDate, start: slot.startMinutes } : null;
    },
  });
}
