import { useReducer, useState, type CSSProperties } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useCloseDay, useFocusMinutes } from "../../data/review";
import { reasonOf } from "../../data/rpcErrors";
import { useDayCapacity, useTodayView } from "../../data/today";
import {
  closeDayReducer, DESTINATIONS, destinationOf, INITIAL, movesOf, REASONS, STEPS, tomorrowFreeAfter, type LeftItem,
} from "../../model/closeDay";
import { dayShort, dur } from "../../model/format";
import { addDays } from "../../model/time";
import type { TodayEntry } from "../../model/today";
import { useWorkActions } from "../../overlays/workActions";
import { useOverlays } from "../../state/overlays";
import { useToast } from "../../state/toast";
import { Chip } from "../../ui/bits";
import { ItemRow } from "../../ui/ItemRow";
import { Rich } from "../../overlays/Rich";
import { LoadError, PageLoading } from "../../ui/states";

const copy = strings.observatory.review.close;
const HEADING: CSSProperties = { fontSize: 28 };
const REASON_BUTTON: CSSProperties = { height: 28, fontSize: 12 };
const PROMPTS = ["wentWell", "askedTooMuch", "protect"] as const;

/** Close the day in three steps (v4 Review "close"). Nothing moves until the last step. */
export function CloseDay() {
  const { t } = useTranslation();
  const toast = useToast();
  const view = useTodayView();
  const { today } = view;
  const tomorrow = useDayCapacity(addDays(today, 1));
  const focus = useFocusMinutes(today);
  const close = useCloseDay();
  const [state, dispatch] = useReducer(closeDayReducer, INITIAL);
  const [busy, setBusy] = useState(false);

  if (view.loading) return <PageLoading />;
  if (view.error) return <LoadError error={view.error} onRetry={view.retry} />;

  const { scheduled, anyTime, done } = view.groups;
  const all = [...scheduled, ...anyTime, ...done];
  const left: LeftItem[] = [...scheduled, ...anyTime].flatMap((e) => (e.placement ? [{
    workItemId: e.row.id, allocationId: e.placement.allocationId, revision: e.placement.revision, minutes: e.row.estimateMinutes,
    title: e.row.title, workRevision: view.records.get(e.row.id)?.revision ?? 0n,
  }] : []));
  const moves = movesOf(state, left, today);
  const free = tomorrow.data ? tomorrowFreeAfter(tomorrow.data.free, moves, today) : null;
  const st = state.step;

  const finish = () => {
    setBusy(true);
    close(today, moves, state.note)
      .then((freeTomorrow) => {
        dispatch({ type: "reset" });
        toast(freeTomorrow === null ? t(copy.closed) : t(copy.closedFree, { d: dur(Math.max(0, freeTomorrow)) }), { ms: 3500 });
      })
      .catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) })))
      .finally(() => setBusy(false));
  };

  let body;
  if (st === 0) {
    body = (
      <>
        <div className="serif" style={HEADING}>{t(copy.doneTitle)}</div>
        <div className="muted">{t(copy.doneHint)}</div>
        <div style={{ marginTop: 12 }}>
          {all.map((e) => <DoneRow key={e.key} entry={e} focusMinutes={focus.data?.get(e.row.id) ?? 0} revision={view.records.get(e.row.id)?.revision ?? 0n} />)}
          {!all.length ? <div className="faint">{t(copy.nothingPlanned)}</div> : null}
        </div>
      </>
    );
  } else if (st === 1) {
    body = (
      <>
        <div className="serif" style={HEADING}>{t(copy.leftTitle)}</div>
        <div className="muted">{t(copy.leftHint)}</div>
        {left.map((item, i) => (
          <div key={item.allocationId} className="card rise" style={{ ["--i" as string]: i, padding: "13px 15px", marginTop: 10 }}>
            <div className="row"><b style={{ fontWeight: 600, flex: 1 }}>{item.title}</b><span className="faint">{dur(item.minutes)}</span></div>
            <div className="choice" style={{ marginTop: 9 }}>
              {DESTINATIONS.map((d) => {
                const on = destinationOf(state, item.workItemId) === d;
                const picked = d === "pick" ? state.picked[item.workItemId] : undefined;
                return (
                  <button type="button" key={d} className={on ? "on" : ""} aria-pressed={on} onClick={() => dispatch({ type: "dest", id: item.workItemId, dest: d })}>
                    {picked ? dayShort(picked) : t(copy.dest[d])}
                  </button>
                );
              })}
              {destinationOf(state, item.workItemId) === "pick" ? (
                <input
                  className="field" type="date" aria-label={t(copy.dest.pick)} min={addDays(today, 1)}
                  value={state.picked[item.workItemId] ?? ""}
                  onChange={(e) => { if (e.target.value) dispatch({ type: "pick", id: item.workItemId, date: e.target.value }); }}
                />
              ) : null}
            </div>
            <div className="choice" style={{ marginTop: 7, alignItems: "center" }}>
              <span className="faint" style={{ fontSize: 12.5, marginRight: 2 }}>{t(copy.why)}</span>
              {REASONS.map((r) => {
                const on = state.reason[item.workItemId] === r;
                return <button type="button" key={r} className={on ? "on" : ""} aria-pressed={on} style={REASON_BUTTON} onClick={() => dispatch({ type: "reason", id: item.workItemId, reason: r })}>{t(copy.reasons[r])}</button>;
              })}
            </div>
          </div>
        ))}
        {!left.length ? <div className="faint" style={{ marginTop: 12 }}>{t(copy.nothingLeft)}</div> : null}
        {free !== null && left.length ? (
          <div className="faint" style={{ fontSize: 12.5, marginTop: 12 }}>
            <Rich k={free < 0 ? copy.tomorrowOver : copy.tomorrowFree} values={{ d: dur(Math.abs(free)) }} />
          </div>
        ) : null}
      </>
    );
  } else {
    body = (
      <>
        <div className="serif" style={HEADING}>{t(copy.noteTitle)}</div>
        <div className="muted">{t(copy.noteHint)}</div>
        <textarea className="note" style={{ marginTop: 12 }} aria-label={t(copy.noteTitle)} placeholder={t(copy.notePlaceholder)} value={state.note} onChange={(e) => dispatch({ type: "note", note: e.target.value })} />
        <div className="choice" style={{ marginTop: 8 }}>
          {PROMPTS.map((p) => (
            <button type="button" key={p} onClick={() => dispatch({ type: "note", note: state.note.trim() ? `${state.note.trimEnd()} ${t(copy.prompts[p])} ` : `${t(copy.prompts[p])} ` })}>{t(copy.prompts[p])}</button>
          ))}
        </div>
      </>
    );
  }

  return (
    <div className="glass rise" style={{ ["--i" as string]: 1, padding: "20px 22px", maxWidth: 780, marginTop: 14 }}>
      <div className="steps">{Array.from({ length: STEPS }, (_, i) => <span key={i} className={i <= st ? "on" : ""} />)}</div>
      <div className="stepbody" key={st}>{body}</div>
      <div className="row" style={{ marginTop: 18 }}>
        {st ? <button type="button" className="btn" onClick={() => dispatch({ type: "step", step: st - 1 })}>{t(copy.back)}</button> : null}
        <span className="spacer" />
        <span className="faint" style={{ fontSize: 12.5 }}>{t(copy.stepOf, { n: st + 1, total: STEPS })}</span>
        {st < STEPS - 1
          ? <button type="button" className="btn primary" onClick={() => dispatch({ type: "step", step: st + 1 })}>{t(copy.next)}</button>
          : <button type="button" className="btn primary" disabled={busy} onClick={finish}>{t(copy.closeDay)}</button>}
      </div>
    </div>
  );
}

/** A row in "What got done?": its check, and what focus recorded against the plan. */
function DoneRow({ entry, focusMinutes, revision }: { entry: TodayEntry; focusMinutes: number; revision: bigint }) {
  const { t } = useTranslation();
  const { openDrawer } = useOverlays();
  const actions = useWorkActions();
  const [popping, setPopping] = useState(false);
  const { row } = entry;
  const ref = { id: row.id, title: row.title, revision, estimate: row.estimateMinutes };
  const over = focusMinutes - row.estimateMinutes;
  const chip = focusMinutes > 0
    ? <Chip tone="ok">{over > 0 ? t(copy.focusOver, { d: dur(focusMinutes), over: dur(over) }) : t(copy.focus, { d: dur(focusMinutes) })}</Chip>
    : <Chip>{t(copy.planned, { d: dur(row.estimateMinutes) })}</Chip>;
  return (
    <ItemRow
      row={row}
      popping={popping}
      onOpen={() => openDrawer({ kind: "task", id: row.id })}
      onToggle={() => {
        if (row.done) {
          void actions.reopen(ref);
          return;
        }
        setPopping(true);
        void actions.complete(ref);
      }}
      actions={chip}
    />
  );
}
