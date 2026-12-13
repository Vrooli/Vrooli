import { useMemo, useRef, useState, type CSSProperties, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { CalendarEventRequestError, createCalendarEvent, fetchAllocations, fetchCalendarEvent, fetchCalendarEvents, lookupCalendarEventByIdempotencyKey, setCalendarEventCanceled, updateCalendarEvent, type Allocation, type CalendarEvent, type CalendarEventInput, type NutritionOrigin } from "../api/calendar";
import { refreshPortfolioSchedule } from "../api/portfolioRead";
import type { NutritionCalendarHandoff } from "../lib/nutritionCalendarHandoff";
import { PortfolioDeadlineMarker, portfolioDueDate } from "../features/portfolio/PortfolioDeadlineMarker";
import { PortfolioScheduleEventMarker, portfolioScheduleEventCanShowAsDate, portfolioScheduleEventDate } from "../features/portfolio/PortfolioScheduleEventMarker";
import { calendarCategoryHue } from "../lib/calendarCategoryColor";
import type { Commitment } from "../api/commitments";
import { CommitmentDeadlineMarker, CommitmentDueWorkAction } from "../features/commitments/CommitmentCalendarMarkers";
import { commitmentDueDate } from "../lib/commitmentCalendar";

type Draft = Omit<CalendarEventInput, "created_at" | "updated_at" | "event_kind"> & { event_kind: NonNullable<CalendarEvent["event_kind"]> };
const EMPTY_DRAFT: Draft = { title: "", subject: "", notes: "", event_kind: "personal", availability: "busy", timezone: "", all_day: true, start_date: "", end_date_exclusive: "", start_at: "", end_at: "" };

function dateString(date: Date) { return `${date.getUTCFullYear()}-${String(date.getUTCMonth() + 1).padStart(2, "0")}-${String(date.getUTCDate()).padStart(2, "0")}`; }
function shiftDate(value: string, days: number) {
  const [year = 0, month = 1, day = 1] = value.split("-").map(Number);
  return dateString(new Date(Date.UTC(year, month - 1, day + days, 12)));
}
function addMonths(value: string, amount: number) {
  const [year = 0, month = 1] = value.split("-").map(Number);
  return `${new Date(Date.UTC(year, month - 1 + amount, 1)).getUTCFullYear()}-${String(new Date(Date.UTC(year, month - 1 + amount, 1)).getUTCMonth() + 1).padStart(2, "0")}`;
}
function dateFromMonth(value: string, day = 1) {
  const [year = 0, month = 1] = value.split("-").map(Number);
  return dateString(new Date(Date.UTC(year, month - 1, day, 12)));
}
function eventTouchesDate(event: CalendarEvent, date: string) {
  if (event.all_day) return event.start_date <= date && date < event.end_date_exclusive;
  const start = new Date(event.start_at);
  const end = new Date(event.end_at);
  end.setMilliseconds(end.getMilliseconds() - 1);
  const localDate = (value: Date) => {
    const parts = new Intl.DateTimeFormat("en-CA", { timeZone: event.timezone, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(value);
    const part = (type: string) => parts.find((entry) => entry.type === type)?.value ?? "";
    return `${part("year")}-${part("month")}-${part("day")}`;
  };
  return localDate(start) <= date && date <= localDate(end);
}
function dateLabel(value: string) {
  const [year = 0, month = 1, day = 1] = value.split("-").map(Number);
  return new Intl.DateTimeFormat(undefined, { weekday: "long", month: "long", day: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(year, month - 1, day, 12)));
}
function monthLabel(value: string) {
  const [year = 0, month = 1] = value.split("-").map(Number);
  return new Intl.DateTimeFormat(undefined, { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(year, month - 1, 1)));
}
function clock(minutes: number) { return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`; }
function makeIdempotencyKey() {
  return typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `calendar-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}
function encodeKeyPart(value: string) { return Array.from(value, (character) => (character.codePointAt(0) ?? 0).toString(16).padStart(6, "0")).join(""); }
function isOwnerRequired(error: unknown): boolean {
  return error !== null && typeof error === "object"
    && "status" in error && error.status === 401
    && "code" in error && error.code === "unauthenticated";
}

export function CalendarMonth({ workspaceDate, timezone, initialDate, eventId, nutritionHandoff, nutritionHandoffError, onEditAllocation, commitments = [], commitmentsLoading = false, commitmentsUnavailable = false, onPreviewWork, previewDisabled = false }: {
  workspaceDate: string;
  timezone: string;
  initialDate?: string;
  eventId?: string | null;
  nutritionHandoff?: NutritionCalendarHandoff | null;
  nutritionHandoffError?: string;
  onEditAllocation?: (allocation: Allocation) => void;
  commitments?: readonly Commitment[];
  commitmentsLoading?: boolean;
  commitmentsUnavailable?: boolean;
  onPreviewWork?: (workItemIds: string[]) => void;
  previewDisabled?: boolean;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [selectedMonth, setMonth] = useState<string | null>(() => initialDate?.slice(0, 7) || null);
  const month = selectedMonth ?? workspaceDate.slice(0, 7);
  const rangeStart = dateFromMonth(month);
  const [year = 0, monthNumber = 1] = month.split("-").map(Number);
  const rangeEnd = dateFromMonth(month, new Date(Date.UTC(year, monthNumber, 0)).getUTCDate());
  const eventsQuery = useQuery({ queryKey: ["calendar-events", rangeStart, rangeEnd], queryFn: () => fetchCalendarEvents(rangeStart, rangeEnd) });
  const allocationsQuery = useQuery({ queryKey: ["calendar-allocations", rangeStart, rangeEnd], queryFn: () => fetchAllocations(rangeStart, rangeEnd) });
  const portfolioQuery = useQuery({
    queryKey: ["portfolio-schedule"],
    queryFn: refreshPortfolioSchedule,
    retry: false,
    refetchInterval: 60_000,
  });
  const [draft, setDraft] = useState<Draft>(() => nutritionHandoff ? {
    ...EMPTY_DRAFT,
    title: nutritionHandoff.title,
    notes: nutritionHandoff.notes,
    event_kind: nutritionHandoff.eventKind,
    timezone: nutritionHandoff.timezone,
    all_day: false,
    start_at: nutritionHandoff.startAt,
    end_at: nutritionHandoff.endAt,
  } : EMPTY_DRAFT);
  const [nutritionOriginDraft, setNutritionOriginDraft] = useState(() => ({
    workspace_id: nutritionHandoff?.origin.workspace_id ?? "",
    source_event_id: nutritionHandoff?.origin.source_event_id ?? "",
    plan_revision: nutritionHandoff?.origin.plan_revision ?? "",
    recipe_id: nutritionHandoff?.origin.recipe_id ?? "",
    recipe_revision: nutritionHandoff?.origin.recipe_revision ?? "",
  }));
  const [selectedDate, setSelectedDate] = useState(nutritionHandoff?.localDate ?? "");
  const [editingID, setEditingID] = useState("");
  const pendingCreateKeyRef = useRef("");
  const [uncertainCreate, setUncertainCreate] = useState(false);
  const [checkingStatus, setCheckingStatus] = useState(false);
  const [message, setMessage] = useState("");
  const editingQuery = useQuery({ queryKey: ["calendar-event", editingID], queryFn: () => fetchCalendarEvent(editingID), enabled: Boolean(editingID) });
  const editingEvent = editingQuery.data;
  const linkedEvent = useQuery({
    queryKey: ["calendar-event", eventId],
    queryFn: () => fetchCalendarEvent(eventId ?? ""),
    enabled: Boolean(eventId),
    retry: false,
  });
  const nutritionCommandKey = nutritionHandoff
    ? `nutrition.v1.${encodeKeyPart(nutritionHandoff.origin.workspace_id)}.${encodeKeyPart(nutritionHandoff.origin.source_event_id)}`
    : "";
  const nutritionCommand = useQuery({
    queryKey: ["calendar-event-command", nutritionCommandKey],
    queryFn: () => lookupCalendarEventByIdempotencyKey(nutritionCommandKey),
    enabled: Boolean(nutritionCommandKey), retry: false, refetchOnWindowFocus: true,
  });

  const days = useMemo(() => {
    const firstWeekday = new Date(Date.UTC(year, monthNumber - 1, 1, 12)).getUTCDay();
    const mondayOffset = (firstWeekday + 6) % 7;
    const count = new Date(Date.UTC(year, monthNumber, 0)).getUTCDate();
    const first = shiftDate(rangeStart, -mondayOffset);
    const cells = Math.ceil((mondayOffset + count) / 7) * 7;
    return Array.from({ length: cells }, (_, index) => {
      const date = shiftDate(first, index);
      return { date, inMonth: date.slice(0, 7) === month };
    });
  }, [month, monthNumber, rangeStart, year]);

  const createMutation = useMutation({
    mutationFn: () => {
      if (!pendingCreateKeyRef.current) {
        pendingCreateKeyRef.current = nutritionHandoff
          ? `nutrition.v1.${encodeKeyPart(nutritionHandoff.origin.workspace_id)}.${encodeKeyPart(nutritionHandoff.origin.source_event_id)}`
          : makeIdempotencyKey();
      }
      const nutritionOrigin: NutritionOrigin | undefined = draft.event_kind === "personal" ? undefined : {
        contract_version: 1,
        workspace_id: nutritionOriginDraft.workspace_id,
        source_event_id: nutritionOriginDraft.source_event_id,
        event_kind: draft.event_kind,
        plan_revision: nutritionOriginDraft.plan_revision,
        ...(draft.event_kind === "meal" || draft.event_kind === "prep" || draft.event_kind === "cook" ? { recipe_id: nutritionOriginDraft.recipe_id, recipe_revision: nutritionOriginDraft.recipe_revision } : {}),
      };
      return nutritionOrigin
        ? createCalendarEvent(draft, pendingCreateKeyRef.current, undefined, nutritionOrigin)
        : createCalendarEvent(draft, pendingCreateKeyRef.current);
    },
    onSuccess: async (event) => {
      pendingCreateKeyRef.current = "";
      setUncertainCreate(false);
      setMessage(`Saved ${event.title} as event ${event.id}, revision ${event.revision}.`);
      if (nutritionHandoff) {
        const query = new URLSearchParams({ view: "month", event: event.id, date: nutritionHandoff.localDate });
        navigate(`/plan?${query.toString()}`, { replace: true });
      }
      setEditingID("");
      setSelectedDate("");
      setDraft(EMPTY_DRAFT);
      await queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
    },
    onError: (error) => {
      if (isOwnerRequired(error)) {
        setUncertainCreate(false);
        setMessage(t(strings.workspaceAccess.calendarWorkspace));
        return;
      }
      setUncertainCreate(true);
      setMessage("The save outcome could not be confirmed. Check its idempotency key before retrying.");
    },
  });
  const updateMutation = useMutation({
    mutationFn: ({ event, value }: { event: CalendarEvent; value: Draft }) => updateCalendarEvent(event.id, value, event.revision),
    onSuccess: async (event) => {
      setMessage(`Updated ${event.title} to revision ${event.revision}.`);
      setEditingID("");
      setDraft(EMPTY_DRAFT);
      await queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
      await queryClient.invalidateQueries({ queryKey: ["calendar-event", event.id] });
    },
    onError: () => setMessage("This event changed elsewhere or the save could not be confirmed. Your draft is still here; reopen the event to load its current revision before retrying."),
  });
  const cancelMutation = useMutation({
    mutationFn: (event: CalendarEvent) => setCalendarEventCanceled(event, !event.canceled),
    onSuccess: async (_, event) => {
      setMessage(event.canceled ? `Restored ${event.title}.` : `Canceled ${event.title}.`);
      setEditingID("");
      await queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
      await queryClient.invalidateQueries({ queryKey: ["calendar-event", event.id] });
    },
    onError: () => setMessage("This event changed elsewhere or its cancellation could not be confirmed. Reopen it to load the current revision."),
  });

  function startNewEvent(date: string) {
    if (!timezone) return;
    setSelectedDate(date);
    setEditingID("");
    setDraft({ ...EMPTY_DRAFT, timezone, start_date: date, end_date_exclusive: shiftDate(date, 1) });
    setNutritionOriginDraft({ workspace_id: "", source_event_id: "", plan_revision: "", recipe_id: "", recipe_revision: "" });
    pendingCreateKeyRef.current = "";
    setUncertainCreate(false);
    setMessage("");
  }
  function openEvent(event: CalendarEvent) {
    setSelectedDate("");
    setEditingID(event.id);
    setDraft({ title: event.title, subject: event.subject, notes: event.notes, event_kind: event.event_kind ?? "personal", availability: event.availability, timezone: event.timezone, all_day: event.all_day, start_date: event.start_date, end_date_exclusive: event.end_date_exclusive, start_at: event.start_at, end_at: event.end_at });
    setNutritionOriginDraft({ workspace_id: event.nutrition_origin?.workspace_id ?? "", source_event_id: event.nutrition_origin?.source_event_id ?? "", plan_revision: event.nutrition_origin?.plan_revision ?? "", recipe_id: event.nutrition_origin?.recipe_id ?? "", recipe_revision: event.nutrition_origin?.recipe_revision ?? "" });
    pendingCreateKeyRef.current = "";
    setUncertainCreate(false);
    setMessage("");
  }
  function changeDraft<K extends keyof Omit<Draft, "all_day">>(key: K, value: Draft[K]) {
    pendingCreateKeyRef.current = "";
    setDraft((current) => ({ ...current, [key]: value }));
  }
  function changeAllDay(allDay: boolean) {
    pendingCreateKeyRef.current = "";
    setDraft((current) => ({ ...current, all_day: allDay, start_date: allDay ? current.start_date : "", end_date_exclusive: allDay ? current.end_date_exclusive : "", start_at: allDay ? "" : current.start_at, end_at: allDay ? "" : current.end_at }));
  }
  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setMessage("");
    if (editingID && editingEvent) updateMutation.mutate({ event: editingEvent, value: draft });
    else {
      createMutation.mutate();
    }
  }

  async function checkCreateStatus() {
    if (!pendingCreateKeyRef.current) return;
    setCheckingStatus(true);
    try {
      const saved = await lookupCalendarEventByIdempotencyKey(pendingCreateKeyRef.current);
      if (saved) {
        setMessage(`The earlier save succeeded: ${saved.title}, event ${saved.id}, revision ${saved.revision}.`);
        setEditingID("");
        setSelectedDate("");
        setDraft(EMPTY_DRAFT);
        pendingCreateKeyRef.current = "";
        setUncertainCreate(false);
        await queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
      } else {
        setMessage("No event exists for this key yet. Retry the unchanged event; the same key will prevent a duplicate.");
      }
    } catch {
      setMessage("Event status is still unavailable. Keep this draft unchanged and check again before retrying.");
    } finally {
      setCheckingStatus(false);
    }
  }

  const events = eventsQuery.data ?? [];
  const calendarAllocations = allocationsQuery.data?.allocations ?? [];
  const portfolioFeed = portfolioQuery.data?.lastGood ?? portfolioQuery.data?.current;
  const portfolioHasSavedSchedule = Boolean(portfolioQuery.data?.lastGood);
  const portfolioHasCompleteFreshSchedule = Boolean(!portfolioQuery.isError && portfolioQuery.data
    && portfolioQuery.data.observation.state === "fresh"
    && portfolioQuery.data.observation.freshness === "fresh"
    && portfolioQuery.data.observation.availability === "available"
    && portfolioQuery.data.observation.completeness === "complete"
    && portfolioFeed?.completeness === "complete");
  const portfolioUnavailableWithoutSavedSchedule = !portfolioHasSavedSchedule && (
    portfolioQuery.isError || portfolioQuery.data?.observation.state === "unavailable"
      || portfolioQuery.data?.observation.state === "incompatible"
  );
  const portfolioEmptyState = portfolioHasSavedSchedule
    ? portfolioHasCompleteFreshSchedule
      ? strings.portfolioCalendar.calendarEmptyFresh
      : strings.portfolioCalendar.calendarEmptySaved
    : portfolioUnavailableWithoutSavedSchedule
      ? strings.portfolioCalendar.calendarEmptyUnavailable
      : portfolioQuery.data?.observation.state === "partial" || portfolioQuery.data?.observation.completeness === "partial"
        || portfolioFeed?.completeness === "partial"
        ? strings.portfolioCalendar.calendarEmptyPartial
        : portfolioHasCompleteFreshSchedule
          ? strings.portfolioCalendar.calendarEmptyFresh
          : strings.portfolioCalendar.calendarEmptyUnconfirmed;
  const ownerDeadlines = (portfolioFeed?.ownerWork?.items ?? []).filter((item) => portfolioDueDate(item));
  const ownerWorkProjectionIsStale = portfolioQuery.isError || (
    portfolioHasSavedSchedule
      ? portfolioQuery.data?.lastGoodFreshness !== "fresh"
      : portfolioQuery.data?.observation.freshness !== "fresh"
  );
  const scheduleEventDates = (portfolioFeed?.events ?? [])
    .filter(portfolioScheduleEventCanShowAsDate)
    .map((event) => ({ event, date: portfolioScheduleEventDate(event, timezone) }))
    .filter(({ date }) => date >= rangeStart && date <= rangeEnd)
    .sort((left, right) => left.date.localeCompare(right.date) || left.event.title.localeCompare(right.event.title));
  const monthDueCommitments = commitments
    .filter((commitment) => commitment.state === "active" || commitment.state === "proposed")
    .map((commitment) => ({ commitment, date: commitmentDueDate(commitment, timezone) }))
    .filter(({ date }) => date >= rangeStart && date <= rangeEnd)
    .sort((left, right) => left.date.localeCompare(right.date) || left.commitment.result.localeCompare(right.commitment.result));
  const active = editingID ? editingEvent : null;
  const pending = createMutation.isPending || updateMutation.isPending || cancelMutation.isPending;
  const selectedMissing = linkedEvent.error instanceof CalendarEventRequestError && linkedEvent.error.status === 404;
  return <section className="calendar-month" aria-label="Native calendar month">
    {nutritionHandoffError && !nutritionHandoff && <p role="alert" className="calendar-event-message">{nutritionHandoffError} No event was created.</p>}
    <header className="calendar-month-header">
      <div><span className="card-kicker">PERSONAL CALENDAR</span><h2>{monthLabel(month)}</h2></div>
      <nav aria-label="Calendar month navigation">
        <Button type="button" variant="secondary" onClick={() => setMonth(addMonths(month, -1))} aria-label="Previous month" data-testid="calendar-month-previous">‹</Button>
        <Button type="button" variant="secondary" onClick={() => setMonth(null)}>Today</Button>
        <Button type="button" variant="secondary" onClick={() => setMonth(addMonths(month, 1))} aria-label="Next month" data-testid="calendar-month-next">›</Button>
      </nav>
    </header>
    {onPreviewWork && <CommitmentDueWorkAction rows={monthDueCommitments} onPreviewWork={onPreviewWork} previewDisabled={previewDisabled} />}
    {eventId && linkedEvent.isLoading && <p role="status">{t(strings.plannerSearch.detailLoading)}</p>}
    {eventId && selectedMissing && <p role="status">{t(strings.plannerSearch.detailMissing)}</p>}
    {eventId && linkedEvent.isError && !selectedMissing && <div>
      <p role="alert">{t(strings.plannerSearch.detailUnavailable)}</p>
      <Button type="button" variant="secondary" onClick={() => void linkedEvent.refetch()}>{t(strings.plannerSearch.retry)}</Button>
    </div>}
    {linkedEvent.data && <div className="calendar-linked-event">
      <h3>{linkedEvent.data.title}</h3>
      {linkedEvent.data.canceled && <p role="status">This event is canceled at revision {linkedEvent.data.revision}. Its Nutrition Planner source is retained.</p>}
      {!linkedEvent.data.canceled && <Button type="button" variant="secondary" onClick={() => { if (linkedEvent.data) openEvent(linkedEvent.data); }}>{t(strings.plannerSearch.editEvent)}</Button>}
      {linkedEvent.data.canceled && <Button type="button" variant="secondary" disabled={pending} onClick={() => cancelMutation.mutate(linkedEvent.data!)}>Restore event</Button>}
    </div>}
    {nutritionHandoff && nutritionCommand.data && <div className="calendar-linked-event" role="status">
      <h3>Accepted Nutrition Planner event</h3>
      <p>{nutritionCommand.data.title} · event {nutritionCommand.data.id} · revision {nutritionCommand.data.revision}{nutritionCommand.data.canceled ? " · canceled" : ""}</p>
      <Button type="button" variant="secondary" onClick={() => openEvent(nutritionCommand.data!)}>{nutritionCommand.data.canceled ? "Review canceled event" : "Review accepted event"}</Button>
    </div>}
    {nutritionHandoff && nutritionCommand.isError && <p role="status">Could not check for an event already accepted from this Nutrition Planner source. No event was created.</p>}
    {eventsQuery.isLoading && <p role="status">Loading events for {monthLabel(month)}…</p>}
    {eventsQuery.isError && <p role="alert">Events for this month are unavailable. The month grid remains available while you retry.</p>}
    {allocationsQuery.isError && <p role="alert">{t(strings.planRanges.error)}</p>}
    <div className="calendar-month-weekdays" aria-hidden="true">{["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((day) => <span key={day}>{day}</span>)}</div>
    <div className="calendar-month-grid" data-testid="calendar-month-grid" aria-label={`${monthLabel(month)} dates`}>
      {days.map(({ date, inMonth }) => {
        const dayEvents = events.filter((event) => eventTouchesDate(event, date));
        const dayAllocations = calendarAllocations.filter((allocation) => allocation.localDate === date);
        const dayDeadlines = ownerDeadlines.filter((item) => portfolioDueDate(item) === date);
        const dayScheduleEvents = scheduleEventDates.filter(({ date: eventDate }) => eventDate === date);
        const dayCommitments = commitments.filter((commitment) => (commitment.state === "active" || commitment.state === "proposed") && commitmentDueDate(commitment, timezone) === date);
        return <section key={date} className={`calendar-day${inMonth ? "" : " outside-month"}${dayEvents.length || dayAllocations.length || dayDeadlines.length || dayScheduleEvents.length || dayCommitments.length ? " has-events" : ""}`} aria-label={dateLabel(date)}>
          <header><time dateTime={date}>{Number(date.slice(-2))}</time><Button type="button" variant="ghost" size="icon" shape="pill" disabled={!timezone} onClick={() => startNewEvent(date)} aria-label={`Add event on ${dateLabel(date)}`} data-testid={date === rangeStart ? "calendar-add-first-in-month" : undefined}>+</Button></header>
          {dayEvents.map((event) => <button type="button" className={`calendar-event ${event.availability}`} data-testid={event.all_day ? "calendar-event" : "calendar-timed-event"} data-event-title={event.title} key={event.id} onClick={() => openEvent(event)} aria-label={`Edit ${event.title}, event ${event.id}, ${event.subject || "no subject"}, revision ${event.revision}`} style={{ "--calendar-category-hue": calendarCategoryHue(event.event_kind || "personal") } as CSSProperties}>
            <strong>{event.title}</strong><small>{event.event_kind !== "personal" ? `${event.event_kind} · ` : ""}{event.subject || event.availability}{event.all_day ? " · all day" : ` · ${event.timezone}`}</small>{event.provider_event_id && <small>Source {event.provider_event_id}</small>}
          </button>)}
          {dayAllocations.map((allocation) => <button
            type="button"
            className={`calendar-event calendar-allocation${allocation.workCompleted ? " is-work-completed" : ""}`}
            data-testid="calendar-allocation"
            data-allocation-id={allocation.id}
            data-dated={allocation.dated}
            key={allocation.id}
            disabled={!onEditAllocation}
            onClick={() => onEditAllocation?.(allocation)}
            style={{ "--calendar-category-hue": calendarCategoryHue(allocation.sourceLabel || "personal-planner") } as CSSProperties}
          >
            <strong>{allocation.title}</strong>
            <small>{allocation.dated ? t(strings.planRanges.dateOnly) : clock(allocation.startMinutes)} · {t(strings.planRanges.duration, { minutes: allocation.durationMinutes })}</small>
            <small>{allocation.sourceLabel || t(strings.planRanges.planner)}{allocation.locked ? ` · ${t(strings.schedulePlanning.locked)}` : ""}{allocation.workCompleted ? ` · ${t(strings.portfolioCalendar.workCompleted)}` : ""}</small>
          </button>)}
          {dayDeadlines.map((item) => <PortfolioDeadlineMarker key={item.id} item={item} workspaceDate={workspaceDate} dueDate={date} staleProjection={ownerWorkProjectionIsStale} />)}
          {dayScheduleEvents.map(({ event, date: eventDate }) => <PortfolioScheduleEventMarker key={event.id} event={event} date={eventDate} timezone={timezone} freshness={portfolioQuery.isError ? "stale" : portfolioQuery.data?.observation.freshness ?? "unknown"} completeness={portfolioFeed?.completeness ?? "unknown"} />)}
          {dayCommitments.map((commitment) => <CommitmentDeadlineMarker key={commitment.id} commitment={commitment} workspaceDate={workspaceDate} calendarTimezone={timezone} dueDate={date} />)}
          {!dayEvents.length && !dayAllocations.length && !dayDeadlines.length && !dayScheduleEvents.length && !dayCommitments.length && <small className="calendar-day-clear">Clear</small>}
        </section>;
      })}
    </div>
    {portfolioQuery.isError && <p role="status" className="calendar-event-message">{t(strings.portfolioCalendar.sourceUnavailable)}</p>}
    {commitmentsLoading && <p role="status">{t(strings.commitmentEditor.loading)}</p>}
    {commitmentsUnavailable && <p role="status">{t(strings.commitmentEditor.unavailable)}</p>}
    {events.length === 0 && calendarAllocations.length === 0 && ownerDeadlines.length === 0 && scheduleEventDates.length === 0 && !commitments.some((commitment) => {
      if (commitment.state !== "active" && commitment.state !== "proposed") return false;
      const date = commitmentDueDate(commitment, timezone);
      return date >= rangeStart && date <= rangeEnd;
    }) && !commitmentsLoading && !commitmentsUnavailable && !eventsQuery.isLoading && !eventsQuery.isError && !allocationsQuery.isLoading && !allocationsQuery.isError && !portfolioQuery.isLoading && <p className="calendar-empty-note" data-testid="calendar-empty-state">{t(portfolioEmptyState)}</p>}
    {(selectedDate || editingID) && !(nutritionHandoff && nutritionCommand.data && !editingID) && <form className="calendar-event-editor" data-testid="calendar-event-editor" onSubmit={save} aria-label={editingID ? "Edit calendar event" : nutritionHandoff ? "Review Nutrition Planner event" : "Create calendar event"}>
      <header><div><span className="card-kicker" data-testid="calendar-event-revision">{editingID ? `EVENT REVISION ${active?.revision ?? "…"}` : nutritionHandoff ? "NUTRITION PLANNER · REVIEW BEFORE SAVING" : "NEW EVENT"}</span><h3>{editingID ? "Edit calendar event" : nutritionHandoff ? `Review ${draft.event_kind} · ${selectedDate}` : `Add event · ${selectedDate}`}</h3></div><Button type="button" variant="ghost" data-testid="calendar-event-close" disabled={pending || (uncertainCreate && !editingID)} onClick={() => { setSelectedDate(""); setEditingID(""); setMessage(""); }}>Close</Button></header>
      {nutritionHandoff && <p className="calendar-event-message">Review the proposed time and source details. This event will only be added after you select Save event.</p>}
      {nutritionHandoff && <small>Nutrition source {nutritionHandoff.origin.workspace_id}/{nutritionHandoff.origin.source_event_id} · plan revision {nutritionHandoff.origin.plan_revision}{nutritionHandoff.origin.recipe_id ? ` · recipe ${nutritionHandoff.origin.recipe_id} revision ${nutritionHandoff.origin.recipe_revision}` : ""}</small>}
      {editingID && editingQuery.isLoading && <p role="status">Reopening event…</p>}
      {editingQuery.isError && <p role="alert">Could not reopen this event. Try opening it again from the month grid.</p>}
      <FormField label="Title" control={<Input aria-label="Event title" data-testid="calendar-event-title" required disabled={uncertainCreate} value={draft.title} onChange={(event) => changeDraft("title", event.target.value)} />} />
      <FormField label="Event type" control={<Select aria-label="Event type" disabled={uncertainCreate || Boolean(active)} value={draft.event_kind} onChange={(event) => {
        const eventKind = event.currentTarget.value as Draft["event_kind"];
        if (["personal", "meal", "prep", "cook", "shopping", "fast"].includes(eventKind)) changeDraft("event_kind", eventKind);
      }} options={[{ value: "personal", label: "Personal" }, { value: "meal", label: "Meal" }, { value: "prep", label: "Prep" }, { value: "cook", label: "Cook" }, { value: "shopping", label: "Shopping" }, { value: "fast", label: "Fast" }]} />} />
      {draft.event_kind !== "personal" && !active?.nutrition_origin && !nutritionHandoff && <fieldset className="calendar-event-dates"><legend>Nutrition Planner source</legend>
        <FormField label="Nutrition workspace ID" control={<Input required disabled={uncertainCreate} value={nutritionOriginDraft.workspace_id} onChange={(event) => { pendingCreateKeyRef.current = ""; setNutritionOriginDraft((current) => ({ ...current, workspace_id: event.target.value })); }} />} />
        <FormField label="Source event ID" control={<Input required disabled={uncertainCreate} value={nutritionOriginDraft.source_event_id} onChange={(event) => { pendingCreateKeyRef.current = ""; setNutritionOriginDraft((current) => ({ ...current, source_event_id: event.target.value })); }} />} />
        <FormField label="Plan revision" control={<Input required disabled={uncertainCreate} inputMode="numeric" value={nutritionOriginDraft.plan_revision} onChange={(event) => { pendingCreateKeyRef.current = ""; setNutritionOriginDraft((current) => ({ ...current, plan_revision: event.target.value })); }} />} />
        {(draft.event_kind === "meal" || draft.event_kind === "prep" || draft.event_kind === "cook") && <><FormField label="Recipe ID (optional)" control={<Input disabled={uncertainCreate} value={nutritionOriginDraft.recipe_id} onChange={(event) => { pendingCreateKeyRef.current = ""; setNutritionOriginDraft((current) => ({ ...current, recipe_id: event.target.value })); }} />} /><FormField label="Recipe revision (optional)" control={<Input disabled={uncertainCreate} inputMode="numeric" value={nutritionOriginDraft.recipe_revision} onChange={(event) => { pendingCreateKeyRef.current = ""; setNutritionOriginDraft((current) => ({ ...current, recipe_revision: event.target.value })); }} />} /></>}
      </fieldset>}
      {active?.nutrition_origin && <small data-testid="calendar-event-nutrition-origin">Nutrition Planner source {active.nutrition_origin.source_event_id} · contract v{active.nutrition_origin.contract_version} · plan revision {active.nutrition_origin.plan_revision}</small>}
      {draft.event_kind === "fast" && draft.all_day && <p className="calendar-event-message">Fasting events use a timed start and end interval.</p>}
      <FormField label="Context subject" control={<Input aria-label="Context subject" data-testid="calendar-event-subject" disabled={uncertainCreate} value={draft.subject} onChange={(event) => changeDraft("subject", event.target.value)} />} /><small>For example, owner, girlfriend awareness, or family awareness.</small>
      <FormField label="Availability" control={<Select aria-label="Event availability" disabled={uncertainCreate} value={draft.availability} onChange={(event) => {
        const availability = event.currentTarget.value;
        if (availability === "busy" || availability === "free") changeDraft("availability", availability);
      }} options={[{ value: "busy", label: "Busy — reserves attention" }, { value: "free", label: "Free — awareness only" }]} />} />
      <FormField label="Timezone" control={<Input aria-label="Event timezone" required disabled={uncertainCreate} value={draft.timezone} onChange={(event) => changeDraft("timezone", event.target.value)} />} />
      <label className="calendar-all-day"><input type="checkbox" data-testid="calendar-event-all-day" disabled={uncertainCreate} checked={draft.all_day} onChange={(event) => changeAllDay(event.currentTarget.checked)} /> All day, using civil dates</label>
      {draft.all_day ? <div className="calendar-event-dates"><FormField label="Start date" control={<Input aria-label="Event start date" required disabled={uncertainCreate} value={draft.start_date} onChange={(event) => changeDraft("start_date", event.target.value)} />} /><div><FormField label="End date, exclusive" control={<Input aria-label="Exclusive event end date" data-testid="calendar-event-end-exclusive" type="date" required disabled={uncertainCreate} value={draft.end_date_exclusive} onChange={(event) => changeDraft("end_date_exclusive", event.target.value)} />} /><small>The event includes dates before this day.</small></div></div> : <div className="calendar-event-dates"><div><FormField label="Start instant" control={<Input aria-label="Event start instant" data-testid="calendar-event-start-instant" required disabled={uncertainCreate} placeholder="2026-11-01T01:30:00-04:00" value={draft.start_at} onChange={(event) => changeDraft("start_at", event.target.value)} />} /><small>Use RFC3339 with an explicit offset to distinguish repeated DST times.</small></div><FormField label="End instant" control={<Input aria-label="Event end instant" data-testid="calendar-event-end-instant" required disabled={uncertainCreate} placeholder="2026-11-01T01:30:00-05:00" value={draft.end_at} onChange={(event) => changeDraft("end_at", event.target.value)} />} /></div>}
      <FormField label="Private notes" control={<Textarea aria-label="Event notes" rows={2} disabled={uncertainCreate} value={draft.notes} onChange={(event) => changeDraft("notes", event.target.value)} />} />
      {message && <p role="status" className="calendar-event-message" data-testid="calendar-event-message">{message}</p>}
      <footer>{uncertainCreate && !editingID && <Button type="button" data-testid="calendar-event-check-status" variant="secondary" pending={checkingStatus} pendingLabel="Checking…" onClick={() => void checkCreateStatus()}>Check save status</Button>}{editingID && active && <Button type="button" data-testid="calendar-event-cancel" variant="secondary" pending={cancelMutation.isPending} pendingLabel={active.canceled ? "Restoring…" : "Canceling…"} disabled={pending} onClick={() => cancelMutation.mutate(active)}>{active.canceled ? "Restore event" : "Cancel event"}</Button>}{!(editingID && active?.canceled) && <Button type="submit" data-testid={editingID ? "calendar-event-save" : "calendar-event-create"} variant="primary" pending={pending} pendingLabel="Saving…" disabled={pending || checkingStatus || (Boolean(editingID) && !active)}>{editingID || nutritionHandoff ? "Save event" : uncertainCreate ? "Retry same event" : "Create event"}</Button>}</footer>
    </form>}
    {!selectedDate && !editingID && message && <p role="status" className="calendar-event-message" data-testid="calendar-event-message">{message}</p>}
  </section>;
}
