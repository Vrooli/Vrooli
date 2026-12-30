import { useState, type ReactNode } from "react";
import { Trans } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useOpenPromises, useWhatIf, WHAT_IF_KINDS, type WhatIfChange, type WhatIfKind, type WhatIfLine } from "../data/calendar";
import { reasonOf } from "../data/rpcErrors";
import { useChangeTimeOff } from "../data/settings";
import { useActiveWork } from "../data/work";
import { useWorkspaceNow } from "../data/today";
import { dayLong, dayShort, dur, monthDay } from "../model/format";
import { addDays, hm, weekdayIndex, type IsoDate } from "../model/time";
import { useToast } from "../state/toast";
import { Drawer } from "../ui/Drawer";
import { TimeSelect } from "../pages/settings/TimeSelect";

const copy = strings.observatory.calendar.whatIf;
const ADD_LENGTHS = [30, 60, 90, 120, 180, 240, 480];
const HORIZON_DAYS = 28;

/** The next weekday after today: the natural day to try taking off. */
function nextWorkday(today: IsoDate): IsoDate {
  let d = addDays(today, 1);
  while (weekdayIndex(d) >= 5) d = addDays(d, 1);
  return d;
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="row" style={{ gap: 6, fontSize: 13 }}><span className="muted">{label}</span>{children}</label>;
}

/** v4 `whatifDrawer`: one hypothetical change, previewed by the forecast engine. Nothing is saved. */
export function WhatIfDrawer({ closing, onClose }: { closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const { today, timeZone } = useWorkspaceNow();
  const days = Array.from({ length: HORIZON_DAYS }, (_, i) => addDays(today, i + 1));
  const [kind, setKind] = useState<WhatIfKind>("dayOff");
  const [addMinutes, setAddMinutes] = useState(60);
  const [day, setDay] = useState(() => nextWorkday(today));
  const [hours, setHours] = useState<readonly [number, number]>([540, 780]);
  const [promiseId, setPromiseId] = useState("");
  const [moveTo, setMoveTo] = useState("");
  const [workId, setWorkId] = useState("");
  const promises = useOpenPromises(kind === "moveDate").data ?? [];
  const work = [...(useActiveWork().data?.values() ?? [])].filter((w) => !w.done && w.estimate > 0);
  const promise = promises.find((p) => p.id === promiseId) ?? promises[0];
  const task = work.find((w) => w.id === workId) ?? work[0];
  const timeOff = useChangeTimeOff();

  const change: WhatIfChange | null =
    kind === "add" ? { kind, minutes: addMinutes }
    : kind === "dayOff" ? { kind, date: day }
    : kind === "hours" ? { kind, date: day, start: hours[0], end: hours[1] }
    : kind === "moveDate" ? (promise ? { kind, promiseId: promise.id, date: moveTo || addDays(promise.due || today, 7) } : null)
    : task ? { kind, workItemId: task.id, minutes: Math.max(5, Math.round(task.estimate / 2 / 5) * 5) } : null;
  const answer = useWhatIf(change, today, timeZone);

  const heading = !change ? "" :
    change.kind === "add" ? t(copy.heads.add, { d: dur(change.minutes) })
    : change.kind === "dayOff" ? t(copy.heads.dayOff, { day: dayShort(change.date) })
    : change.kind === "hours" ? t(copy.heads.hours, { day: dayShort(change.date), from: hm(change.start), to: hm(change.end) })
    : change.kind === "moveDate" ? t(copy.heads.moveDate, { title: promise?.title ?? "", date: monthDay(change.date) })
    : t(copy.heads.cut, { title: task?.title ?? "", d: dur(change.minutes) });

  const daySelect = <select className="field" aria-label={t(copy.day)} value={day} onChange={(e) => setDay(e.target.value)}>{days.map((d) => <option key={d} value={d}>{dayShort(d)}</option>)}</select>;
  const params: Record<WhatIfKind, ReactNode> = {
    add: <Field label={t(copy.length)}><select className="field" value={addMinutes} onChange={(e) => setAddMinutes(Number(e.target.value))}>{ADD_LENGTHS.map((m) => <option key={m} value={m}>{dur(m)}</option>)}</select></Field>,
    dayOff: <Field label={t(copy.day)}>{daySelect}</Field>,
    hours: <>
      <Field label={t(copy.day)}>{daySelect}</Field>
      <Field label={t(copy.from)}><TimeSelect value={hours[0]} label={t(copy.from)} onChange={(m) => setHours([m, Math.max(m + 15, hours[1])])} /></Field>
      <Field label={t(copy.to)}><TimeSelect value={hours[1]} label={t(copy.to)} onChange={(m) => setHours([Math.min(hours[0], m - 15), m])} /></Field>
    </>,
    moveDate: promises.length ? <>
      <Field label={t(copy.promise)}><select className="field" value={promise?.id} onChange={(e) => { setPromiseId(e.target.value); setMoveTo(""); }}>{promises.map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}</select></Field>
      <Field label={t(copy.date)}><input className="field" type="date" value={change?.kind === "moveDate" ? change.date : ""} onChange={(e) => setMoveTo(e.target.value)} /></Field>
    </> : <span className="faint" style={{ fontSize: 13 }}>{t(copy.nothingToPick)}</span>,
    cut: work.length
      ? <Field label={t(copy.work)}><select className="field" value={task?.id} onChange={(e) => setWorkId(e.target.value)}>{work.map((w) => <option key={w.id} value={w.id}>{w.title}</option>)}</select></Field>
      : <span className="faint" style={{ fontSize: 13 }}>{t(copy.nothingToPick)}</span>,
  };

  const takeOff = () => timeOff.mutate({ add: { date: day, start: 0, end: 24 * 60, kind: "protected", reason: "" } }, {
    onSuccess: () => { toast(t(copy.tookOff, { day: dayLong(day) })); onClose(); },
    onError: (error) => toast(t(copy.failed, { message: reasonOf(error) })),
  });

  return (
    <Drawer closing={closing} onClose={onClose} label={t(copy.kicker)}>
      <div className="kicker">{t(copy.kicker)}</div>
      <div className="dt">{t(copy.title)}</div>
      <div className="muted" style={{ fontSize: 13.5 }}>{t(copy.intro)}</div>
      <div className="choice" style={{ marginTop: 12 }}>
        {WHAT_IF_KINDS.map((k) => <button type="button" key={k} className={kind === k ? "on" : ""} onClick={() => setKind(k)}>{t(copy.choices[k])}</button>)}
      </div>
      <div className="row" style={{ marginTop: 12, gap: 10, flexWrap: "wrap" }}>{params[kind]}</div>
      {change ? (
        <div className="card" style={{ padding: "14px 16px", marginTop: 14 }}>
          <div className="label">{heading}</div>
          <div style={{ marginTop: 8, fontSize: 14, lineHeight: 1.7 }}>
            {answer.isError ? t(copy.failed, { message: reasonOf(answer.error) }) : !answer.data ? t(copy.working) : (
              <>
                {answer.data.overall && answer.data.overall.from !== answer.data.overall.to
                  ? <div>• <Trans i18nKey={copy.overall} values={{ from: monthDay(answer.data.overall.from), to: monthDay(answer.data.overall.to) }} components={{ b: <b /> }} /></div>
                  : null}
                {answer.data.lines.map((l, i) => <div key={i}>• <Line line={l} /></div>)}
                {!answer.data.lines.length && (!answer.data.overall || answer.data.overall.from === answer.data.overall.to) ? <div>• {t(copy.noChange)}</div> : null}
              </>
            )}
          </div>
          <div className="row" style={{ marginTop: 12, gap: 8 }}>
            {kind === "dayOff" ? <button type="button" className="btn primary sm" disabled={timeOff.isPending} onClick={takeOff}>{t(copy.applyDayOff)}</button> : null}
            {kind === "hours" ? <button type="button" className="btn primary sm" onClick={() => { onClose(); void navigate("/settings/hours"); }}>{t(copy.openHours)}</button> : null}
            <button type="button" className="btn sm" onClick={onClose}>{t(copy.discard)}</button>
          </div>
        </div>
      ) : null}
    </Drawer>
  );
}


function Line({ line }: { line: WhatIfLine }) {
  const { t } = useTranslation();
  // Titles are the owner's text: they render as text, never as markup.
  if (line.kind === "finish") return <>{line.title}: <Trans i18nKey={copy.finish} values={{ from: monthDay(line.from), to: monthDay(line.to) }} components={{ b: <b /> }} /></>;
  if (line.kind === "unplaced") return <>{line.title}: <Trans i18nKey={copy.unplaced} values={{ d: dur(line.minutes) }} components={{ b: <b style={{ color: "var(--warning)" }} /> }} /></>;
  return <>{line.title}: {t(copy.same)}</>;
}
