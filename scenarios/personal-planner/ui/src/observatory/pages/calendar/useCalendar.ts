import { useCallback, useMemo, type KeyboardEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { useTranslation } from "../../../i18n";
import { OWN_SOURCE_LABELS, useCalendarSources, type SourceRow } from "../../data/sources";
import { useCalendarFeed, useDayLoads } from "../../data/calendar";
import { useWorkspaceProfile } from "../../data/settings";
import { useWorkspaceNow } from "../../data/today";
import { hourRange, isFyi, isVisible, spanOf, viewRange, visibleDays, type CalSource, type CalView, type SourceOf } from "../../model/calendar";
import { monthGrid, type IsoDate, type WeekStartDay } from "../../model/time";
import { useAppearance } from "../../state/appearance";
import { usePreferences } from "../../state/preferences";


const VIEWS: readonly CalView[] = ["day", "week", "month"];

/**
 * Where the calendar is looking: the anchor day lives in the address
 * (`?day=`), so a link or the schedule preview can open any week. Desktop's
 * view is a workspace preference; the phone keeps its own (`?pv=`, day first),
 * as in v4.
 */
export function useCalendarPlace() {
  const [params, setParams] = useSearchParams();
  // Today and now are the workspace's (its time zone), the same rule Today uses.
  const { today } = useWorkspaceNow();
  const first: WeekStartDay = useWorkspaceProfile().data?.weekStart ?? "monday";
  const { device } = useAppearance();
  const { prefs, updateCalendar } = usePreferences();
  const phone = device === "phone";
  const raw = params.get("day");
  const anchor = raw && /^\d{4}-\d{2}-\d{2}$/.test(raw) ? raw : today;
  const pv = params.get("pv") as CalView | null;
  const view: CalView = phone ? (pv && VIEWS.includes(pv) ? pv : "day") : prefs.calendar.view;

  const go = useCallback((change: { day?: IsoDate; view?: CalView }) => {
    if (change.view && !phone) updateCalendar({ view: change.view });
    setParams((p) => {
      const next = new URLSearchParams(p);
      if (change.day) next.set("day", change.day);
      if (change.view && phone) next.set("pv", change.view);
      return next;
    }, { replace: true });
  }, [phone, setParams, updateCalendar]);

  return { anchor, view, today, phone, first, go };
}

/** Calendar sources keyed by id, plus a resolver for the model. */
export function useSources(): { rows: SourceRow[]; sourceOf: SourceOf; nameOf: (row: SourceRow) => string } {
  const { t } = useTranslation();
  const { data } = useCalendarSources();
  return useMemo(() => {
    const rows = data ?? [];
    const byId = new Map<string, CalSource>(rows.map((r) => [r.id, { id: r.id, color: r.color, kind: r.kind, locked: r.locked }]));
    const nameOf = (row: SourceRow) => {
      const own = OWN_SOURCE_LABELS[row.id];
      return own ? t(own.name) : row.name;
    };
    return { rows, sourceOf: (id: string) => byId.get(id), nameOf };
  }, [data, t]);
}

/** Click and Enter/Space for the calendar's pressable blocks (v4 draws them as divs). */
export function pressable(onPress: () => void) {
  return {
    role: "button" as const,
    tabIndex: 0,
    onClick: (e: { stopPropagation: () => void }) => { e.stopPropagation(); onPress(); },
    onKeyDown: (e: KeyboardEvent) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault();
      e.stopPropagation();
      onPress();
    },
  };
}

/**
 * Everything the calendar shows for where it is looking: one feed read over
 * the anchor's month grid (covering the mini month and every view of it),
 * the capacity engine's figures for the visible range, the visible items and
 * the hour range. Page and panels share it; reads are cached.
 */
export function useCalendarModel() {
  const place = useCalendarPlace();
  const { now } = useWorkspaceNow();
  const { prefs } = usePreferences();
  const cal = prefs.calendar;
  const { sourceOf } = useSources();
  const { anchor, view, first } = place;
  const [gridFrom, gridThrough] = spanOf(monthGrid(anchor, first));
  const feed = useCalendarFeed(gridFrom, gridThrough);
  const [from, through] = viewRange(view, anchor, first);
  const loads = useDayLoads(from, through).data;
  const hidden = useMemo(() => new Set(cal.hidden), [cal.hidden]);
  const items = useMemo(() => (feed.data?.items ?? []).filter((i) => isVisible(i, hidden, sourceOf)), [feed.data, hidden, sourceOf]);
  const days = useMemo(() => visibleDays(view, anchor, cal.weekends, first), [view, anchor, cal.weekends, first]);
  const yours = useMemo(() => {
    const shown = new Set(days);
    const windows = days.flatMap((d) => loads?.get(d)?.windows ?? []);
    const mine = items.filter((i) => shown.has(i.date) && !i.dateOnly && !i.anyTime && !isFyi(i, sourceOf));
    return hourRange("yours", windows, mine);
  }, [days, loads, items, sourceOf]);
  const range = cal.hours === "full" ? hourRange("full", [], []) : yours;
  return { ...place, now, sourceOf, feed, loads, items, days, range, yours };
}
