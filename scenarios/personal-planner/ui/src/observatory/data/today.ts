import { useEffect, useMemo, useState } from "react";

import type { CalItem, DayLoad } from "../model/calendar";
import type { SourceRef } from "../model/items";
import { addDays, type IsoDate } from "../model/time";
import {
  civilNow, fitOf, groupToday, type AgendaBlock, type DayFigures, type FitView, type Placement, type Span, type TodayGroups,
} from "../model/today";
import { workspaceZone } from "../model/clock";
import { useCalendarFeed, useDayLoads } from "./calendar";
import type { PortfolioNotice } from "./portfolioSync";
import { useWorkspaceProfile } from "./settings";
import { useSourceRefs } from "./sources";
import { useActiveWork, useFinishedWork, useWorkRows, type Reservation, type WorkRecord } from "./work";

/**
 * Today: the capacity engine's figures for the day, the calendar feed around
 * it, and the work behind every reservation, shaped for the Today page. Today
 * is the current date in the workspace's time zone.
 */

/** How far back a missed reservation still counts as "slipped". */
export const SLIPPED_LOOKBACK_DAYS = 14;
/** How far ahead to look for a later booking of slipped work. */
const LOOKAHEAD_DAYS = 14;
const CLOCK_TICK_MS = 30_000;

/** The workspace's current date and minute; re-renders every 30 s. */
export function useWorkspaceNow(): { today: IsoDate; now: number; timeZone: string } {
  const { data: profile } = useWorkspaceProfile();
  const timeZone = workspaceZone(profile);
  const [at, setAt] = useState(() => new Date());
  useEffect(() => {
    const timer = window.setInterval(() => setAt(new Date()), CLOCK_TICK_MS);
    return () => window.clearInterval(timer);
  }, []);
  const { date, minute } = civilNow(at, timeZone);
  return { today: date, now: minute, timeZone };
}

const span = ([start, end]: readonly [number, number]): Span => [start, end];

/** Today's figures from the calendar's day load. Free reads negative by the over-by amount. */
export function dayFiguresOf(load: DayLoad): DayFigures {
  return {
    date: load.date,
    hours: load.total - load.protected,
    meetings: load.meetings,
    planned: load.planned,
    buffer: load.buffer,
    free: load.free - load.overBy,
    dayOff: load.dayOff,
    windows: load.windows.map(span),
    freeIntervals: load.freeIntervals.map(span),
  };
}

/** The capacity engine's figures for one day, through the calendar's day-load query. */
export function useDayCapacity(date: IsoDate) {
  const loads = useDayLoads(date, date);
  const load = loads.data?.get(date);
  const data = useMemo(() => (load ? dayFiguresOf(load) : null), [load]);
  return { data, isLoading: loads.isLoading, error: loads.error, refetch: loads.refetch };
}

/** Where an item ends on its own start day (overnight items run to midnight). */
const endOnStartDay = (i: CalItem) => Math.min(i.end, 1440);

/** A reservation from a feed allocation item. */
export function placementOf(i: CalItem): Placement {
  return {
    allocationId: i.refId, revision: i.revision, workItemId: i.workItemId, date: i.date,
    start: i.anyTime ? undefined : i.start,
    minutes: i.anyTime ? 0 : endOnStartDay(i) - i.start,
    completed: i.completed, sourceId: i.sourceId, link: i.link,
    missed: i.status === "missed",
  };
}

/** A placement as the reservation a placement command changes. */
export const reservationOf = (p: Placement | null): Reservation | null =>
  (p ? { allocationId: p.allocationId, revision: p.revision, date: p.date, start: p.start, minutes: p.minutes } : null);

/** A timed item that counts against the day, as the fit popover lists it. */
export type DayEvent = { id: string; title: string; source: SourceRef | undefined; start: number; end: number };
/** "Just so I know" activity starting soon, for the header button. */
export type SoonItem = { id: string; title: string; start: number };

export type TodayView = {
  today: IsoDate;
  now: number;
  day: DayFigures | null;
  fit: FitView | null;
  groups: TodayGroups;
  /** Today's meetings that count, in time order. */
  meetings: DayEvent[];
  agenda: AgendaBlock[];
  /** Upcoming FYI activity (from two hours ago on). */
  soon: SoonItem | null;
  /** Open work that fits a gap: any time today, or not booked at all. */
  fillable: { record: WorkRecord; anyTime: Placement | null }[];
  records: Map<string, WorkRecord>;
  /** Every accepted reservation from two weeks back to two weeks ahead. */
  placements: Placement[];
  /** How current Portfolio's date tags in the feed are; null when there is nothing to say. */
  portfolio: PortfolioNotice | null;
  loading: boolean;
  error: unknown;
  retry: () => void;
};

const EMPTY_GROUPS: TodayGroups = { slipped: [], scheduled: [], anyTime: [], done: [] };
/** FYI activity that started this long ago still shows in the header. */
const SOON_WINDOW = 120;

const timedOn = (i: CalItem, date: IsoDate) => !i.dateOnly && !i.anyTime && i.date === date;

export function useTodayView(focusWorkId?: string): TodayView {
  const { today, now, timeZone } = useWorkspaceNow();
  const from = addDays(today, -SLIPPED_LOOKBACK_DAYS);
  const to = addDays(today, LOOKAHEAD_DAYS);
  const capacity = useDayCapacity(today);
  const feed = useCalendarFeed(from, to);
  const active = useActiveWork();
  const finished = useFinishedWork();
  const rowOf = useWorkRows();
  const sourceRef = useSourceRefs();

  return useMemo(() => {
    const items = feed.data?.items ?? [];
    const records = new Map<string, WorkRecord>(active.data ?? []);
    for (const r of finished.data ?? []) if (!records.has(r.id)) records.set(r.id, r);
    const placements = items.filter((i) => i.kind === "allocation").map(placementOf);
    const finishedToday = (finished.data ?? []).filter((r) => r.completedAt && civilNow(r.completedAt, timeZone).date === today);
    const groups = feed.data && active.data ? groupToday({
      today,
      placements,
      rowOf: (id) => {
        const r = records.get(id);
        return r ? rowOf(r) : undefined;
      },
      finishedToday: finishedToday.map((r) => rowOf(r)),
      latestReserved: (id) => records.get(id)?.latestReserved,
    }) : EMPTY_GROUPS;

    const todays = items.filter((i) => timedOn(i, today));
    const meetings = todays
      .filter((i) => i.counts && i.kind !== "allocation")
      .map((i): DayEvent => ({ id: i.id, title: i.title, source: sourceRef(i.sourceId), start: i.start, end: endOnStartDay(i) }))
      .sort((a, b) => a.start - b.start);
    const agenda: AgendaBlock[] = [
      ...meetings.map((m): AgendaBlock => ({ key: m.id, kind: "event", title: m.title, start: m.start, end: m.end, color: m.source?.color, ref: m.id })),
      ...todays.filter((i) => i.kind === "allocation").map((i): AgendaBlock => ({
        key: i.id, kind: "work", title: i.title, start: i.start, end: endOnStartDay(i),
        done: i.completed, missed: i.status === "missed", inFocus: !!focusWorkId && i.workItemId === focusWorkId, ref: i.workItemId,
      })),
    ];
    const soonItem = todays.filter((i) => !i.counts && i.start >= now - SOON_WINDOW).sort((a, b) => a.start - b.start)[0];
    const bookedToday = new Map(placements.filter((p) => p.date === today && !p.completed && !p.missed).map((p) => [p.workItemId, p]));
    const fillable = [...(active.data?.values() ?? [])]
      .filter((r) => !r.done && !r.readOnly && r.triage === "planned")
      .map((r) => ({ record: r, anyTime: bookedToday.get(r.id) ?? null }))
      .filter(({ record, anyTime }) => (anyTime ? anyTime.start === undefined : !record.latestReserved || record.latestReserved < today) && !groups.slipped.some((e) => e.row.id === record.id));

    const day = capacity.data ?? null;
    return {
      today, now, day, fit: day ? fitOf(day, now) : null, groups, meetings, agenda,
      soon: soonItem ? { id: soonItem.id, title: soonItem.title, start: soonItem.start } : null,
      fillable, records, placements,
      portfolio: feed.data?.portfolio ?? null,
      loading: capacity.isLoading || feed.isLoading || active.isLoading,
      error: capacity.error ?? feed.error ?? active.error,
      retry: () => { void capacity.refetch(); void feed.refetch(); void active.refetch(); void finished.refetch(); },
    };
  }, [today, now, timeZone, capacity, feed, active, finished, rowOf, sourceRef, focusWorkId]);
}
