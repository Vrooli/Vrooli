import { createClient } from "@connectrpc/connect";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { matchQuery, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";
import { CalendarService } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { GoalsService } from "@vrooli/proto-types/personal-planner/v1/goals/goals_pb";
import { WorkKind, WorkTriageState, type WorkItem } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { transport } from "../../api/client";
import { workClient } from "../../api/work";
import { searchTitles, type SearchResult } from "../../api/search";
import type { BusyInterval, CaptureCommand } from "../model/capture";
import { workspaceZone } from "../model/clock";
import type { IsoDate } from "../model/time";
import { commandKey } from "./commandKey";
import { activeWorkQuery } from "./activeWork";
import { calendarKeys, captureKeys, goalKeys, inboxKeys, PLAN_FRESH_MS, reviewKeys, workKeys, workspaceKeys } from "./queryKeys";

/**
 * Capture palette data: the goal list for `#goal`, the target day's capacity
 * for "Fits?", title search, recent captures, and the commit itself.
 */

const ROOT = captureKeys.root;
const calendar = createClient(CalendarService, transport);
const goals = createClient(GoalsService, transport);

/* ----------------------------------------------------------------- goals */

export type CaptureGoal = { id: string; title: string; /** CSS colour value. */ color: string };

/** Goals the owner can file work under, for `#word` and the goal chip. */
export function useCaptureGoals(): CaptureGoal[] {
  const { data } = useQuery({
    queryKey: [...ROOT, "goals"],
    queryFn: async () => {
      const { goals: list } = await goals.listGoals({});
      return list
        .filter((g) => g.status === "active")
        .map((g): CaptureGoal => ({ id: g.id, title: g.title, color: `var(--${g.colorToken || "primary"})` }));
    },
    staleTime: 60_000,
  });
  return data ?? [];
}

/* ------------------------------------------------------------------- fit */

export type DayFit = { free: number; busy: BusyInterval[] };

/**
 * The capacity engine's free minutes for a day, and what is already booked
 * there by time, so the palette can say "Fits" or name the overlap.
 */
export function useDayFit(date: IsoDate | null) {
  return useQuery({
    queryKey: [...captureKeys.fit, date],
    enabled: !!date,
    retry: false,
    staleTime: PLAN_FRESH_MS,
    queryFn: async (): Promise<DayFit | null> => {
      if (!date) return null;
      const range = { startLocalDate: date, endLocalDate: date };
      const [capacity, feed] = await Promise.all([calendar.listDayCapacity(range), calendar.listCalendarFeed(range)]);
      const day = capacity.days.find((d) => d.localDate === date);
      // Today counts only what is left of it; other days count the whole day.
      const totals = day?.remainingToday ?? day?.wholeDay;
      if (!day || !totals) return null;
      const busy = feed.items
        .filter((i) => i.counts && !i.dateOnly && i.startLocalDate === date)
        .map((i): BusyInterval => ({ title: i.title, start: i.startMinute, end: i.endLocalDate === date ? i.endMinute : 1440 }))
        .sort((a, b) => a.start - b.start);
      // The engine's spare time after hours, counted busy time, the reserve and planned work.
      // An overbooked day has no spare and reads as minus its overage, so "over by" adds the new length to it.
      return { free: totals.safeSpareMinutes - day.overByMinutes, busy };
    },
  });
}

/* ---------------------------------------------------------------- search */

const SEARCH_DEBOUNCE_MS = 150;
/** The palette shows at most this many of each kind, as v4 does. */
const SEARCH_LIMITS = { work: 4, event: 3 } as const;

export type CaptureHit =
  | { kind: "work"; id: string; title: string }
  | { kind: "goal"; id: string; title: string }
  | { kind: "event"; id: string; title: string; date: IsoDate };

function toHits(items: readonly SearchResult[]): CaptureHit[] {
  const work: CaptureHit[] = [];
  const goal: CaptureHit[] = [];
  const event: CaptureHit[] = [];
  for (const item of items) {
    if (item.kind === "work" && work.length < SEARCH_LIMITS.work) work.push({ kind: "work", id: item.id, title: item.title });
    else if (item.kind === "goal") goal.push({ kind: "goal", id: item.id, title: item.title });
    else if (item.kind === "event" && event.length < SEARCH_LIMITS.event) event.push({ kind: "event", id: item.id, title: item.title, date: item.date });
  }
  return [...work, ...goal, ...event];
}

function useDebounced<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(value), ms);
    return () => window.clearTimeout(timer);
  }, [value, ms]);
  return settled;
}

/** Title search over tasks, goals and events; keeps the last answer while typing. */
export function useCaptureSearch(query: string): CaptureHit[] {
  const q = useDebounced(query.trim(), SEARCH_DEBOUNCE_MS);
  const { data } = useQuery({
    queryKey: [...captureKeys.search, q],
    enabled: q.length > 0,
    queryFn: async ({ signal }) => toHits((await searchTitles(q, signal)).items),
    placeholderData: (previous) => previous,
  });
  return query.trim() ? data ?? [] : [];
}

/* --------------------------------------------------------------- recents */

const RECENT_COUNT = 3;
const RECENT_SCAN = 100;

export type RecentCapture = { id: string; title: string; capturedAtMs: number };

function recentCaptures(items: WorkItem[]): RecentCapture[] {
  return items.slice(0, RECENT_SCAN)
    .filter((w) => !w.originRef && !w.readOnly && w.triageState === WorkTriageState.INBOX)
    .map((w) => ({ id: w.id, title: w.title, capturedAtMs: w.createdAt ? timestampMs(w.createdAt) : 0 }))
    .sort((a, b) => b.capturedAtMs - a.capturedAtMs)
    .slice(0, RECENT_COUNT);
}

/** The newest things captured here that still wait in the Inbox. */
export function useRecentCaptures(): RecentCapture[] {
  const { data } = useQuery({ ...activeWorkQuery, select: recentCaptures });
  return data ?? [];
}

/* ---------------------------------------------------------------- commit */

/** `undo` is absent when the server offered no undo token. */
export type Captured =
  | { kind: "inbox" | "placed"; title: string; placement?: CaptureCommand["placement"]; undo?: () => Promise<void> }
  | { kind: "routine"; title: string; undo?: () => Promise<void> };

async function commit(command: CaptureCommand, timeZone: string): Promise<Captured> {
  if (command.repeat) {
    const { repeat } = command;
    const { routine } = await calendar.createRoutine({
      title: command.title, kind: "fixed", timezone: timeZone, startDate: repeat.startDate, endDate: "",
      weekdays: repeat.weekdays, startMinute: repeat.start, durationMinutes: command.minutes, frequencyPerWeek: repeat.weekdays.length,
    });
    if (!routine) throw new Error("routine was not returned");
    return { kind: "routine", title: command.title, undo: async () => { await calendar.deleteRoutine({ routineId: routine.id, expectedRevision: routine.revision }); } };
  }
  const { placement } = command;
  const { workItem, undoToken } = await workClient.captureWork({
    title: command.title,
    description: "",
    remainingMinutes: command.minutes,
    kind: WorkKind.UNSPECIFIED,
    dueDate: command.dueDate,
    goalId: command.goalId,
    placement: placement ? { localDate: placement.date, startMinutes: placement.start } : undefined,
    idempotencyKey: commandKey("capture"),
  });
  return {
    kind: placement ? "placed" : "inbox",
    title: workItem?.title ?? command.title,
    placement,
    undo: undoToken ? async () => { await workClient.undoWorkCommand({ undoToken }); } : undefined,
  };
}

// A capture changes open work and its projections. Settings, finished work,
// sources and the running focus session remain independent. An accepted
// capture closes the palette, so refresh its fit and search on next use.
async function refreshCapture(client: QueryClient, closing: boolean) {
  await Promise.all([
    ...[calendarKeys.root, goalKeys.root, inboxKeys.root, workKeys.active, workKeys.details, workKeys.lifecycle]
      .map((queryKey) => client.invalidateQueries({ queryKey })),
    client.invalidateQueries({ queryKey: reviewKeys.root, predicate: (query) => !matchQuery({ queryKey: reviewKeys.reminderSettings }, query) }),
    ...[captureKeys.fit, captureKeys.search].map(async (queryKey) => {
      // A reply sent before CaptureWork must not refill the cache after it.
      if (closing) await client.cancelQueries({ queryKey });
      await client.invalidateQueries({ queryKey, refetchType: closing ? "none" : "active" });
    }),
  ]);
}

/** Commits a capture; every view that shows work refreshes afterwards. */
export function useCommitCapture() {
  const client = useQueryClient();
  return useCallback(async (command: CaptureCommand): Promise<Captured> => {
    const profile = client.getQueryData<{ timezone?: string; revision?: bigint }>(workspaceKeys.profile);
    const done = await commit(command, workspaceZone(profile));
    void refreshCapture(client, true);
    const { undo } = done;
    return {
      ...done,
      undo: undo ? async () => {
        await undo();
        await refreshCapture(client, false);
      } : undefined,
    };
  }, [client]);
}
