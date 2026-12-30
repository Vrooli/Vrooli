import { useEffect, useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { CalendarEvent, CalendarEventInput } from "../../api/calendar";
import { commandKey } from "../data/commandKey";
import { calendarEventFailure, useCalendarEvent, useManualCalendarEvents, type CalendarEventFailure, type PendingCheckState } from "../data/calendarEvents";
import type { PendingCalendarCreate } from "../data/calendarPending";
import { useDraftGuard } from "../data/liveChanges";
import { useWorkspaceNow } from "../data/today";
import {
  draftInstants, draftOfManualEvent, emptyManualEventDraft, manualEventInput, manualEventProblem,
  type ManualEventDraft, type ManualEventProblem,
} from "../model/calendarEvent";
import { dayLong, dur } from "../model/format";
import { hm } from "../model/time";
import { localParts } from "../model/nutritionHandoff";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";

const copy = strings.observatory.calendar.eventEditor;
const MAX_MINUTES = 1440;

/**
 * Manual calendar event creation and editing. A new event is reviewed against
 * its exact create key before anything is sent; when the reply is uncertain or
 * the browser is offline, the reviewed draft stays under the auth workspace's
 * own pending queue until an exact lookup confirms whether it exists.
 */
export function EventEditorDrawer({ id, closing, onClose }: { id?: string; closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const { today, timeZone } = useWorkspaceNow();
  const query = useCalendarEvent(id ?? null);
  const { openDrawer } = useOverlays();
  const toast = useToast();
  const { workspace, pending, states, saveCreate, updateEvent, checkPending, discardPending } = useManualCalendarEvents();
  const [baseEvent, setBaseEvent] = useState<CalendarEvent | null>(null);
  const [loadedId, setLoadedId] = useState<string | null>(null);
  const [draft, setDraft] = useState<ManualEventDraft>(() => emptyManualEventDraft(today, timeZone));
  const [timezoneTouched, setTimezoneTouched] = useState(false);
  const [step, setStep] = useState<"edit" | "review" | "pending">("edit");
  const [reviewed, setReviewed] = useState<{ snapshot: string; input: CalendarEventInput } | null>(null);
  const [createKey, setCreateKey] = useState<string | null>(null);
  const [problem, setProblem] = useState<ManualEventProblem | null>(null);
  const [failure, setFailure] = useState<CalendarEventFailure | null>(null);
  const [busy, setBusy] = useState(false);
  const [queuedKey, setQueuedKey] = useState<string | null>(null);

  useEffect(() => {
    if (!id || !query.data || loadedId === id) return;
    setBaseEvent(query.data);
    setDraft(draftOfManualEvent(query.data));
    setLoadedId(id);
  }, [id, query.data, loadedId]);

  // A new draft starts in the workspace zone once its profile arrives, unless the owner changed it.
  useEffect(() => {
    if (id || timezoneTouched) return;
    setDraft((current) => (current.timezone === timeZone ? current : { ...current, timezone: timeZone, fold: null }));
  }, [id, timeZone, timezoneTouched]);

  const editing = baseEvent !== null;
  const loading = !!id && !baseEvent && !query.isError;
  const latest = query.data;
  const changedElsewhere = !!baseEvent && !!latest && latest.revision !== baseEvent.revision;
  const initialDraft = baseEvent ? draftOfManualEvent(baseEvent) : null;
  const draftDirty = !initialDraft || JSON.stringify(draft) !== JSON.stringify(initialDraft);
  useDraftGuard(step !== "edit" || busy || !!queuedKey || draftDirty || loading);

  const change = (patch: Partial<ManualEventDraft>) => {
    if (patch.timezone !== undefined) setTimezoneTouched(true);
    setDraft((current) => ({ ...current, ...patch }));
    setProblem(null);
  };

  const review = () => {
    const nextProblem = manualEventProblem(draft);
    setProblem(nextProblem);
    if (nextProblem) return;
    const input = manualEventInput(draft, baseEvent ?? undefined);
    if (!input) return;
    const snapshot = JSON.stringify(input);
    let key = createKey;
    if (!baseEvent) {
      if (!key || reviewed?.snapshot !== snapshot) key = commandKey("event");
      setCreateKey(key);
    }
    setReviewed({ snapshot, input });
    setFailure(null);
    setStep("review");
  };

  const back = () => {
    setStep("edit");
    setFailure(null);
    setProblem(null);
  };

  const save = async () => {
    if (busy) return;
    const input = reviewed?.input ?? manualEventInput(draft, baseEvent ?? undefined);
    if (!input) {
      setStep("edit");
      setProblem(manualEventProblem(draft));
      return;
    }
    setBusy(true);
    setFailure(null);
    try {
      if (baseEvent) {
        const result = await updateEvent(baseEvent, input);
        if (result.status === "created") {
          toast(t(copy.saved, { title: result.event.title }));
          setBaseEvent(result.event);
          onClose();
        } else if (result.status === "failed") {
          setFailure(result.failure);
        } else {
          setFailure("uncertain");
        }
        return;
      }
      const key = createKey ?? commandKey("event");
      if (!createKey) setCreateKey(key);
      const result = await saveCreate({ key, input, createdAt: new Date().toISOString() });
      if (result.status === "created") {
        toast(t(copy.created, { title: result.event.title }));
        onClose();
        openDrawer({ kind: "event", id: `event:${result.event.id}` });
      } else if (result.status === "pending") {
        setQueuedKey(result.pending.key);
        setStep("pending");
      } else {
        setFailure(result.failure);
      }
    } finally {
      setBusy(false);
    }
  };

  const reloadLatest = async () => {
    setFailure(null);
    setProblem(null);
    const result = await query.refetch();
    if (result.data) {
      setBaseEvent(result.data);
      setDraft(draftOfManualEvent(result.data));
      setLoadedId(result.data.id);
      setReviewed(null);
      setCreateKey(null);
      setStep("edit");
    } else if (result.error) {
      setFailure(calendarEventFailure(result.error));
    }
  };

  const checkOne = async (entry: Parameters<typeof checkPending>[0]) => {
    const result = await checkPending(entry);
    if (result.status === "created") toast(t(copy.pending.created, { title: result.event.title }));
  };

  const instants = draftInstants(draft);
  const reviewDay = draft.date;
  const reviewTime = draft.allDay
    ? ""
    : draft.start && draft.minutes > 0
      ? `${draft.start}–${hm((Number(draft.start.slice(0, 2)) * 60) + Number(draft.start.slice(3, 5)) + draft.minutes)}`
      : "";

  return (
    <Drawer head={<span className="chip">{t(copy.kicker)}</span>} closing={closing} onClose={onClose} label={t(copy.label)}>
      <div className="kicker">{t(copy.kicker)}</div>
      <div className="dt">{editing ? baseEvent.title : draft.title.trim() || t(copy.new)}</div>
      {loading ? <p className="muted" role="status">{t(strings.observatory.common.loading)}</p> : null}
      {!loading && query.isError && !baseEvent ? (
        <>
          <p className="muted" role="alert">{t(calendarEventFailure(query.error) === "access" ? copy.failure.access : copy.failure.uncertain)}</p>
          <div className="dacts"><button type="button" className="btn" onClick={() => void reloadLatest()} disabled={query.isFetching}><Icon name="repeat" size={14} />{t(strings.observatory.common.retry)}</button></div>
        </>
      ) : null}
      {!loading && (!id || baseEvent) ? (
        <>
          {!workspace ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginBottom: 8 }}>{t(copy.failure.access)}</p> : null}
          {changedElsewhere ? (
            <p className="faint" role="status" style={{ fontSize: 12.5, marginBottom: 8 }}>{t(copy.changedElsewhere)}</p>
          ) : null}
          {step === "edit" ? (
            <>
              <div className="field-row"><span>{t(copy.title)}</span>
                <input className="field" aria-label={t(copy.title)} value={draft.title} maxLength={140} disabled={busy} onChange={(e) => change({ title: e.target.value })} /></div>
              <div className="field-row"><span>{t(copy.date)}</span>
                <input className="field" type="date" aria-label={t(copy.date)} value={draft.date} disabled={busy}
                  onChange={(e) => change({ date: e.target.value, fold: null })} /></div>
              <div className="field-row"><span>{t(copy.allDay)}</span>
                <input type="checkbox" aria-label={t(copy.allDay)} checked={draft.allDay} disabled={busy}
                  onChange={(e) => change({ allDay: e.target.checked, fold: null, endDate: draft.endDate > draft.date ? draft.endDate : draft.date })} /></div>
              {draft.allDay ? (
                <div className="field-row"><span>{t(copy.endDate)}</span>
                  <input className="field" type="date" aria-label={t(copy.endDate)} value={draft.endDate} min={draft.date} disabled={busy}
                    onChange={(e) => change({ endDate: e.target.value })} /></div>
              ) : (
                <>
                  <div className="field-row"><span>{t(copy.starts)}</span>
                    <input className="field" type="time" aria-label={t(copy.starts)} value={draft.start} disabled={busy}
                      onChange={(e) => change({ start: e.target.value, fold: null })} /></div>
                  {instants.length > 1 ? (
                    <div className="field-row"><span>{t(copy.which, { time: draft.start })}</span>
                      <div className="choice" role="group" aria-label={t(copy.which, { time: draft.start })}>
                        {[copy.fold.earlier, copy.fold.later].map((label, i) => (
                          <button type="button" key={label} className={draft.fold === i ? "on" : ""} aria-pressed={draft.fold === i} disabled={busy}
                            onClick={() => change({ fold: i })}>{t(label)}</button>
                        ))}
                      </div>
                    </div>
                  ) : null}
                  <div className="field-row"><span>{t(copy.length)}</span>
                    <div className="row" style={{ gap: 8 }}>
                      <input className="field" type="number" aria-label={t(copy.length)} min={1} max={MAX_MINUTES} step={5} style={{ width: 96 }}
                        value={draft.minutes || ""} disabled={busy} onChange={(e) => change({ minutes: Number(e.target.value) })} />
                      <span className="faint" style={{ fontSize: 12.5 }}>{draft.minutes > 0 ? dur(draft.minutes) : t(copy.minutes)}</span>
                    </div>
                  </div>
                  <div className="field-row"><span>{t(copy.zone)}</span>
                    <input className="field" aria-label={t(copy.zone)} value={draft.timezone} disabled={busy}
                      onChange={(e) => change({ timezone: e.target.value.trim(), fold: null })} /></div>
                </>
              )}
              <div className="field-row"><span>{t(copy.availability)}</span>
                <select className="field" aria-label={t(copy.availability)} value={draft.availability} disabled={busy}
                  onChange={(e) => change({ availability: e.target.value === "free" ? "free" : "busy" })}>
                  <option value="busy">{t(copy.busy)}</option>
                  <option value="free">{t(copy.free)}</option>
                </select>
              </div>
              <div className="field-row" style={{ alignItems: "start" }}><span style={{ paddingTop: 6 }}>{t(copy.notes)}</span>
                <textarea className="field" aria-label={t(copy.notes)} rows={3} value={draft.notes} maxLength={2000} disabled={busy}
                  onChange={(e) => change({ notes: e.target.value })} /></div>
              {problem ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginTop: 8 }}>{t(copy.problems[problem])}</p> : null}
              {failure ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginTop: 8 }}>{t(copy.failure[failure])}</p> : null}
              <div className="dacts">
                <button type="button" className="btn primary" onClick={review} disabled={busy || !workspace}>{t(copy.review)}</button>
                {editing && failure === "conflict" ? <button type="button" className="btn" onClick={() => void reloadLatest()} disabled={busy || query.isFetching}><Icon name="repeat" size={14} />{t(copy.reload)}</button> : null}
              </div>
            </>
          ) : null}
          {step === "review" ? (
            <>
              <div className="focusbox" style={{ gridTemplateColumns: "1fr" }}>
                <div>
                  <span className="kicker">{t(copy.reviewHead)}</span>
                  <div style={{ marginTop: 6, fontSize: 15 }}>{draft.title.trim()}</div>
                  <div className="muted" style={{ fontSize: 14, marginTop: 4 }}>
                    {draft.allDay ? t(copy.allDaySummary, { day: dayLong(reviewDay) }) : t(copy.timedSummary, { day: dayLong(reviewDay), time: reviewTime })}
                  </div>
                  <div className="faint" style={{ fontSize: 12.5, marginTop: 4 }}>{t(copy.reviewNote)}</div>
                </div>
              </div>
              <div className="field-row"><span>{t(copy.availability)}</span><span>{t(draft.availability === "free" ? copy.free : copy.busy)}</span></div>
              {draft.allDay ? <div className="field-row"><span>{t(copy.endDate)}</span><span>{dayLong(draft.endDate)}</span></div> : null}
              {draft.notes ? <div className="field-row"><span>{t(copy.notes)}</span><span>{draft.notes}</span></div> : null}
              {changedElsewhere ? <p className="faint" role="status" style={{ fontSize: 12.5, marginTop: 8 }}>{t(copy.changedElsewhere)}</p> : null}
              {failure ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginTop: 8 }}>{t(failure === "uncertain" && editing ? copy.uncertainEdit : copy.failure[failure])}</p> : null}
              {failure === "conflict" || failure === "uncertain" ? <p className="faint" style={{ fontSize: 12.5, marginTop: 6 }}>{t(copy.reloadNote)}</p> : null}
              <div className="dacts">
                <button type="button" className="btn" onClick={back} disabled={busy}>{t(copy.back)}</button>
                <button type="button" className="btn primary" onClick={() => void save()} disabled={busy || !workspace}>
                  <Icon name="check" size={14} />{busy ? t(copy.working) : t(editing ? copy.saveChanges : copy.save)}
                </button>
                {editing && (failure === "conflict" || failure === "uncertain" || changedElsewhere) ? (
                  <button type="button" className="btn" onClick={() => void reloadLatest()} disabled={busy || query.isFetching}><Icon name="repeat" size={14} />{t(copy.reload)}</button>
                ) : null}
              </div>
            </>
          ) : null}
          {step === "pending" ? (
            <>
              <p className="muted" role="status">{t(copy.pending.kept)}</p>
              <p className="faint" style={{ fontSize: 12.5 }}>{t(copy.pending.queued)}</p>
              <div className="dacts"><button type="button" className="btn" onClick={onClose}>{t(strings.observatory.common.close)}</button></div>
            </>
          ) : null}
        </>
      ) : null}
      <PendingList pending={pending} states={states} onCheck={(entry) => void checkOne(entry)} onDiscard={discardPending} />
    </Drawer>
  );
}

function PendingList({ pending, states, onCheck, onDiscard }: {
  pending: PendingCalendarCreate[];
  states: Record<string, PendingCheckState>;
  onCheck: (entry: PendingCalendarCreate) => void;
  onDiscard: (key: string) => void;
}) {
  const { t } = useTranslation();
  if (!pending.length) return null;
  return (
    <section aria-label={t(copy.pending.title)} style={{ marginTop: 18 }}>
      <div className="sect-h"><span className="label">{t(copy.pending.title)}</span><span className="spacer" /><span className="faint" style={{ fontSize: 12 }}>{t(copy.pending.count, { count: pending.length })}</span></div>
      <p className="faint" style={{ fontSize: 12.5 }}>{t(copy.pending.note)}</p>
      {pending.map((entry) => {
        const state = states[entry.key];
        const day = entry.input.all_day
          ? entry.input.start_date
          : localParts(new Date(entry.input.start_at), entry.input.timezone).date;
        return (
          <div key={entry.key} className="focusbox" style={{ gridTemplateColumns: "1fr", marginTop: 8 }}>
            <div>
              <b>{entry.input.title}</b>
              <div className="faint" style={{ fontSize: 12.5 }}>{dayLong(day)}</div>
              {state === "checking" ? <div role="status">{t(copy.pending.checking)}</div> : state && state !== "done" ? <div role="alert">{t(copy.pending.failed[state])}</div> : <div className="faint" style={{ fontSize: 12.5 }}>{t(copy.pending.queued)}</div>}
              <div className="dacts">
                <button type="button" className="btn sm" onClick={() => onCheck(entry)} disabled={state === "checking"}>
                  <Icon name="repeat" size={13} />{t(copy.pending.checkNow)}
                </button>
                <button type="button" className="btn sm" aria-label={t(copy.pending.discardName, { title: entry.input.title })} onClick={() => onDiscard(entry.key)} disabled={state === "checking"}>
                  {t(copy.pending.discard)}
                </button>
              </div>
            </div>
          </div>
        );
      })}
    </section>
  );
}
