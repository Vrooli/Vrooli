import { createClient } from "@connectrpc/connect";
import { matchQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useSyncExternalStore } from "react";
import {
  CalendarFeedItemKind, CalendarService, SlotReason as WireReason,
  type Allocation, type CalendarFeedItem, type DayCapacity, type Routine as WireRoutine,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { ForecastsService, type Forecast } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";

import { API_BASE, plannerFetch, transport } from "../../api/client";
import {
  CalendarEventRequestError, createCalendarEvent, lookupCalendarEventByIdempotencyKey, setCalendarEventCanceled, updateCalendarEvent, type CalendarEvent,
} from "../../api/calendar";
import { fetchCommitments } from "../../api/commitments";
import { isRecord, readPrivateResponse } from "../../api/privateResponse";
import { civilInstant, type CalItem, type CalItemKind, type DayLoad } from "../model/calendar";
import { addDays, daysBetween, MINUTES_PER_DAY, type IsoDate } from "../model/time";
import { commandKey } from "./commandKey";
import { portfolioNoticeOf, type PortfolioNotice } from "./portfolioSync";
import { refreshPlan, useActiveWork, type Undo, type WorkRecord } from "./work";
import { calendarKeys, refetchSharedOnMount } from "./queryKeys";

/**
 * Calendar reads and commands. Items come from the calendar feed, day figures
 * from the capacity engine, times that fit from the slot engine and what-if
 * answers from the forecast engine. Nothing here computes capacity.
 */

const calendar = createClient(CalendarService, transport);
const forecasts = createClient(ForecastsService, transport);

/** The browser's zone; the feed reports the workspace's own once read. */
export const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

/* ------------------------------------------------------------------- feed */

/** Partial: a newer server may send a kind this client does not know yet (shown as an event). */
const ITEM_KINDS: Partial<Record<CalendarFeedItemKind, CalItemKind>> = {
  [CalendarFeedItemKind.UNSPECIFIED]: "event",
  [CalendarFeedItemKind.NATIVE_EVENT]: "event",
  [CalendarFeedItemKind.IMPORTED_EVENT]: "imported",
  [CalendarFeedItemKind.ROUTINE]: "routine",
  [CalendarFeedItemKind.ALLOCATION]: "allocation",
  [CalendarFeedItemKind.DATE_TAG]: "dateTag",
  [CalendarFeedItemKind.ACTIVITY]: "activity",
};

/** A feed item in the calendar's coordinates: minutes after its start date, past 1440 overnight. */
export function calItemOf(i: CalendarFeedItem): CalItem {
  const overnightDays = i.dateOnly ? 0 : Math.max(0, daysBetween(i.startLocalDate, i.endLocalDate || i.startLocalDate));
  return {
    id: i.id,
    kind: ITEM_KINDS[i.kind] ?? "event",
    sourceId: i.sourceId,
    title: i.title,
    location: i.location,
    date: i.startLocalDate,
    start: i.dateOnly ? 0 : i.startMinute,
    end: i.dateOnly ? 0 : i.endMinute + overnightDays * MINUTES_PER_DAY,
    endDate: i.endLocalDate || i.startLocalDate,
    dateOnly: i.dateOnly,
    anyTime: i.anyTime,
    counts: i.counts,
    readOnly: i.readOnly,
    refId: i.refId,
    workItemId: i.workItemId,
    completed: i.completed,
    link: i.link,
    openUrl: i.openUrl,
    status: i.status,
    revision: i.revision,
    missed: i.status === "missed",
  };
}

/** `portfolio`: how current Portfolio's date tags are (null: nothing to say). */
export type CalendarFeed = { items: CalItem[]; timezone: string; freshness: string; portfolio?: PortfolioNotice | null };

/** Everything on the calendar over an inclusive civil-date range. */
export function useCalendarFeed(from: IsoDate, through: IsoDate) {
  return useQuery({
    queryKey: calendarKeys.feed(from, through),
    refetchOnMount: refetchSharedOnMount,
    queryFn: async (): Promise<CalendarFeed> => {
      const r = await calendar.listCalendarFeed({ startLocalDate: from, endLocalDate: through });
      return { items: r.items.map(calItemOf), timezone: r.timezone, freshness: r.externalFreshness, portfolio: portfolioNoticeOf(r.portfolio) };
    },
    placeholderData: (previous) => previous,
  });
}

/**
 * One calendar item by feed id, from any feed already read. Drawers open on
 * items a page has shown, so this never asks the server again.
 */
export function useCalendarItem(id: string | null): { item: CalItem; timezone: string } | null {
  const client = useQueryClient();
  const cache = client.getQueryCache();
  // Only a feed's new data can change the answer; other cache traffic (queries
  // created while rendering) must not re-render the drawer mid-render.
  const subscribe = useCallback((notify: () => void) => cache.subscribe((e) => {
    if (e.type === "updated" && matchQuery({ queryKey: calendarKeys.feedAll }, e.query)) notify();
  }), [cache]);
  const find = useCallback(() => {
    if (!id) return null;
    for (const [, feed] of client.getQueriesData<CalendarFeed>({ queryKey: calendarKeys.feedAll })) {
      const item = feed?.items.find((i) => i.id === id);
      if (feed && item) return { item, timezone: feed.timezone };
    }
    return null;
  }, [client, id]);
  // The snapshot is compared by identity; return the cached objects themselves.
  const snapshot = useSyncExternalStore(subscribe, () => {
    const hit = find();
    return hit ? `${hit.item.id}|${hit.item.revision}|${hit.item.status}|${hit.item.title}|${hit.timezone}` : "";
  });
  return useMemo(() => (snapshot ? find() : null), [snapshot, find]);
}

/* --------------------------------------------------------------- capacity */

export function dayLoadOf(d: DayCapacity): DayLoad {
  const w = d.wholeDay;
  return {
    date: d.localDate,
    total: w?.availabilityMinutes ?? 0,
    meetings: d.countedBusyMinutes,
    planned: w?.plannedOccupancyMinutes ?? 0,
    buffer: w?.reserveMinutes ?? 0,
    free: Math.max(0, w?.safeSpareMinutes ?? 0),
    overBy: d.overByMinutes,
    dayOff: d.dayOff,
    windows: d.workingWindows.map((x) => [x.startMinute, x.endMinute] as const),
    protected: w?.protectedMinutes ?? 0,
    freeIntervals: d.freeIntervals.map((x) => [x.startMinute, x.endMinute] as const),
  };
}

/** The capacity engine's day figures for an inclusive range, one call per range. */
export function useDayLoads(from: IsoDate, through: IsoDate) {
  return useQuery({
    queryKey: calendarKeys.capacity(from, through),
    refetchOnMount: refetchSharedOnMount,
    queryFn: async () => new Map((await calendar.listDayCapacity({ startLocalDate: from, endLocalDate: through })).days.map((d) => [d.localDate, dayLoadOf(d)] as const)),
    placeholderData: (previous) => previous,
  });
}

/* ------------------------------------------------------------ to schedule */

/**
 * Decided, open work with no day yet: no reservation on today or later
 * (BW's tray rule over `latest_reserved_date`). Undecided captures stay in
 * the Inbox; work put off or let go is not offered.
 */
export function isUnscheduled(w: WorkRecord, today: IsoDate): boolean {
  return !w.done && w.triage === "planned" && (!w.latestReserved || w.latestReserved < today);
}

export function useToSchedule(today: IsoDate) {
  const active = useActiveWork();
  return useMemo(() => ({
    ...active,
    rows: active.data ? [...active.data.values()].filter((w) => isUnscheduled(w, today)) : [],
  }), [active, today]);
}

/* ------------------------------------------------------------------ slots */

export type SlotReason = "earliest" | "afterBlock" | "startOfHours" | "snug" | "roomy" | "beforeDue";
const REASONS: Partial<Record<WireReason, SlotReason>> = {
  [WireReason.EARLIEST_FIT]: "earliest", [WireReason.AFTER_BLOCK]: "afterBlock", [WireReason.START_OF_HOURS]: "startOfHours",
  [WireReason.SNUG_FIT]: "snug", [WireReason.ROOMY_DAY]: "roomy", [WireReason.BEFORE_DUE]: "beforeDue",
};

export type Slot = { date: IsoDate; start: number; minutes: number; reason: SlotReason | null; /** The block it follows, for "right after …". */ after: string; freeAfter: number; best: boolean };
/** A choice in the place drawer: one block, or one block per session when split (`lead` first, `last` last). */
export type SlotChoice = { blocks: Slot[]; lead: Slot; last: Slot };

/** Ways the engine can place work: as one block, or as two sessions placed in order. */
export function sessionMinutes(total: number, sessions: number): number[] {
  if (sessions <= 1) return [total];
  const first = Math.ceil(total / sessions / 5) * 5;
  return [first, Math.max(5, total - first)];
}

/**
 * Ranked times that fit for one piece of work (best first). Split asks the
 * engine to place two sessions in order; each choice pairs the n-th option
 * of every session.
 */
/** `key` names what is being placed; `workItemId` is empty for an app's request not yet accepted as work. */
export function useSlotSuggestions(work: { key: string; workItemId: string; estimate: number; dueDate?: IsoDate } | null, sessions: number, today: IsoDate, nowMinute: number) {
  return useQuery({
    queryKey: [...calendarKeys.slots(work?.key ?? "", sessions), today, work?.estimate],
    enabled: !!work && work.estimate > 0,
    queryFn: async (): Promise<{ choices: SlotChoice[]; blocked: string }> => {
      if (!work) return { choices: [], blocked: "" };
      const { suggestions } = await calendar.suggestSlots({
        items: sessionMinutes(work.estimate, sessions).map((m) => ({ workItemId: work.workItemId, durationMinutes: m, notAfterDate: "" })),
        fromLocalDate: today, startMinutes: nowMinute, limit: 3,
      });
      const lists = suggestions.map((s) => s.slots.map((slot): Slot => ({
        date: slot.localDate, start: slot.startMinutes, minutes: slot.durationMinutes,
        reason: REASONS[slot.reasons[0] ?? WireReason.UNSPECIFIED] ?? null, after: slot.anchorTitle,
        freeAfter: slot.freeAfterMinutes, best: slot.best,
      })));
      // Choice n pairs every session's n-th option; a session with fewer options ends the list.
      const choices: SlotChoice[] = [];
      for (let i = 0; lists.length && lists.every((l) => i < l.length); i++) {
        const blocks = lists.map((l) => l[i]).filter((s): s is Slot => !!s);
        const [lead] = blocks;
        const last = blocks.at(-1);
        if (lead && last) choices.push({ blocks, lead, last });
      }
      return {
        choices,
        blocked: suggestions.map((s) => s.blockedReason).find(Boolean) ?? "",
      };
    },
  });
}

/** Accepts previewed blocks (or a date with no time); undo cancels what was created. */
export function useScheduleWork() {
  const client = useQueryClient();
  return useCallback(async (workItemId: string, blocks: ReadonlyArray<{ date: IsoDate; start: number; minutes: number }>, dated = false): Promise<Undo> => {
    const created: Allocation[] = [];
    try {
      for (const b of blocks) {
        const { allocation } = await calendar.createAllocation({
          workItemId, localDate: b.date, startMinutes: dated ? 0 : b.start, durationMinutes: b.minutes, dated, idempotencyKey: commandKey("place"),
        });
        if (allocation) created.push(allocation);
      }
    } finally {
      await refreshPlan(client);
    }
    return async () => {
      for (const a of created) {
        await calendar.changeAllocation({ allocationId: a.id, expectedRevision: a.revision, idempotencyKey: commandKey("unplace"), change: { case: "cancel", value: {} } });
      }
      await refreshPlan(client);
    };
  }, [client]);
}

/* ----------------------------------------------------------------- events */

/** Adds a busy prep block right before an item; undo cancels it. */
export function useAddPrep() {
  const client = useQueryClient();
  return useCallback(async (item: CalItem, timezone: string, minutes: number, title: string): Promise<Undo> => {
    const zone = timezone || browserZone();
    const start = item.start - minutes;
    const day = start < 0 ? addDays(item.date, -1) : item.date;
    const from = start < 0 ? start + MINUTES_PER_DAY : start;
    try {
      const { event } = await calendar.createEvent({
        idempotencyKey: commandKey("prep"),
        event: {
          title, availability: "busy", timezone: zone, allDay: false,
          startAt: civilInstant(day, from, zone), endAt: civilInstant(item.date, item.start, zone),
        },
      });
      return async () => {
        if (event) await calendar.setEventCanceled({ eventId: event.id, expectedRevision: event.revision, canceled: true });
        await refreshPlan(client);
      };
    } finally {
      await refreshPlan(client);
    }
  }, [client]);
}

/* --------------------------------------------------------------- routines */

export type RoutineKind = "fixed" | "flexible";
export type RoutineRow = {
  id: string;
  title: string;
  kind: RoutineKind;
  /** Monday = 0 … Sunday = 6. */
  weekdays: number[];
  start: number;
  minutes: number;
  perWeek: number;
  startDate: IsoDate;
  endDate: IsoDate;
  timezone: string;
  revision: bigint;
  active: boolean;
};

/** ISO weekday (Monday = 1) ↔ the UI's Monday = 0, here only (D5). */
const fromIso = (d: number) => d - 1;
const toIso = (d: number) => d + 1;

function routineOf(r: WireRoutine): RoutineRow {
  return {
    id: r.id, title: r.title, kind: r.kind === "flexible" ? "flexible" : "fixed", weekdays: r.weekdays.map(fromIso).sort((a, b) => a - b),
    start: r.startMinute, minutes: r.durationMinutes, perWeek: r.frequencyPerWeek, startDate: r.startDate, endDate: r.endDate,
    timezone: r.timezone, revision: r.revision, active: r.active,
  };
}

export function useRoutines() {
  return useQuery({
    queryKey: calendarKeys.routines,
    queryFn: async () => (await calendar.listRoutines({})).routines.map(routineOf).filter((r) => r.active),
  });
}

export type RoutineEdit = Pick<RoutineRow, "title" | "kind" | "weekdays" | "start" | "minutes">;

export function useRoutineCommands() {
  const client = useQueryClient();
  const settle = () => refreshPlan(client);
  const update = useMutation({
    mutationFn: ({ routine, edit }: { routine: RoutineRow; edit: RoutineEdit }) => {
      const weekdays = [...new Set(edit.weekdays)].sort((a, b) => a - b).map(toIso);
      return calendar.updateRoutine({
        routineId: routine.id, expectedRevision: routine.revision, title: edit.title, kind: edit.kind, timezone: routine.timezone,
        startDate: routine.startDate, endDate: routine.endDate, weekdays, startMinute: edit.start, durationMinutes: edit.minutes,
        frequencyPerWeek: edit.kind === "flexible" ? Math.min(routine.perWeek || weekdays.length, weekdays.length) : weekdays.length,
      });
    },
    onSettled: settle,
  });
  /** Deletes a routine; the undo restores it (same id, its skips and moves kept) with the server's single-use token. */
  const remove = useMutation({
    mutationFn: async (routine: RoutineRow): Promise<Undo | undefined> => {
      const { undoToken } = await calendar.deleteRoutine({ routineId: routine.id, expectedRevision: routine.revision });
      return undoToken ? async () => {
        await calendar.undoDeleteRoutine({ undoToken });
        await settle();
      } : undefined;
    },
    onSettled: settle,
  });
  return { update, remove };
}

/* ---------------------------------------------------------------- what-if */

export type WhatIfChange =
  | { kind: "add"; minutes: number }
  | { kind: "dayOff"; date: IsoDate }
  | { kind: "hours"; date: IsoDate; start: number; end: number }
  | { kind: "moveDate"; promiseId: string; date: IsoDate }
  | { kind: "cut"; workItemId: string; minutes: number };

export type WhatIfKind = WhatIfChange["kind"];
export const WHAT_IF_KINDS: readonly WhatIfKind[] = ["add", "dayOff", "hours", "moveDate", "cut"];

/** One line of the preview: a finish that moved, or time that no longer fits. */
export type WhatIfLine =
  | { kind: "finish"; title: string; from: IsoDate; to: IsoDate }
  | { kind: "unplaced"; title: string; minutes: number }
  | { kind: "same"; title: string };
export type WhatIfAnswer = { overall: { from: IsoDate; to: IsoDate } | null; lines: WhatIfLine[]; risk: string };

function wireChange(c: WhatIfChange) {
  switch (c.kind) {
    case "add": return { case: "addWork" as const, value: { effortMinutes: c.minutes } };
    case "dayOff": return { case: "protectDay" as const, value: { localDate: c.date } };
    case "hours": return { case: "availableHours" as const, value: { localDate: c.date, startMinute: c.start, endMinute: c.end } };
    case "moveDate": return { case: "moveTarget" as const, value: { commitmentId: c.promiseId, boundary: c.date } };
    case "cut": return { case: "remainingEffort" as const, value: { workItemId: c.workItemId, remainingMinutes: c.minutes } };
  }
}

const finishOf = (f: Forecast | undefined) => f?.centralFinish.slice(0, 10) ?? "";

/** The forecast engine's answer to one hypothetical change. Nothing is saved. */
export function useWhatIf(change: WhatIfChange | null, today: IsoDate) {
  return useQuery({
    queryKey: [...calendarKeys.whatIf(change), today],
    enabled: !!change,
    queryFn: async (): Promise<WhatIfAnswer> => {
      if (!change) return { overall: null, lines: [], risk: "" };
      const r = await forecasts.previewWhatIf({ localDate: today, timezone: browserZone(), horizonDays: 0, change: wireChange(change) });
      const from = finishOf(r.baseline);
      const to = finishOf(r.scenario);
      const lines: WhatIfLine[] = [];
      for (const w of r.workImpacts) {
        const lost = Number(w.scenarioUnplacedMinutes - w.baselineUnplacedMinutes);
        if (lost > 0) lines.push({ kind: "unplaced", title: w.title, minutes: lost });
        else if (w.baselineFinish && w.scenarioFinish && w.baselineFinish !== w.scenarioFinish) lines.push({ kind: "finish", title: w.title, from: w.baselineFinish.slice(0, 10), to: w.scenarioFinish.slice(0, 10) });
      }
      for (const g of r.scenario?.initiativeOutlooks ?? []) {
        const before = r.baseline?.initiativeOutlooks.find((b) => b.id === g.id);
        if (before && before.shortfallMinutes === g.shortfallMinutes && !lines.some((l) => l.title === g.title)) lines.push({ kind: "same", title: g.title });
      }
      return { overall: from && to ? { from, to } : null, lines, risk: r.scenario?.riskState ?? "" };
    },
    placeholderData: (previous) => previous,
  });
}

export type PromiseOption = { id: string; title: string; due: IsoDate };
const OPEN_PROMISES = new Set(["proposed", "active"]);

/** Open promises whose date a what-if can move. */
export function useOpenPromises(enabled: boolean) {
  return useQuery({
    queryKey: calendarKeys.promises,
    enabled,
    queryFn: async () => (await fetchCommitments()).filter((c) => OPEN_PROMISES.has(c.state)).map((c): PromiseOption => ({ id: c.id, title: c.result, due: c.promisedBoundary.slice(0, 10) })),
  });
}

/* -------------------------------------------------------- machine activity */

export const ACTIVITY_STATES = ["queued", "running", "done", "failed", "canceled"] as const;
export type ActivityState = (typeof ACTIVITY_STATES)[number];
/** One machine job as its owner last reported it (Source Intake's owner read). */
export type Activity = { state: ActivityState; detail: string; progress: number | null; notifyWhenDone: boolean; openUrl: string };

const activityPath = (id: string) => `${API_BASE}/api/v1/source-intake/activity/${encodeURIComponent(id)}`;
const isActivityState = (v: unknown): v is ActivityState => ACTIVITY_STATES.includes(v as ActivityState);

export function activityOf(raw: Record<string, unknown>): Activity {
  const progress = raw.progressPercent;
  return {
    state: isActivityState(raw.state) ? raw.state : "running",
    detail: typeof raw.detail === "string" ? raw.detail : "",
    progress: typeof progress === "number" && progress >= 0 && progress <= 100 ? progress : null,
    notifyWhenDone: raw.notifyWhenDone === true,
    openUrl: typeof raw.openUrl === "string" ? raw.openUrl : "",
  };
}

/** Is a job still going (so "Tell me when it ends" means something)? */
export const isUnderway = (a: Activity) => a.state === "queued" || a.state === "running";

/** Live facts for a machine job; `id` is the feed item's `refId`. */
export function useActivity(id: string | null) {
  return useQuery({
    queryKey: calendarKeys.activity(id ?? ""),
    enabled: !!id,
    queryFn: async () => activityOf(await readPrivateResponse(await plannerFetch(activityPath(id ?? "")), isRecord)),
  });
}

/** "Tell me when it ends": shows the choice at once and puts it back if the server refuses. */
export function useWatchActivity() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, notify }: { id: string; notify: boolean }) => activityOf(await readPrivateResponse(await plannerFetch(`${activityPath(id)}/watch`, {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ notifyWhenDone: notify }),
    }), isRecord)),
    onMutate: ({ id, notify }) => {
      const key = calendarKeys.activity(id);
      const before = client.getQueryData<Activity>(key);
      if (before) client.setQueryData<Activity>(key, { ...before, notifyWhenDone: notify });
      return { before };
    },
    onError: (_e, { id }, context) => { if (context?.before) client.setQueryData(calendarKeys.activity(id), context.before); },
    onSuccess: (activity, { id }) => client.setQueryData(calendarKeys.activity(id), activity),
  });
}

/* ------------------------------------------------- Nutrition Planner links */

export type { CalendarEvent };
/** How a handoff command went wrong: the owner must sign in again, the source changed elsewhere, or the outcome is unknown. */
export type HandoffFailure = "access" | "conflict" | "uncertain";
export function handoffFailure(error: unknown): HandoffFailure {
  if (!(error instanceof CalendarEventRequestError)) return "uncertain";
  if (error.status === 401 || error.status === 403) return "access";
  return error.status === 409 ? "conflict" : "uncertain";
}

/** The event already accepted for a Nutrition Planner source, or null; read before anything is offered for saving. */
export function useNutritionEvent(key: string) {
  return useQuery({
    queryKey: calendarKeys.nutrition(key),
    queryFn: () => lookupCalendarEventByIdempotencyKey(key),
    retry: false, refetchOnWindowFocus: true, staleTime: 0,
  });
}

type CreateInput = { key: string; input: Parameters<typeof createCalendarEvent>[0]; mealOrigin?: Parameters<typeof createCalendarEvent>[2]; nutritionOrigin?: Parameters<typeof createCalendarEvent>[3] };

/** Confirm, change, cancel or restore a Nutrition Planner event; every outcome lands in the key's cache entry and the feed. */
export function useNutritionCommands(key: string) {
  const client = useQueryClient();
  const settle = async (event: CalendarEvent) => {
    client.setQueryData(calendarKeys.nutrition(key), event);
    await refreshPlan(client);
    return event;
  };
  // Reconcile before every create: a reload or a lost reply may already have stored it under this key.
  const create = useMutation({
    mutationFn: async ({ input, mealOrigin, nutritionOrigin }: CreateInput) =>
      settle(await lookupCalendarEventByIdempotencyKey(key) ?? await createCalendarEvent(input, key, mealOrigin, nutritionOrigin)),
  });
  const update = useMutation({
    mutationFn: async ({ event, input }: { event: CalendarEvent; input: Parameters<typeof updateCalendarEvent>[1] }) => settle(await updateCalendarEvent(event.id, input, event.revision)),
  });
  const cancel = useMutation({
    mutationFn: async (event: CalendarEvent) => {
      await setCalendarEventCanceled(event, !event.canceled);
      const current = await lookupCalendarEventByIdempotencyKey(key);
      if (!current) throw new CalendarEventRequestError("the event's current state is unavailable", 0);
      return settle(current);
    },
  });
  return { create, update, cancel };
}
