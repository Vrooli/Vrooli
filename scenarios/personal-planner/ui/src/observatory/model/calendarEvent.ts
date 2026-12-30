import type { CalendarEvent, CalendarEventInput } from "../../api/calendar";
import { addDays, type IsoDate } from "./time";
import { isIanaTimezone, isIsoDate, localParts, matchingInstants, MAX_EVENT_MINUTES } from "./nutritionHandoff";

/** One manual event form; reviewed as-is before a create key is bound to it. */
export type ManualEventDraft = {
  title: string;
  notes: string;
  date: IsoDate;
  endDate: IsoDate;
  start: string;
  minutes: number;
  timezone: string;
  allDay: boolean;
  availability: "busy" | "free";
  fold: number | null;
};

export type ManualEventProblem = "title" | "date" | "time" | "fold" | "length" | "zone" | "end";

export const MANUAL_EVENT_MAX_MINUTES = MAX_EVENT_MINUTES;

export const emptyManualEventDraft = (date: IsoDate, timezone: string, start = "09:00"): ManualEventDraft => ({
  title: "", notes: "", date, endDate: addDays(date, 1), start, minutes: 60, timezone,
  allDay: false, availability: "busy", fold: null,
});

/** The wall times this draft can mean (none in a spring-forward gap, two in a fold). */
export function draftInstants(draft: ManualEventDraft): Date[] {
  if (draft.allDay || !isIanaTimezone(draft.timezone)) return [];
  return matchingInstants(draft.date, draft.start, draft.timezone);
}

/** First thing blocking review, in the order the owner meets the fields. */
export function manualEventProblem(draft: ManualEventDraft): ManualEventProblem | null {
  if (!draft.title.trim()) return "title";
  if (!isIsoDate(draft.date)) return "date";
  if (draft.allDay) {
    if (!isIsoDate(draft.endDate) || draft.endDate <= draft.date) return "end";
    return null;
  }
  if (!isIanaTimezone(draft.timezone)) return "zone";
  const instants = draftInstants(draft);
  if (!instants.length) return "time";
  if (instants.length > 1 && draft.fold === null) return "fold";
  if (!Number.isInteger(draft.minutes) || draft.minutes < 1 || draft.minutes > MANUAL_EVENT_MAX_MINUTES) return "length";
  return null;
}

/** The exact create/update payload; provenance fields are intentionally not copied onto manual edits. */
export function manualEventInput(draft: ManualEventDraft, existing?: Pick<CalendarEvent, "subject" | "location" | "event_kind">): CalendarEventInput | null {
  if (manualEventProblem(draft)) return null;
  const common = {
    title: draft.title.trim(), subject: existing?.subject ?? "", notes: draft.notes, location: existing?.location ?? "",
    event_kind: existing?.event_kind ?? "personal", availability: draft.availability, timezone: draft.timezone, all_day: draft.allDay,
  } as const;
  if (draft.allDay) {
    return { ...common, start_date: draft.date, end_date_exclusive: draft.endDate, start_at: "", end_at: "" };
  }
  const start = draftInstants(draft)[draft.fold ?? 0];
  if (!start) return null;
  return {
    ...common, start_date: "", end_date_exclusive: "",
    start_at: start.toISOString(),
    end_at: new Date(start.getTime() + draft.minutes * 60_000).toISOString(),
  };
}

/** Fill the editor from an accepted event without taking ownership of its server revision. */
export function draftOfManualEvent(event: CalendarEvent): ManualEventDraft {
  if (event.all_day) {
    return {
      title: event.title, notes: event.notes, date: event.start_date, endDate: event.end_date_exclusive,
      start: "09:00", minutes: 60, timezone: event.timezone, allDay: true, availability: event.availability, fold: null,
    };
  }
  const local = localParts(new Date(event.start_at), event.timezone);
  const instants = matchingInstants(local.date, local.time, event.timezone);
  const at = instants.findIndex((instant) => instant.getTime() === Date.parse(event.start_at));
  return {
    title: event.title, notes: event.notes, date: local.date, endDate: addDays(local.date, 1), start: local.time,
    minutes: Math.max(1, Math.round((Date.parse(event.end_at) - Date.parse(event.start_at)) / 60_000)),
    timezone: event.timezone, allDay: false, availability: event.availability, fold: instants.length > 1 && at >= 0 ? at : null,
  };
}

/** A lookup by key belongs to this reviewed payload only when the durable fields match. */
export function sameCalendarEventInput(event: CalendarEvent, input: CalendarEventInput): boolean {
  const eventKind = event.event_kind ?? "personal";
  const inputKind = input.event_kind ?? "personal";
  if (event.title.trim() !== input.title.trim() || event.notes !== input.notes || !even(event.subject, input.subject)
    || !even(event.location, input.location) || event.availability !== input.availability || event.timezone !== input.timezone || event.all_day !== input.all_day
    || eventKind !== inputKind) return false;
  if (input.all_day) {
    return event.start_date === input.start_date && event.end_date_exclusive === input.end_date_exclusive;
  }
  return Date.parse(event.start_at) === Date.parse(input.start_at) && Date.parse(event.end_at) === Date.parse(input.end_at);
}

const even = (a: string | undefined, b: string | undefined) => (a ?? "") === (b ?? "");
