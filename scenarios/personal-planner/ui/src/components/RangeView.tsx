import type { Allocation } from "../api/calendar";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { scheduleDateLabel } from "../lib/scheduleRange";

const copy = strings.planRanges;
type AcceptedView = "week" | "agenda" | "timeline";

function clock(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

export function RangeView({ view, query, loading, error }: {
  view: AcceptedView;
  query: readonly Allocation[];
  loading: boolean;
  error: boolean;
}) {
  const { t, i18n } = useTranslation();
  if (loading) return <p className="planner-range-status" role="status">{t(copy.loading)}</p>;
  if (error) return <p className="planner-range-status" role="alert">{t(copy.error)}</p>;
  if (!query.length) return <EmptyState className="planner-empty-state" title={t(copy.empty)} />;

  const dateFormat = new Intl.DateTimeFormat(i18n.resolvedLanguage, { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" });
  const showDate = (date: string) => scheduleDateLabel(date, dateFormat);
  const ordered = [...query].sort((a, b) =>
    a.localDate.localeCompare(b.localDate) || Number(a.dated) - Number(b.dated) || a.startMinutes - b.startMinutes);
  const renderEntry = (entry: Allocation) => (
    <article className="plan-range-item" key={entry.id}>
      <span>{view !== "week" && <>{showDate(entry.localDate)} · </>}{entry.dated ? t(copy.dateOnly) : clock(entry.startMinutes)}</span>
      <strong>{entry.title}</strong>
      <small>{t(copy.duration, { minutes: entry.durationMinutes })} · {entry.sourceLabel || t(copy.planner)}{entry.locked && ` · ${t(strings.schedulePlanning.locked)}`}</small>
    </article>
  );
  const byDate = new Map<string, Allocation[]>();
  if (view === "week") {
    for (const entry of ordered) {
      const entries = byDate.get(entry.localDate);
      if (entries) entries.push(entry);
      else byDate.set(entry.localDate, [entry]);
    }
  }

  return (
    <div className={`plan-range plan-range-${view}`} aria-label={t(copy[view])}>
      {view === "week" && Array.from(byDate, ([date, entries]) => (
        <section key={date}><h2>{showDate(date)}</h2>{entries.map(renderEntry)}</section>
      ))}
      {view === "agenda" && <section><h2>{t(copy.upcoming)}</h2>{ordered.map(renderEntry)}</section>}
      {view === "timeline" && ordered.map(renderEntry)}
    </div>
  );
}
