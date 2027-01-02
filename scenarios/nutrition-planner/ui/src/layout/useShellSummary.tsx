import { useEffect, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { listFastOccurrences } from "../api/fasting";
import { weeklyShoppingQuery } from "../features/groceries/shoppingQuery";
import { ensureWorkspace } from "../api/workspace";
import { strings } from "../consts/strings";
import { outstandingCount } from "../features/groceries/shoppingLine";
import { useTranslation } from "../i18n";
import { localDateString, nextSevenDates } from "../lib/dates";
import { NoochIcon } from "../nooch/icons";

const minute = 60_000;
type Window = { start: number; end: number };

function useFastingMini(windows: Window[], now: number) {
  const { t, i18n } = useTranslation();
  const active = windows.find(({ start, end }) => start <= now && now < end);
  const next = windows.find(({ start }) => start > now);
  const previous = windows.filter(({ end }) => end <= now).pop();
  // Only show an eating window between actual fasts, never across skipped days.
  const eating = previous && next && next.start - previous.end < 24 * 60 * minute
    ? { start: previous.end, end: next.start } : undefined;
  const period = active ?? eating;
  if (!period) return null;
  const progress = (now - period.start) / (period.end - period.start);
  const title = t(active ? strings.today.board.fasting : strings.today.board.fastOpen);
  const clock = new Intl.DateTimeFormat(i18n.language, { hour: "numeric", minute: "2-digit" });
  const duration = (ms: number) => {
    const minutes = Math.floor(ms / minute);
    return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, "0")}`;
  };
  const detail = active
    ? `${duration(now - period.start)} / ${duration(period.end - period.start)}`
    : `${clock.format(period.start)} – ${clock.format(period.end)}`;
  return <Link className="nowchip" to="/nutrition#nutrition-fasting" title={title} aria-label={`${title}, ${detail}`}>
    <span aria-hidden="true" style={{ position: "relative", display: "grid", placeItems: "center" }}>
      <svg width="34" height="34" viewBox="0 0 34 34" fill="none" strokeWidth="4">
        <circle cx="17" cy="17" r="15" stroke="var(--fill2)" />
        <circle cx="17" cy="17" r="15" stroke={active ? "var(--ink)" : "var(--ok)"} pathLength="1"
          strokeDasharray={`${progress} 1`} strokeLinecap="round" transform="rotate(-90 17 17)" />
      </svg>
      <span style={{ position: "absolute", color: "var(--ink2)" }}><NoochIcon name={active ? "fast" : "meals"} size={14} /></span>
    </span>
    <span className="now-t col" style={{ minWidth: 0 }}>
      <span className="h clip">{title}</span><span className="xs mut tnum clip">{detail}</span>
    </span>
  </Link>;
}

function offsetDate(day: string, delta: number) {
  const date = new Date(day + "T12:00:00");
  date.setDate(date.getDate() + delta);
  return localDateString(date);
}

export function useShellSummary(enabled: boolean): { demoActive: boolean; groceryCount: number; fasting: ReactNode } {
  const { pathname, search } = useLocation();
  const defaultTrip = pathname === "/groceries" && !search;
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!enabled) return;
    const tick = () => setNow(Date.now());
    tick();
    const timer = window.setInterval(tick, minute);
    window.addEventListener("focus", tick);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener("focus", tick);
    };
  }, [enabled]);
  const dates = nextSevenDates(new Date(now));
  const day = dates[0];
  const { data: workspaceId } = useQuery({
    queryKey: ["shell", "workspace"], queryFn: async () => (await ensureWorkspace()).id,
    enabled, staleTime: Infinity, retry: false,
  });
  const options = { enabled: enabled && Boolean(workspaceId), retry: false, staleTime: minute };
  const { data: groceryCount } = useQuery({
    ...options,
    enabled: options.enabled && !defaultTrip,
    ...weeklyShoppingQuery(workspaceId ?? "", day),
    select: outstandingCount,
    refetchInterval: pathname === "/groceries" ? minute : 5 * minute,
  });
  const { data: windows } = useQuery({
    ...options,
    queryKey: ["shell", "fasting", workspaceId, day],
    queryFn: async () => {
      const result = await listFastOccurrences(workspaceId ?? "", offsetDate(day, -2), offsetDate(day, 2));
      return result.occurrences.map(item => ({ start: Date.parse(item.startAt), end: Date.parse(item.endAt) }))
        .filter(item => item.start < item.end).sort((a, b) => a.start - b.start);
    },
    refetchInterval: pathname === "/nutrition" ? minute : 15 * minute,
  });
  return {
    demoActive: workspaceId === "nooch-demo",
    groceryCount: enabled ? groceryCount ?? 0 : 0,
    fasting: useFastingMini(enabled && windows ? windows : [], now),
  };
}
