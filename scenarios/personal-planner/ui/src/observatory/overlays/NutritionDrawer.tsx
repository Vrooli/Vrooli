import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { handoffFailure, useNutritionCommands, useNutritionEvent, type CalendarEvent, type HandoffFailure } from "../data/calendar";
import { dayLong, dur } from "../model/format";
import {
  editOf, editOfEvent, editProblem, eventDate, eventInputOf, instantsOf, MAX_BLOCK_MINUTES, MAX_EVENT_MINUTES, newerPlan, readCalendarHandoff, sameSource,
  wallMinute, withoutHandoff, type NutritionProposal, type ProposalEdit,
} from "../model/nutritionHandoff";
import { useSources } from "../pages/calendar/useCalendar";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";

const copy = strings.observatory.calendar.nutrition;
/** Nutrition Planner's calendar source (its prep, cook and meal blocks). */
const NOOCH_SOURCE = "app:nutrition-planner";

/**
 * A proposal from Nutrition Planner, opened from its link. Nothing is stored
 * until the owner confirms; the command key finds an event already accepted
 * for the same source, which the owner reviews, edits, cancels or restores.
 */
export function NutritionDrawer({ closing, onClose }: { closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const location = useLocation();
  const navigate = useNavigate();
  const { proposal, error } = useMemo(() => readCalendarHandoff(location.search, location.hash), [location.search, location.hash]);
  // Leaving the drawer takes the link out of the address, so it does not reopen.
  const close = () => {
    void navigate({ pathname: location.pathname, search: withoutHandoff(location.search), hash: "" }, { replace: true });
    onClose();
  };
  const head = <NoochChip kind={proposal?.kind} />;
  if (!proposal) {
    return (
      <Drawer head={head} closing={closing} onClose={close} label={t(copy.unreadable)}>
        <div className="kicker">{t(copy.kicker)}</div>
        <div className="dt">{t(copy.unreadable)}</div>
        <p className="muted">{t(copy.errors[error ?? "block"])} {t(copy.nothingAdded)}</p>
      </Drawer>
    );
  }
  return <Proposal key={proposal.key} proposal={proposal} head={head} closing={closing} onClose={close} />;
}

function NoochChip({ kind }: { kind?: NutritionProposal["kind"] }) {
  const { t } = useTranslation();
  const { rows, nameOf } = useSources();
  const source = rows.find((row) => row.id === NOOCH_SOURCE);
  const color = source?.color;
  return (
    <>
      <span className="chip"><span className="dot" style={{ background: color, color }} />{source ? nameOf(source) : t(copy.source)}</span>
      {kind ? <span className="chip">{t(copy.kinds[kind])}</span> : null}
    </>
  );
}

function Proposal({ proposal, head, closing, onClose }: { proposal: NutritionProposal; head: ReactNode; closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const accepted = useNutritionEvent(proposal.key);
  const title = proposal.title || t(copy.defaultTitle[proposal.kind]);
  const recipe = proposal.nutritionOrigin?.recipe_id ?? proposal.mealOrigin?.recipe_id;
  const recipeRevision = proposal.nutritionOrigin?.recipe_revision ?? proposal.mealOrigin?.recipe_revision;

  let body: ReactNode;
  if (accepted.isPending) {
    body = <p className="muted" role="status">{t(copy.checking)}</p>;
  } else if (accepted.isError) {
    body = (
      <>
        <p className="muted" role="alert">{t(handoffFailure(accepted.error) === "access" ? copy.failure.access : copy.checkFailed)} {t(copy.nothingAdded)}</p>
        <div className="dacts"><button type="button" className="btn" disabled={accepted.isFetching} onClick={() => void accepted.refetch()}><Icon name="repeat" size={14} />{t(copy.checkAgain)}</button></div>
      </>
    );
  } else if (accepted.data && !sameSource(proposal, accepted.data)) {
    body = <Collision event={accepted.data} />;
  } else if (accepted.data?.all_day) {
    body = <><Summary event={accepted.data} proposal={proposal} /><p className="muted">{t(copy.allDay)}</p></>;
  } else if (accepted.data) {
    body = <><Summary event={accepted.data} proposal={proposal} /><Editor key={accepted.data.revision} proposal={proposal} event={accepted.data} title={title} onRecheck={() => accepted.refetch()} /></>;
  } else if (!proposal.nutritionOrigin && !proposal.mealOrigin) {
    // Older links without a source pin can only find what they once added.
    body = <p className="muted">{t(copy.reopenOnly)}</p>;
  } else {
    body = <><p className="muted">{t(copy.review)}</p><Editor proposal={proposal} event={null} title={title} onRecheck={() => accepted.refetch()} onCancel={onClose} /></>;
  }

  return (
    <Drawer head={head} closing={closing} onClose={onClose} label={title}>
      <div className="kicker">{t(copy.kicker)}</div>
      <div className="dt">{accepted.data?.title ?? title}</div>
      <div className="muted" style={{ fontSize: 15 }}>{t(copy.planned, { day: dayLong(proposal.date), revision: proposal.planRevision })}</div>
      {recipe ? <div className="faint" style={{ fontSize: 12.5, marginTop: 4 }}>{t(copy.recipe, { recipe, revision: recipeRevision ?? "" })}</div> : null}
      {body}
    </Drawer>
  );
}

/** The accepted event as it stands, with what changed since. */
function Summary({ event, proposal }: { event: CalendarEvent; proposal: NutritionProposal }) {
  const { t } = useTranslation();
  const day = eventDate(event);
  const newer = newerPlan(proposal, event);
  return (
    <div className="focusbox" style={{ gridTemplateColumns: "1fr" }}>
      <div>
        <span className="kicker">{t(event.canceled ? copy.canceledHead : copy.acceptedHead)}</span>
        <div style={{ marginTop: 6, fontSize: 15 }}>{t(copy.revision, { day: dayLong(day), revision: event.revision })}</div>
        {event.canceled ? <div className="faint" style={{ fontSize: 12.5, marginTop: 4 }}>{t(copy.canceledNote)}</div> : null}
        {newer ? <div className="faint" role="status" style={{ fontSize: 12.5, marginTop: 4 }}>{t(copy.newerPlan, { revision: newer })}</div> : null}
        {!event.canceled && day !== proposal.date ? <div className="faint" role="status" style={{ fontSize: 12.5, marginTop: 4 }}>{t(copy.moved, { day: dayLong(day) })}</div> : null}
      </div>
    </div>
  );
}

/** The key already belongs to an event from a different source: nothing is offered for saving. */
function Collision({ event }: { event: CalendarEvent }) {
  const { t } = useTranslation();
  const { openDrawer } = useOverlays();
  return (
    <>
      <p className="muted" role="status">{t(copy.collision)}</p>
      <div className="field-row"><span>{t(copy.existing)}</span><span>{t(copy.revisionOf, { title: event.title, day: dayLong(eventDate(event)), revision: event.revision })}</span></div>
      <div className="dacts"><button type="button" className="btn" onClick={() => openDrawer({ kind: "event", id: `event:${event.id}` })}><Icon name="arrowr" size={14} />{t(copy.openEvent)}</button></div>
    </>
  );
}

/** Review before saving (no event yet) or change the accepted one; the same fields either way. */
function Editor({ proposal, event, title, onRecheck, onCancel }: {
  proposal: NutritionProposal; event: CalendarEvent | null; title: string; onRecheck: () => Promise<unknown>; onCancel?: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const location = useLocation();
  const navigate = useNavigate();
  const { setGhost, openDrawer } = useOverlays();
  const { create, update, cancel } = useNutritionCommands(proposal.key);
  const [edit, setEdit] = useState<ProposalEdit>(() => (event ? editOfEvent(proposal, event) : { ...editOf(proposal), title }));
  const [tried, setTried] = useState(false);
  const [failure, setFailure] = useState<HandoffFailure | null>(null);
  const instants = instantsOf(edit);
  const problem = editProblem(proposal, edit);
  const limit = proposal.link === "block" ? MAX_BLOCK_MINUTES : MAX_EVENT_MINUTES;
  const busy = create.isPending || update.isPending || cancel.isPending;
  const locked = busy || failure === "access" || failure === "uncertain" || !!event?.canceled;
  const change = (patch: Partial<ProposalEdit>) => setEdit((e) => ({ ...e, ...patch }));

  // The proposed time shows on the grid as a preview while the owner decides.
  const start = wallMinute(edit.time);
  useEffect(() => {
    if (event || start === null || edit.minutes < 1) { setGhost(null); return; }
    setGhost({ taskId: proposal.key, title: edit.title || title, blocks: [{ date: edit.date, start, minutes: edit.minutes }] });
  }, [event, start, edit.date, edit.minutes, edit.title, title, proposal.key, setGhost]);

  const failed = (error: unknown) => setFailure(handoffFailure(error));
  const confirm = () => {
    setTried(true);
    const input = eventInputOf(proposal, edit);
    if (!input) return;
    setFailure(null);
    if (event) {
      update.mutate({ event, input }, { onSuccess: (saved) => toast(t(copy.savedToast, { title: saved.title })), onError: failed });
      return;
    }
    // The saved event lands in the lookup cache, which swaps this editor for the
    // accepted one; a promise (not a per-call callback) outlives that swap.
    create.mutateAsync({ key: proposal.key, input, mealOrigin: proposal.mealOrigin, nutritionOrigin: proposal.nutritionOrigin }).then((saved) => {
      const day = eventDate(saved);
      toast(t(copy.addedToast, { title: saved.title, day: dayLong(day), time: edit.time }));
      // Review the accepted event on its day, as the old handoff did.
      const search = new URLSearchParams(withoutHandoff(location.search));
      search.set("day", day);
      void navigate({ pathname: location.pathname, search: `?${search.toString()}`, hash: "" }, { replace: true });
      openDrawer({ kind: "event", id: `event:${saved.id}` });
    }, failed);
  };
  const recheck = async () => {
    setFailure(null);
    await onRecheck();
  };

  return (
    <>
      <div className="field-row"><span>{t(copy.fields.title)}</span>
        <input className="field" aria-label={t(copy.fields.title)} value={edit.title} maxLength={140} disabled={locked} onChange={(e) => change({ title: e.target.value })} /></div>
      <div className="field-row"><span>{t(copy.fields.day)}</span>
        <input className="field" type="date" aria-label={t(copy.fields.day)} value={edit.date} disabled={locked} onChange={(e) => change({ date: e.target.value, fold: null, moveConfirmed: false })} /></div>
      <div className="field-row"><span>{t(copy.fields.starts)}</span>
        <div className="row" style={{ gap: 8 }}>
          <input className="field" type="time" aria-label={t(copy.fields.starts)} value={edit.time} disabled={locked} onChange={(e) => change({ time: e.target.value, fold: null })} />
          <input className="field" type="number" aria-label={t(copy.fields.length)} min={1} max={limit} step={5} style={{ width: 84 }} value={edit.minutes || ""} disabled={locked}
            onChange={(e) => change({ minutes: Number(e.target.value) })} />
          <span className="faint" style={{ fontSize: 12.5 }}>{edit.minutes > 0 ? dur(edit.minutes) : t(copy.fields.minutes)}</span>
        </div>
      </div>
      <div className="field-row"><span>{t(copy.fields.zone)}</span>
        <input className="field" aria-label={t(copy.fields.zone)} value={edit.timezone} disabled={locked} onChange={(e) => change({ timezone: e.target.value.trim(), fold: null })} /></div>
      {instants.length > 1 ? (
        <div className="field-row"><span>{t(copy.fields.which, { time: edit.time })}</span>
          <div className="choice" role="group" aria-label={t(copy.fields.which, { time: edit.time })}>
            {[copy.fold.earlier, copy.fold.later].map((label, i) => (
              <button type="button" key={label} className={edit.fold === i ? "on" : ""} aria-pressed={edit.fold === i} disabled={locked} onClick={() => change({ fold: i })}>{t(label)}</button>
            ))}
          </div>
        </div>
      ) : null}
      {proposal.link === "block" && edit.date !== proposal.date && !event ? (
        <label className="row" style={{ gap: 8, marginTop: 8, fontSize: 13.5 }}>
          <input type="checkbox" checked={edit.moveConfirmed} disabled={locked} onChange={(e) => change({ moveConfirmed: e.target.checked })} />
          {t(copy.confirmMove, { day: dayLong(proposal.date) })}
        </label>
      ) : null}
      {tried && problem ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginTop: 8 }}>{t(copy.problems[problem], { max: limit })}</p> : null}
      {failure ? <p className="faint" role="alert" style={{ fontSize: 12.5, marginTop: 8 }}>{t(copy.failure[failure])}</p> : null}
      <div className="dacts">
        {event?.canceled ? null : (
          <button type="button" className="btn primary" disabled={locked} onClick={confirm}>
            <Icon name="check" size={14} />{t(event ? copy.saveChanges : copy.add)}
          </button>
        )}
        {event ? (
          <button type="button" className="btn" disabled={busy || failure === "access" || failure === "uncertain"}
            onClick={() => cancel.mutate(event, { onSuccess: (now) => toast(t(now.canceled ? copy.canceledToast : copy.restoredToast, { title: now.title })), onError: failed })}>
            {t(event.canceled ? copy.restore : copy.cancelEvent)}
          </button>
        ) : <button type="button" className="btn" disabled={busy} onClick={onCancel}>{t(copy.notNow)}</button>}
        {failure && failure !== "access" ? <button type="button" className="btn" onClick={() => void recheck()}><Icon name="repeat" size={14} />{t(copy.checkAgain)}</button> : null}
      </div>
    </>
  );
}
