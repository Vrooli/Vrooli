import { Code, ConnectError } from "@connectrpc/connect";
import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { ExternalLink } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { CalendarEventRequestError, createCalendarEvent, lookupCalendarEventByIdempotencyKey, setCalendarEventCanceled, updateCalendarEvent, type CalendarEvent } from "../api/calendar";
import { isIanaTimezone, localParts, matchingInstants, matchesMealOrigin, readMealBlock, type MealBlock, type MealOrigin } from "../lib/mealBlock";

const copy = strings.mealCalendar;

function calendarURL(date: string) {
  return "/plan?" + new URLSearchParams({ view: "month", date }).toString();
}

function eventDate(event: CalendarEvent) {
  return event.all_day ? event.start_date : localParts(new Date(event.start_at), event.timezone).date;
}

function accessDenied(error: unknown) {
  return error instanceof CalendarEventRequestError
    ? error.status === 401 || error.status === 403
    : error instanceof ConnectError && (error.code === Code.Unauthenticated || error.code === Code.PermissionDenied);
}

function BlockEditor({ block, origin, event, refresh }: { block: MealBlock; origin?: MealOrigin; event: CalendarEvent | null; refresh: () => Promise<boolean> }) {
  const queryClient = useQueryClient();
  const { t } = useTranslation();
  const start = event && !event.all_day ? localParts(new Date(event.start_at), event.timezone) : undefined;
  const [date, setDate] = useState(start?.date ?? event?.start_date ?? block.date);
  const [time, setTime] = useState(start?.time ?? "");
  const [timezone, setTimezone] = useState(event?.timezone ?? origin?.timezone ?? block.timezone);
  const [title, setTitle] = useState(event?.title ?? block.title);
  const [duration, setDuration] = useState(start && event ? String((Date.parse(event.end_at) - Date.parse(event.start_at)) / 60_000) : block.minutes);
  const [fold, setFold] = useState(() => {
    if (!start || !event) return "";
    const occurrences = matchingInstants(start.date, start.time, event.timezone);
    const selected = occurrences.findIndex((instant) => instant.getTime() === Date.parse(event.start_at));
    return occurrences.length > 1 && selected >= 0 ? String(selected) : "";
  });
  const [error, setError] = useState("");
  const [confirmDate, setConfirmDate] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [disconnected, setDisconnected] = useState(false);
  const [checking, setChecking] = useState(false);
  const key = ["meal-calendar-block", block.key];
  const invalidZone = !isIanaTimezone(timezone);
  const instants = invalidZone ? [] : matchingInstants(date, time, timezone);
  const save = useMutation({
    mutationFn: async () => {
      // Reconcile before all create attempts, including after a reload or a
      // response lost after durable commit. Calendar owns the command key.
      if (!event) {
        const existing = await lookupCalendarEventByIdempotencyKey(block.key);
        if (existing) return existing; // The source comparison runs before any editor is rendered.
      }
      const instant = instants[Number(fold || "0")];
      if (!instant) throw new Error("Choose a local start time.");
      const input = {
        title: title.trim(), subject: event?.subject ?? "Nooch", notes: event?.notes ?? `Nooch planned date ${block.date}, plan revision ${block.revision}`,
        event_kind: block.nutritionOrigin?.event_kind ?? origin?.purpose ?? "personal",
        availability: event?.availability ?? "busy", timezone,
        all_day: false, start_date: "", end_date_exclusive: "",
        start_at: instant.toISOString(),
        end_at: new Date(instant.getTime() + Number(duration) * 60_000).toISOString(),
      } as const;
      if (event) return updateCalendarEvent(event.id, input, event.revision);
      return block.nutritionOrigin
        ? createCalendarEvent(input, block.key, origin, block.nutritionOrigin)
        : createCalendarEvent(input, block.key, origin);
    },
    onSuccess: (stored) => {
      setError("");
      setUncertain(false);
      queryClient.setQueryData(key, stored);
      void queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
    },
    onError: (problem) => {
      if (accessDenied(problem)) {
        setDisconnected(true);
        setError(t(copy.reconnect));
      } else {
        setUncertain(true);
        setError(problem instanceof CalendarEventRequestError && problem.status === 409
          ? t(copy.concurrent)
          : t(copy.unconfirmed));
      }
    },
  });
  const cancellation = useMutation({
    mutationFn: async () => {
      if (!event) return;
      await setCalendarEventCanceled(event, !event.canceled);
      if (!await refresh()) throw new Error("Current calendar status unavailable");
      void queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
    },
    onError: (problem) => {
      if (accessDenied(problem)) {
        setDisconnected(true);
        setError(t(copy.reconnect));
      } else {
        setUncertain(true);
        setError(t(copy.unconfirmedCancel));
      }
    },
  });
  async function checkStatus() {
    setChecking(true);
    if (await refresh()) {
      setUncertain(false);
      setDisconnected(false);
      setError("");
    } else {
      setError(t(copy.statusError));
    }
    setChecking(false);
  }
  function submit(form: FormEvent<HTMLFormElement>) {
    form.preventDefault();
    setError("");
    if (invalidZone || !instants.length) {
      setError(t(invalidZone ? copy.invalidZone : copy.invalidTime));
    } else if (instants.length > 1 && !fold) {
      setError(t(copy.ambiguousTime));
    } else if (date !== block.date && !confirmDate) {
      setError(t(copy.confirmMove));
    } else if (!title.trim() || !Number.isInteger(Number(duration)) || Number(duration) < 1 || Number(duration) > 720) {
      setError(t(copy.invalidDuration));
    } else {
      save.mutate();
    }
  }
  const busy = save.isPending || cancellation.isPending || checking;
  const disabled = busy || uncertain || disconnected || Boolean(event?.canceled);
  return <form className="calendar-event-editor" onSubmit={submit} aria-label={t(copy.scope)}>
    <header><h2>{t(event?.canceled ? copy.unscheduled : event ? copy.scheduled : copy.schedule)}</h2><Link to={calendarURL(event ? eventDate(event) : date)}>{t(copy.fullCalendar)} <ExternalLink size={14} aria-hidden="true" /></Link></header>
    <p>{event ? t(copy.eventRevision, { revision: event.revision }) : t(copy.review)} · {t(copy.plannedDate)} <time dateTime={block.date}>{block.date}</time></p>
    {origin && <p>{t(copy.sourcePin, { slot: origin.slot, recipe: origin.recipe_revision, plan: event?.meal_origin?.plan_revision ?? origin.plan_revision })}</p>}
    {block.nutritionOrigin && <p>Nutrition Planner source {block.nutritionOrigin.workspace_id}/{block.nutritionOrigin.source_event_id} · plan revision {event?.nutrition_origin?.plan_revision ?? block.nutritionOrigin.plan_revision} · recipe {block.nutritionOrigin.recipe_id} revision {block.nutritionOrigin.recipe_revision}</p>}
    {event?.meal_origin && origin && event.meal_origin.plan_revision !== origin.plan_revision && <p role="status">{t(copy.changedPlan, { revision: origin.plan_revision })}</p>}
    {event?.nutrition_origin && block.nutritionOrigin && event.nutrition_origin.plan_revision !== block.nutritionOrigin.plan_revision && <p role="status">{t(copy.changedPlan, { revision: block.nutritionOrigin.plan_revision })}</p>}
    {event && !event.canceled && eventDate(event) !== block.date && <p role="status">{t(copy.moved, { date: eventDate(event) })}</p>}
    <FormField label={t(copy.title)} control={<Input aria-label={t(copy.title)} maxLength={140} required value={title} disabled={disabled} onChange={(e) => setTitle(e.target.value)} />} />
    <div className="calendar-event-dates">
      <FormField label={t(copy.date)} control={<Input aria-label={t(copy.date)} type="date" value={date} disabled={disabled} required onChange={(e) => { setDate(e.target.value); setFold(""); setConfirmDate(false); }} />} />
      <FormField label={t(copy.time)} control={<Input aria-label={t(copy.time)} type="time" value={time} disabled={disabled} required onChange={(e) => { setTime(e.target.value); setFold(""); }} />} />
    </div>
    <div className="calendar-event-dates">
      <FormField label={t(copy.duration)} control={<Input aria-label={t(copy.duration)} type="number" min={1} max={720} step={1} value={duration} disabled={disabled} required onChange={(e) => setDuration(e.target.value)} />} />
      <FormField label={t(copy.zone)} control={<Input aria-label={t(copy.zone)} value={timezone} disabled={disabled} required onChange={(e) => { setTimezone(e.target.value); setFold(""); }} />} />
    </div>
    {instants.length > 1 && <FormField label={t(copy.fold)} control={<Select aria-label={t(copy.fold)} value={fold} disabled={disabled} onChange={(e) => setFold(e.target.value)} options={[{ value: "", label: t(copy.foldChoose) }, { value: "0", label: t(copy.foldEarlier) }, { value: "1", label: t(copy.foldLater) }]} />} />}
    {date && date !== block.date && <label><input type="checkbox" checked={confirmDate} disabled={disabled} onChange={(e) => setConfirmDate(e.target.checked)} /> {t(copy.dateConfirm)}</label>}
    {error && <p role="alert">{error}</p>}
    <footer>
      <Button type="button" variant="secondary" onClick={() => void checkStatus()} disabled={busy}>{t(copy.check)}</Button>
      {event && <Button type="button" variant="secondary" onClick={() => cancellation.mutate()} disabled={busy || uncertain || disconnected}>{t(event.canceled ? copy.restore : copy.unschedule)}</Button>}
      {!event?.canceled && <Button type="submit" disabled={disabled} pending={save.isPending}>{t(event ? copy.apply : copy.add)}</Button>}
    </footer>
  </form>;
}

function MealBlockContent({ block }: { block: MealBlock }) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: ["meal-calendar-block", block.key], queryFn: () => lookupCalendarEventByIdempotencyKey(block.key),
    retry: false, refetchOnWindowFocus: true, staleTime: 0,
  });
  async function refresh() {
    const result = await query.refetch();
    return result.isSuccess;
  }
  if (query.isPending || (query.isFetching && !query.isFetchedAfterMount)) return <p role="status">{t(copy.checking)}</p>;
  if (query.isError) return <section className="calendar-event-editor" aria-label={t(copy.access)}>
    <h2>{t(copy.unavailable)}</h2>
    <p role="alert">{t(accessDenied(query.error) ? copy.verifyOwner : copy.checkFailed)}</p>
    <Button type="button" variant="secondary" onClick={() => void refresh()} disabled={query.isFetching}>{t(copy.check)}</Button>
  </section>;
  const event = query.data ?? null;
  const sourceMismatch = event && (block.nutritionOrigin
    ? !event.nutrition_origin || event.nutrition_origin.contract_version !== block.nutritionOrigin.contract_version
      || event.nutrition_origin.workspace_id !== block.nutritionOrigin.workspace_id
      || event.nutrition_origin.source_event_id !== block.nutritionOrigin.source_event_id
      || event.nutrition_origin.event_kind !== block.nutritionOrigin.event_kind
      || event.nutrition_origin.recipe_id !== block.nutritionOrigin.recipe_id
      || event.nutrition_origin.recipe_revision !== block.nutritionOrigin.recipe_revision
    : !event.meal_origin || !block.origin || !matchesMealOrigin(block.origin, event.meal_origin));
  if ((!block.origin && !block.nutritionOrigin) || sourceMismatch || event?.all_day) return <section className="calendar-event-editor" aria-label={t(copy.source)}>
    <h2>{t(event?.all_day ? copy.allDay : sourceMismatch ? copy.blockConflict : copy.sourceReview)}</h2>
    <p role="status">{t(event?.all_day ? copy.allDayHelp : sourceMismatch ? copy.sourceConflict : copy.reopenMeal)}</p>
    {event && <p>{t(copy.eventDetail, { title: event.title, revision: event.revision, date: eventDate(event) })}</p>}
    <Link to={calendarURL(event ? eventDate(event) : block.date)}>{t(copy.fullCalendar)} <ExternalLink size={14} aria-hidden="true" /></Link>
  </section>;
  return <BlockEditor key={`${event?.id ?? "draft"}-${event?.revision ?? 0}`} block={block} origin={block.origin} event={event} refresh={refresh} />;
}

export function MealCalendarBlockPage() {
  const { t } = useTranslation();
  const location = useLocation();
  const block = readMealBlock(location.hash);
  return block ? <MealBlockContent key={block.key} block={block} /> : <section className="calendar-event-editor" aria-label={t(copy.link)}>
    <h2>{t(copy.linkUnavailable)}</h2>
    <p>{t(copy.linkHelp)}</p>
    <Link to="/plan?view=month">{t(copy.fullCalendar)}</Link>
  </section>;
}
