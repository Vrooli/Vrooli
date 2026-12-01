import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation } from "react-router-dom";
import { ExternalLink } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { CalendarEventRequestError, createCalendarEvent, lookupCalendarEventByIdempotencyKey, setCalendarEventCanceled, updateCalendarEvent, type CalendarEvent } from "../api/calendar";
import { localParts, matchingInstants, readMealBlock, type MealBlock } from "../lib/mealBlock";

function calendarURL(date: string) {
  return "/plan?" + new URLSearchParams({ view: "month", date });
}

function eventDate(event: CalendarEvent) {
  return event.all_day ? event.start_date : localParts(new Date(event.start_at), event.timezone).date;
}

function BlockEditor({ block, event, refresh }: { block: MealBlock; event: CalendarEvent | null; refresh: () => Promise<boolean> }) {
  const queryClient = useQueryClient();
  const start = event && !event.all_day ? localParts(new Date(event.start_at), event.timezone) : undefined;
  const [date, setDate] = useState(start?.date ?? event?.start_date ?? block.date);
  const [time, setTime] = useState(start?.time ?? "");
  const [timezone, setTimezone] = useState(event?.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone ?? "UTC");
  const [title, setTitle] = useState(event?.title ?? block.title);
  const [duration, setDuration] = useState(start && event ? String((Date.parse(event.end_at) - Date.parse(event.start_at)) / 60_000) : block.minutes);
  const [fold, setFold] = useState("");
  const [error, setError] = useState("");
  const [confirmDate, setConfirmDate] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [checking, setChecking] = useState(false);
  const key = ["meal-calendar-block", block.key];
  let instants: Date[] = [];
  let invalidZone = false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: timezone });
    instants = matchingInstants(date, time, timezone);
  } catch {
    invalidZone = true;
  }
  const save = useMutation({
    mutationFn: async () => {
      // Reconcile before all create attempts, including after a reload or a
      // response lost after durable commit. Calendar owns the command key.
      if (!event) {
        const existing = await lookupCalendarEventByIdempotencyKey(block.key);
        if (existing) return existing;
      }
      const instant = instants[Number(fold || "0")];
      if (!instant) throw new Error("Choose a local start time.");
      const input = {
        title: title.trim(), subject: event?.subject ?? "Nooch", notes: event?.notes ?? `Nooch planned date ${block.date}, plan revision ${block.revision}`,
        availability: event?.availability ?? "busy", timezone,
        all_day: false, start_date: "", end_date_exclusive: "",
        start_at: instant.toISOString(),
        end_at: new Date(instant.getTime() + Number(duration) * 60_000).toISOString(),
      } as const;
      return event ? updateCalendarEvent(event.id, input, event.revision) : createCalendarEvent(input, block.key);
    },
    onSuccess: (stored) => {
      setError("");
      setUncertain(false);
      queryClient.setQueryData(key, stored);
      void queryClient.invalidateQueries({ queryKey: ["calendar-events"] });
    },
    onError: (problem) => {
      if (problem instanceof CalendarEventRequestError && (problem.status === 401 || problem.status === 403)) {
        setError("Sign in to Personal Planner with calendar access, then check the block again.");
      } else {
        setUncertain(true);
        setError("The calendar response could not be confirmed. Check its status before changing this block.");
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
    onError: () => {
      setUncertain(true);
      setError("The calendar response could not be confirmed. Check its status before retrying.");
    },
  });
  async function checkStatus() {
    setChecking(true);
    if (await refresh()) {
      setUncertain(false);
      setError("");
    } else {
      setError("Calendar status is unavailable. Check your connection and calendar access.");
    }
    setChecking(false);
  }
  function submit(form: FormEvent<HTMLFormElement>) {
    form.preventDefault();
    setError("");
    if (invalidZone || !instants.length) {
      setError(invalidZone ? "Enter an IANA time zone such as America/New_York." : "Choose a local time that exists on this date.");
    } else if (instants.length > 1 && !fold) {
      setError("This local time occurs twice. Choose the earlier or later occurrence.");
    } else if (date !== block.date && !confirmDate) {
      setError("Confirm that only the calendar block may move to this date.");
    } else if (!title.trim() || !Number.isInteger(Number(duration)) || Number(duration) < 1 || Number(duration) > 720) {
      setError("Enter a title and a whole number of minutes from 1 to 720.");
    } else {
      save.mutate();
    }
  }
  const busy = save.isPending || cancellation.isPending || checking;
  const disabled = busy || uncertain || Boolean(event?.canceled);
  return <form className="calendar-event-editor" onSubmit={submit} aria-label="Meal calendar block">
    <header><h2>{event?.canceled ? "Meal block unscheduled" : event ? "Scheduled meal block" : "Schedule a meal block"}</h2><Link to={calendarURL(event ? eventDate(event) : date)}>Open full calendar <ExternalLink size={14} aria-hidden="true" /></Link></header>
    <p>{event ? `Calendar revision ${event.revision}` : "Review the time before adding this Nooch meal task to your calendar."} · Nooch planned date <time dateTime={block.date}>{block.date}</time></p>
    {event && !event.canceled && eventDate(event) !== block.date && <p role="status">This calendar block moved to {eventDate(event)}. Review the meal and any leftover dependencies in Nooch before changing their dates.</p>}
    <FormField label="Title" control={<Input aria-label="Title" maxLength={140} required value={title} disabled={disabled} onChange={(e) => setTitle(e.target.value)} />} />
    <div className="calendar-event-dates">
      <FormField label="Date" control={<Input aria-label="Date" type="date" value={date} disabled={disabled} required onChange={(e) => { setDate(e.target.value); setFold(""); setConfirmDate(false); }} />} />
      <FormField label="Start time" control={<Input aria-label="Start time" type="time" value={time} disabled={disabled} required onChange={(e) => { setTime(e.target.value); setFold(""); }} />} />
    </div>
    <div className="calendar-event-dates">
      <FormField label="Duration in minutes" control={<Input aria-label="Duration in minutes" type="number" min={1} max={720} step={1} value={duration} disabled={disabled} required onChange={(e) => setDuration(e.target.value)} />} />
      <FormField label="Time zone" control={<Input aria-label="Time zone" value={timezone} disabled={disabled} required onChange={(e) => { setTimezone(e.target.value); setFold(""); }} />} />
    </div>
    {instants.length > 1 && <FormField label="Repeated start time" control={<Select aria-label="Repeated start time" value={fold} disabled={disabled} onChange={(e) => setFold(e.target.value)} options={[{ value: "", label: "Select occurrence" }, { value: "0", label: "Earlier occurrence" }, { value: "1", label: "Later occurrence" }]} />} />}
    {date && date !== block.date && <label><input type="checkbox" checked={confirmDate} disabled={disabled} onChange={(e) => setConfirmDate(e.target.checked)} /> Move only calendar time. I’ll review the meal and any leftovers in Nooch.</label>}
    {error && <p role="alert">{error}</p>}
    <footer>
      <Button type="button" variant="secondary" onClick={() => void checkStatus()} disabled={busy}>Check calendar status</Button>
      {event && <Button type="button" variant="secondary" onClick={() => cancellation.mutate()} disabled={busy || uncertain}>{event.canceled ? "Restore calendar block" : "Unschedule calendar block"}</Button>}
      {!event?.canceled && <Button type="submit" disabled={disabled} pending={save.isPending}>{event ? "Save calendar time" : "Add to calendar"}</Button>}
    </footer>
  </form>;
}

function MealBlockContent({ block }: { block: MealBlock }) {
  const query = useQuery({ queryKey: ["meal-calendar-block", block.key], queryFn: () => lookupCalendarEventByIdempotencyKey(block.key), retry: false, refetchOnWindowFocus: false, staleTime: 0 });
  async function refresh() {
    const result = await query.refetch();
    return result.isSuccess;
  }
  if (query.isPending) return <p role="status">Checking your calendar…</p>;
  if (query.data === undefined && query.isError) return <section className="calendar-event-editor" aria-label="Calendar access">
    <h2>Calendar unavailable</h2>
    <p role="alert">Open Personal Planner with a verified calendar account, then check this block again.</p>
    <Button type="button" variant="secondary" onClick={() => void refresh()}>Check calendar status</Button>
  </section>;
  return <BlockEditor key={`${query.data?.id ?? "draft"}-${query.data?.revision ?? 0}`} block={block} event={query.data ?? null} refresh={refresh} />;
}

export function MealCalendarBlockPage() {
  const location = useLocation();
  const block = readMealBlock(location.hash);
  return block ? <MealBlockContent key={block.key} block={block} /> : <section className="calendar-event-editor" aria-label="Meal link">
    <h2>Meal link unavailable</h2>
    <p>Open a saved prep or cooking task from Nooch, or browse your calendar.</p>
    <Link to="/plan?view=month">Open full calendar</Link>
  </section>;
}
