import type { CSSProperties } from "react";
import { useQuery } from "@tanstack/react-query";
import { refreshPortfolioSchedule, type PortfolioOwnerWorkItem } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { calendarCategoryHue } from "../../lib/calendarCategoryColor";
import { PortfolioOwnerDetails } from "./PortfolioOwnerDetails";
import { PortfolioScheduleEventMarker, portfolioScheduleEventCanShowAsDate, portfolioScheduleEventDate } from "./PortfolioScheduleEventMarker";

export function portfolioDueDate(item: PortfolioOwnerWorkItem) {
  const value = item.eventTime.value;
  if (item.eventTime.meaning !== "wanted-by" || item.eventTime.precision !== "date" || !value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return "";
  const [year, month, day] = value.split("-").map(Number);
  const parsed = new Date(Date.UTC(year!, month! - 1, day!));
  return parsed.getUTCFullYear() === year && parsed.getUTCMonth() === month! - 1 && parsed.getUTCDate() === day ? value : "";
}

function titleFor(item: PortfolioOwnerWorkItem) {
  if (item.sourceId === "content-desk" && item.ownerMetadata?.privacyClass === "internal_project_metadata") {
    const context = item.ownerMetadata.completionMeaning;
    if (typeof context === "string" && context.trim()) return context.trim();
  }
  if (item.sourceId === "seo-optimizer" && item.privacyClass === "internal_project_metadata") {
    const context = item.ownerContext;
    if (typeof context === "string" && context.trim()) return context.trim();
  }
  return `${item.workIntent.semanticType || "Owner work"} · ${item.sourceItemId}`;
}

export function PortfolioDeadlineMarker({ item, workspaceDate, dueDate, staleProjection = false, showDate = false }: {
  item: PortfolioOwnerWorkItem;
  workspaceDate: string;
  dueDate?: string;
  staleProjection?: boolean;
  showDate?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const date = dueDate ?? portfolioDueDate(item);
  const overdue = date < workspaceDate;
  const freshness = staleProjection ? "stale" : item.sourceFreshness;
  const formattedDate = date ? new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeZone: "UTC" }).format(new Date(`${date}T12:00:00Z`)) : "";

  return <article className={`calendar-source-deadline${overdue ? " is-overdue" : ""}`} data-overdue={overdue} data-testid="calendar-source-deadline" key={item.id} style={{ "--calendar-category-hue": calendarCategoryHue(`${item.sourceId}/${item.workIntent.semanticType || "unknown"}`) } as CSSProperties}>
    <span className="calendar-source-badge">{overdue && `${t(strings.portfolioCalendar.overdue)} · `}{t(strings.portfolioCalendar.deadline)} · {item.sourceId} / {item.workIntent.semanticType || t(strings.portfolioCalendar.unknownCategory)}</span>
    <strong>{titleFor(item)}</strong>
    {showDate && <time dateTime={date}>{t(strings.portfolioCalendar.dueOn, { date: formattedDate })}</time>}
    <small>{t(strings.portfolioCalendar.dueBoundary)}</small>
    <details>
      <summary>{t(strings.portfolioCalendar.details)}</summary>
      <p>{t(strings.portfolioCalendar.sourceItem, { id: item.sourceItemId, revision: item.revision })}</p>
      <p>{t(strings.portfolioCalendar.freshness, { freshness, completeness: item.sourceCompleteness })}</p>
      <p>{item.effort?.state === "known" && Number.isFinite(item.effort.minutes) && item.effort.minutes >= 0
        ? t(strings.portfolioCalendar.effortMinutes, { minutes: item.effort.minutes })
        : t(strings.portfolioCalendar.effortUnknown)}</p>
      <p>{item.dependencies?.state === "known"
        ? t(strings.portfolioCalendar.dependenciesKnown, { dependencies: item.dependencies.items.join(", ") || t(strings.portfolioCalendar.none) })
        : t(strings.portfolioCalendar.dependenciesUnknown)}</p>
      <PortfolioOwnerDetails item={item} />
      {item.portfolioRef && <p>{t(strings.portfolioCalendar.portfolioRef, { line: item.portfolioRef.line, milestone: item.portfolioRef.milestone })}</p>}
    </details>
  </article>;
}

function PortfolioDeadlineList({ workspaceDate, startDate, endDateExclusive }: {
  workspaceDate: string;
  startDate?: string;
  endDateExclusive?: string;
}) {
  const { t } = useTranslation();
  const query = useQuery({ queryKey: ["portfolio-schedule"], queryFn: refreshPortfolioSchedule, retry: false, refetchInterval: 60_000 });
  const feed = query.data?.lastGood ?? query.data?.current;
  const ownerItems = feed?.ownerWork?.items ?? [];
  const datedItems = ownerItems.map((item) => ({ item, date: portfolioDueDate(item) })).filter(({ date }) => date);
  const undatedCount = ownerItems.length - datedItems.length;
  const ranged = Boolean(startDate && endDateExclusive);
  const rows = datedItems
    .filter(({ date }) => date && (ranged ? date >= startDate! && date < endDateExclusive! : date <= workspaceDate))
    .sort((left, right) => left.date.localeCompare(right.date) || left.item.sourceId.localeCompare(right.item.sourceId) || left.item.sourceItemId.localeCompare(right.item.sourceItemId));

  const testId = ranged ? "calendar-deadline-range" : "calendar-deadline-attention";
  const emptyMessage = !feed
    ? strings.portfolioCalendar.projectionNotAvailable
    : !feed.ownerWork
      ? strings.portfolioCalendar.ownerWorkNotProvided
      : !ownerItems.length
        ? strings.portfolioCalendar.noOwnerWork
        : !datedItems.length
          ? strings.portfolioCalendar.workNeedsDateMeaning
          : strings.portfolioCalendar.noDeadlinesForView;
  return <section className="calendar-deadline-attention" aria-labelledby={`${testId}-heading`} data-testid={testId}>
    <h2 id={`${testId}-heading`}>{t(ranged ? strings.portfolioCalendar.rangeHeading : strings.portfolioCalendar.attentionHeading)}</h2>
    {query.isLoading && !feed && <p role="status">{t(strings.portfolioCalendar.loading)}</p>}
    {query.isError && <p role="status">{t(strings.portfolioCalendar.sourceUnavailable)}</p>}
    {rows.length > 0 && <div className="calendar-deadline-attention-list">{rows.map(({ item, date }) => <PortfolioDeadlineMarker
      key={item.id}
      item={item}
      dueDate={date}
      workspaceDate={workspaceDate}
      staleProjection={query.isError || query.data?.observation.state !== "fresh"}
      showDate
    />)}</div>}
    {undatedCount > 0 && <p role="note">{t(strings.portfolioCalendar.workNeedsDateMeaning, { count: undatedCount })}</p>}
    {!rows.length && !query.isLoading && !query.isError && <p>{emptyMessage === strings.portfolioCalendar.workNeedsDateMeaning
      ? t(emptyMessage, { count: undatedCount })
      : t(emptyMessage)}</p>}
    {!rows.length && query.isError && !feed && <p>{t(strings.portfolioCalendar.projectionNotAvailable)}</p>}
  </section>;
}

function PortfolioScheduleEventList({ workspaceDate, timezone, startDate, endDateExclusive }: {
  workspaceDate: string;
  timezone: string;
  startDate?: string;
  endDateExclusive?: string;
}) {
  const { t } = useTranslation();
  const query = useQuery({ queryKey: ["portfolio-schedule"], queryFn: refreshPortfolioSchedule, retry: false, refetchInterval: 60_000 });
  const feed = query.data?.lastGood ?? query.data?.current;
  const stale = query.isError || query.data?.observation.state !== "fresh";
  const ranged = Boolean(startDate && endDateExclusive);
  const dated = (feed?.events ?? [])
    .filter(portfolioScheduleEventCanShowAsDate)
    .map((event) => ({ event, date: portfolioScheduleEventDate(event, timezone) }))
    .filter(({ date }) => date && (ranged
      ? date >= (startDate ?? "") && date < (endDateExclusive ?? "")
      : date <= workspaceDate))
    .sort((left, right) => left.date.localeCompare(right.date) || left.event.title.localeCompare(right.event.title));
  const unsupported = (feed?.events ?? []).filter((event) => !portfolioScheduleEventCanShowAsDate(event)).length;
  return <section className="calendar-deadline-attention calendar-source-schedule-attention" aria-labelledby="calendar-source-schedule-heading" data-testid="calendar-source-schedule-attention">
    <h2 id="calendar-source-schedule-heading">{t(strings.portfolioCalendar.scheduleHeading)}</h2>
    {query.isLoading && !feed && <p role="status">{t(strings.portfolioCalendar.loading)}</p>}
    {query.isError && <p role="status">{t(strings.portfolioCalendar.sourceUnavailable)}</p>}
    {unsupported > 0 && <p role="note">{t(strings.portfolioCalendar.scheduleMeaningUnresolved, { count: unsupported })}</p>}
    {dated.map(({ event, date }) => <PortfolioScheduleEventMarker
      key={event.id}
      event={event}
      date={date}
      timezone={timezone}
      freshness={stale ? "stale" : query.data?.observation.freshness ?? "unknown"}
      completeness={feed?.completeness ?? "unknown"}
    />)}
    {feed && !dated.length && !unsupported && !query.isError && <p>{t(strings.portfolioCalendar.scheduleEmpty)}</p>}
    {!feed && !query.isLoading && <p role="status">{t(strings.portfolioCalendar.projectionNotAvailable)}</p>}
  </section>;
}

export function PortfolioDayDeadlines({ workspaceDate, timezone }: { workspaceDate: string; timezone: string }) {
  return <>
    <PortfolioDeadlineList workspaceDate={workspaceDate} />
    <PortfolioScheduleEventList workspaceDate={workspaceDate} timezone={timezone} />
  </>;
}

export function PortfolioRangeDeadlines({ workspaceDate, timezone, startDate, endDateExclusive }: {
  workspaceDate: string;
  timezone: string;
  startDate: string;
  endDateExclusive: string;
}) {
  return <>
    <PortfolioDeadlineList workspaceDate={workspaceDate} startDate={startDate} endDateExclusive={endDateExclusive} />
    <PortfolioScheduleEventList workspaceDate={workspaceDate} timezone={timezone} startDate={startDate} endDateExclusive={endDateExclusive} />
  </>;
}
