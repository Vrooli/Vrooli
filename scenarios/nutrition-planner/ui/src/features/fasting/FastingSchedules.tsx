import { useEffect, useState, type FormEvent } from "react";
import { createFastSchedule, listFastOccurrences, listFastSchedules, updateFastSchedule, type FastSchedule } from "../../api/fasting";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { nutritionEventURL, useMealCalendarTarget } from "../calendar/mealCalendar";

const weekdays = [0, 1, 2, 3, 4, 5, 6] as const;
const weekdayLabels = [strings.fasting.sunday, strings.fasting.monday, strings.fasting.tuesday, strings.fasting.wednesday, strings.fasting.thursday, strings.fasting.friday, strings.fasting.saturday] as const;

function localDate() {
  const now = new Date();
  const offset = now.getTimezoneOffset() * 60_000;
  return new Date(now.getTime() - offset).toISOString().slice(0, 10);
}

function dateAfter(days: number) {
  const date = new Date();
  date.setDate(date.getDate() + days);
  const offset = date.getTimezoneOffset() * 60_000;
  return new Date(date.getTime() - offset).toISOString().slice(0, 10);
}

function newIdempotencyKey() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export function FastingSchedules({ workspaceId }: { workspaceId: string }) {
  const { t } = useTranslation();
  const [schedules, setSchedules] = useState<FastSchedule[]>([]);
  const [startDate, setStartDate] = useState(localDate);
  const [startTime, setStartTime] = useState("20:00");
  const [timezone, setTimezone] = useState(() => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
  const [duration, setDuration] = useState("720");
  const [selectedDays, setSelectedDays] = useState<number[]>([]);
  const [endDate, setEndDate] = useState("");
  const [editing, setEditing] = useState<FastSchedule>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const calendar = useMealCalendarTarget(Boolean(workspaceId));
  const [upcoming, setUpcoming] = useState<Awaited<ReturnType<typeof listFastOccurrences>>["occurrences"]>([]);

  async function reloadOccurrences() {
    try {
      const next = await listFastOccurrences(workspaceId, localDate(), dateAfter(13));
      setUpcoming(next.occurrences);
    } catch {
      setUpcoming([]);
      setError(t(strings.fasting.occurrencesError));
    }
  }

  async function reload() {
    const response = await listFastSchedules(workspaceId);
    setSchedules(response.schedules);
    await reloadOccurrences();
  }

  useEffect(() => {
    let active = true;
    void listFastSchedules(workspaceId).then((response) => {
      if (active) setSchedules(response.schedules);
      return listFastOccurrences(workspaceId, localDate(), dateAfter(13));
    }).then((next) => {
      if (active) setUpcoming(next.occurrences);
    }).catch((failure: unknown) => {
      if (active) setError(failure instanceof Error ? failure.message : t(strings.fasting.loadError));
    });
    return () => { active = false; };
  }, [workspaceId, t]);

  function edit(schedule: FastSchedule) {
    setEditing(schedule);
    setStartDate(schedule.startDate);
    setStartTime(schedule.startTime);
    setTimezone(schedule.timezone);
    setDuration(String(schedule.durationMinutes));
    setSelectedDays([...schedule.weekdays]);
    setEndDate(schedule.endDate);
    setError("");
    setNotice("");
  }

  function clearEditor() {
    setEditing(undefined);
    setStartDate(localDate());
    setStartTime("20:00");
    setDuration("720");
    setSelectedDays([]);
    setEndDate("");
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const input = { workspaceId, startDate, startTime, timezone, durationMinutes: Number(duration), weekdays: selectedDays, endDate };
      if (editing) {
        await updateFastSchedule({ ...input, id: editing.id, expectedRevision: editing.revision, active: editing.active });
        setNotice(t(strings.fasting.updated));
      } else {
        await createFastSchedule({ ...input, idempotencyKey: newIdempotencyKey() });
        setNotice(t(strings.fasting.created));
      }
      await reload();
      clearEditor();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.fasting.saveError));
    } finally {
      setBusy(false);
    }
  }

  async function toggleActive(schedule: FastSchedule) {
    setBusy(true);
    setError("");
    try {
      await updateFastSchedule({ workspaceId, id: schedule.id, expectedRevision: schedule.revision, startDate: schedule.startDate,
        startTime: schedule.startTime, timezone: schedule.timezone, durationMinutes: schedule.durationMinutes,
        weekdays: [...schedule.weekdays], endDate: schedule.endDate, active: !schedule.active });
      await reload();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.fasting.updateError));
    } finally {
      setBusy(false);
    }
  }

  return <section className="meal-feedback-card" aria-labelledby="fasting-heading">
    <header>
      <h2 id="fasting-heading">{t(strings.fasting.title)}</h2>
      <p>{t(strings.fasting.description)}</p>
    </header>
    <form className="meal-preference-duration" onSubmit={(event) => void save(event)}>
      <label htmlFor="fast-start-date">{t(strings.fasting.startDate)}</label>
      <input id="fast-start-date" type="date" value={startDate} required disabled={busy} onChange={(event) => setStartDate(event.target.value)} />
      <label htmlFor="fast-start-time">{t(strings.fasting.startTime)}</label>
      <input id="fast-start-time" type="time" value={startTime} required disabled={busy} onChange={(event) => setStartTime(event.target.value)} />
      <label htmlFor="fast-timezone">{t(strings.fasting.timezone)}</label>
      <input id="fast-timezone" value={timezone} required disabled={busy} onChange={(event) => setTimezone(event.target.value)} />
      <label htmlFor="fast-duration">{t(strings.fasting.duration)}</label>
      <input id="fast-duration" type="number" min="1" max="2880" value={duration} required disabled={busy} onChange={(event) => setDuration(event.target.value)} />
      <p>{t(strings.fasting.durationHelp)}</p>
      <fieldset className="meal-feedback-actions">
        <legend>{t(strings.fasting.repeatDays)}</legend>
        {weekdays.map((day) => <label key={day}>
          <input type="checkbox" checked={selectedDays.includes(day)} disabled={busy} onChange={(event) => setSelectedDays((current) => event.target.checked ? [...current, day].sort() : current.filter((value) => value !== day))} />
          {t(weekdayLabels[day])}
        </label>)}
      </fieldset>
      {selectedDays.length > 0 && <><label htmlFor="fast-end-date">{t(strings.fasting.endDate)}</label><input id="fast-end-date" type="date" min={startDate} value={endDate} disabled={busy} onChange={(event) => setEndDate(event.target.value)} /></>}
      <div className="meal-feedback-actions">
        <button type="submit" disabled={busy}>{t(editing ? strings.fasting.saveChanges : strings.fasting.add)}</button>
        {editing && <button type="button" disabled={busy} onClick={clearEditor}>{t(strings.actions.cancel)}</button>}
      </div>
    </form>
    {schedules.length > 0 && <ul className="meal-preference-list">
      {schedules.map((schedule) => <li key={schedule.id}>
        <div><strong>{t(strings.fasting.scheduleSummary, { date: schedule.startDate, time: schedule.startTime, duration: schedule.durationMinutes })}</strong>
          <p>{schedule.weekdays.length ? t(strings.fasting.repeats, { days: weekdays.filter((day) => schedule.weekdays.includes(day)).map((day) => t(weekdayLabels[day])).join(", "), end: schedule.endDate || t(strings.fasting.noEnd) }) : t(strings.fasting.oneOff)}</p>
          <p>{schedule.timezone} · {t(schedule.active ? strings.fasting.active : strings.fasting.paused)}</p></div>
        <div className="meal-feedback-actions">
          <button type="button" disabled={busy} onClick={() => edit(schedule)}>{t(strings.fasting.edit)}</button>
          <button type="button" disabled={busy} onClick={() => void toggleActive(schedule)}>{t(schedule.active ? strings.fasting.pause : strings.fasting.resume)}</button>
        </div>
      </li>)}
    </ul>}
    {upcoming.length > 0 && <div className="meal-preference-list">
      <h3>{t(strings.fasting.upcoming)}</h3>
      {upcoming.map((occurrence) => {
        const href = calendar.isSuccess && calendar.data ? nutritionEventURL(calendar.data, {
          workspaceId,
          sourceEventId: `fast:${occurrence.scheduleId}:r${occurrence.scheduleRevision}:${occurrence.startAt}`,
          planRevision: occurrence.scheduleRevision,
          eventKind: "fast",
          title: t(strings.fasting.eventTitle),
          startAt: occurrence.startAt,
          endAt: occurrence.endAt,
          timezone: occurrence.timezone,
        }) : undefined;
        return <p key={`${occurrence.scheduleId}:${occurrence.startAt}`}>
          <time dateTime={occurrence.startAt}>{new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short", timeZone: occurrence.timezone }).format(new Date(occurrence.startAt))}</time>
          {" · "}{occurrence.timezone}{" · "}
          {href ? <a href={href} target="_blank" rel="noreferrer">{t(strings.fasting.scheduleInPlanner)}</a> : t(strings.fasting.calendarUnavailable)}
        </p>;
      })}
    </div>}
    {notice && <p role="status" className="meal-feedback-notice">{notice}</p>}
    {error && <p role="alert" className="text-app-danger">{error}</p>}
  </section>;
}
