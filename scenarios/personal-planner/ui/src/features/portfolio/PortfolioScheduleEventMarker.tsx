import type { CSSProperties } from "react";
import type { PortfolioSchedule } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { calendarCategoryHue } from "../../lib/calendarCategoryColor";

export type PortfolioScheduleEvent = PortfolioSchedule["events"][number];
const knownEventKinds = new Set(["publication", "seo", "review", "commerce", "jobs", "production"]);

export function portfolioScheduleEventDate(event: PortfolioScheduleEvent, calendarTimezone: string) {
  const instant = new Date(event.at);
  if (!Number.isFinite(instant.getTime()) || !calendarTimezone) return "";
  try {
    const parts = new Intl.DateTimeFormat("en-US", {
      timeZone: calendarTimezone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).formatToParts(instant);
    const get = (type: Intl.DateTimeFormatPartTypes) => parts.find((part) => part.type === type)?.value ?? "";
    return `${get("year")}-${get("month")}-${get("day")}`;
  } catch {
    return "";
  }
}

export function portfolioScheduleEventCanShowAsDate(event: PortfolioScheduleEvent) {
  return !event.timeMeaning || event.timeMeaning === "unspecified";
}

export function PortfolioScheduleEventMarker({ event, date, timezone, freshness, completeness }: {
  event: PortfolioScheduleEvent;
  date: string;
  timezone: string;
  freshness: string;
  completeness: string;
}) {
  const { t, i18n } = useTranslation();
  const formattedDate = new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeZone: "UTC" })
    .format(new Date(`${date}T12:00:00Z`));
  const kind = event.kind || "unclassified";
  const category = event.channel || kind;

  return <article
    className="calendar-source-deadline calendar-source-schedule-item"
    data-testid="calendar-source-schedule-item"
    data-source-event-id={event.id}
    data-source-date={date}
    data-time-meaning={event.timeMeaning || "unspecified"}
    style={{ "--calendar-category-hue": calendarCategoryHue(category) } as CSSProperties}
  >
    <span className="calendar-source-badge">{t(strings.portfolioCalendar.scheduleItem)} · {category}</span>
    <strong>{event.title}</strong>
    <time dateTime={date}>{t(strings.portfolioCalendar.scheduleDate, { date: formattedDate })}</time>
    <small>{t(strings.portfolioCalendar.scheduleDateOnly)}</small>
    <details>
      <summary>{t(strings.portfolioCalendar.scheduleDetails)}</summary>
      <p>{t(strings.portfolioCalendar.scheduleStatus, { status: event.status })}</p>
      <p>{t(strings.portfolioCalendar.scheduleFreshness, { freshness, completeness })}</p>
      <p>{t(strings.portfolioCalendar.effortUnknown)}</p>
      <p>{t(strings.portfolioCalendar.dependenciesUnknown)}</p>
      <p>{t(strings.portfolioCalendar.ownerLinkUnavailable)}</p>
      {event.timeMeaning && <p>{t(strings.portfolioSchedule.timeMeaning, { meaning: event.timeMeaning })} {t(strings.portfolioSchedule.unscheduledTimeNotice)}</p>}
      {event.source && <p>{t(strings.portfolioSchedule.source, { id: event.source.id })}</p>}
      {event.portfolioRef && <p>{t(strings.portfolioCalendar.portfolioRef, { line: event.portfolioRef.line, milestone: event.portfolioRef.milestone })}</p>}
      {event.kind && !knownEventKinds.has(event.kind) && <p>{t(strings.portfolioSchedule.unclassifiedKind, { kind: event.kind })}</p>}
      {(event.operator_action || event.agent_action || event.done_when || event.milestone_title) && <details>
        <summary>{t(strings.portfolioSchedule.actions)}</summary>
        {event.operator_action && <p><strong>{t(strings.portfolioSchedule.operator)}</strong> · {event.operator_action}</p>}
        {event.agent_action && <p><strong>{t(strings.portfolioSchedule.agents)}</strong> · {event.agent_action}</p>}
        {event.done_when && <p><strong>{t(strings.portfolioSchedule.doneWhen)}</strong> · {event.done_when}</p>}
        {event.milestone_title && <p><strong>{t(strings.portfolioSchedule.milestone)}</strong> · {event.milestone_title}</p>}
      </details>}
      <small>{t(strings.portfolioCalendar.scheduleDoesNotReserve)}</small>
    </details>
    <small className="calendar-source-timezone">{t(strings.portfolioCalendar.calendarTimezone, { timezone })}</small>
  </article>;
}
