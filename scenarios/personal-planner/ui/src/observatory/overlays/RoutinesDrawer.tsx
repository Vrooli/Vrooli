import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { useRoutineCommands, useRoutines, type RoutineEdit, type RoutineRow } from "../data/calendar";
import { reasonOf } from "../data/rpcErrors";
import { useSourceRefs } from "../data/sources";
import { OWN_SOURCES } from "../model/calendar";
import { dur } from "../model/format";
import { addDays, hm, toDate } from "../model/time";
import { useOverlays } from "../state/overlays";
import { useToast } from "../state/toast";
import { MiniSeg } from "../ui/bits";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";
import { LoadError, PageLoading } from "../ui/states";
import { TimeSelect } from "../pages/settings/TimeSelect";

const copy = strings.observatory.calendar.routines;
const A_MONDAY = "2024-01-01";
const WEEK = [0, 1, 2, 3, 4, 5, 6] as const;
const LENGTHS = [5, 10, 15, 20, 25, 30, 35, 40, 45, 50, 60, 70, 75, 90, 105, 120, 150, 180, 240];
const weekday = (d: number, width: "short" | "narrow") => formatDate(toDate(addDays(A_MONDAY, d)), { weekday: width });

/** "Mon, Wed, Fri · 07:00 · 35 min" — every day reads as one word. */
function useSummary() {
  const { t } = useTranslation();
  return (r: RoutineRow) => [
    r.weekdays.length === 7 ? t(copy.everyDay) : r.weekdays.map((d) => weekday(d, "short")).join(", "),
    hm(r.start),
    dur(r.minutes),
  ].join(" · ");
}

/** v4 `routinesDrawer`: each routine as a card; a card opens to edit or delete it. */
export function RoutinesDrawer({ closing, onClose }: { closing: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  const routines = useRoutines();
  const { openPalette } = useOverlays();
  const [open, setOpen] = useState<string | null>(null);
  const summary = useSummary();
  const color = useSourceRefs()(OWN_SOURCES.routines)?.color ?? "var(--src-routine)";
  return (
    <Drawer closing={closing} onClose={onClose} label={t(copy.kicker)}>
      <div className="kicker">{t(copy.kicker)}</div>
      <div className="dt">{t(copy.title)}</div>
      {routines.isPending ? <PageLoading /> : null}
      {routines.isError ? <LoadError error={routines.error} onRetry={() => void routines.refetch()} /> : null}
      {routines.data && !routines.data.length ? <p className="muted" style={{ fontSize: 13.5 }}>{t(copy.empty)}</p> : null}
      {routines.data?.map((r) => (
        <div key={r.id} className="card" style={{ padding: "12px 14px", marginTop: 10, boxShadow: `inset 3px 0 0 ${color},var(--shadow)` }}>
          <div role="button" tabIndex={0} style={{ cursor: "pointer" }} aria-expanded={open === r.id}
            onClick={() => setOpen(open === r.id ? null : r.id)} onKeyDown={(e) => { if (e.key === "Enter") setOpen(open === r.id ? null : r.id); }}>
            <b style={{ fontWeight: 600 }}>{r.title}</b>
            <div className="muted" style={{ fontSize: 13 }}>{summary(r)}</div>
            <span className="chip" style={{ marginTop: 6 }}>{r.kind === "fixed" ? t(copy.fixed) : t(copy.flexibleTimes, { n: r.perWeek })}</span>
          </div>
          {open === r.id ? <RoutineEditor routine={r} onDone={() => setOpen(null)} /> : null}
        </div>
      ))}
      <button type="button" className="btn sm" style={{ marginTop: 12 }} onClick={() => openPalette()}><Icon name="plus" size={13} />{t(copy.new)}</button>
    </Drawer>
  );
}

function RoutineEditor({ routine, onDone }: { routine: RoutineRow; onDone: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { update, remove } = useRoutineCommands();
  const [edit, setEdit] = useState<RoutineEdit>({ title: routine.title, kind: routine.kind, weekdays: routine.weekdays, start: routine.start, minutes: routine.minutes });
  const failed = (error: unknown) => toast(t(copy.failed, { message: reasonOf(error) }));
  const lengths = LENGTHS.includes(edit.minutes) ? LENGTHS : [...LENGTHS, edit.minutes].sort((a, b) => a - b);
  const busy = update.isPending || remove.isPending;
  const valid = edit.title.trim() !== "" && edit.weekdays.length > 0;
  return (
    <div style={{ marginTop: 10 }}>
      <div className="field-row"><span>{t(copy.name)}</span><input className="field" value={edit.title} maxLength={200} onChange={(e) => setEdit({ ...edit, title: e.target.value })} /></div>
      <div className="field-row"><span>{t(copy.days)}</span>
        <div className="choice" role="group" aria-label={t(copy.days)}>
          {WEEK.map((d) => {
            const on = edit.weekdays.includes(d);
            return <button type="button" key={d} className={on ? "on" : ""} aria-pressed={on} style={{ height: 28, padding: "0 9px" }}
              onClick={() => setEdit({ ...edit, weekdays: on ? edit.weekdays.filter((x) => x !== d) : [...edit.weekdays, d] })}>{weekday(d, "narrow")}</button>;
          })}
        </div>
      </div>
      <div className="field-row"><span>{t(copy.at)}</span>
        <div className="row" style={{ gap: 8 }}>
          <TimeSelect value={edit.start} label={t(copy.at)} onChange={(start) => setEdit({ ...edit, start })} />
          <select className="field" aria-label={t(copy.length)} value={edit.minutes} onChange={(e) => setEdit({ ...edit, minutes: Number(e.target.value) })}>
            {lengths.map((m) => <option key={m} value={m}>{dur(m)}</option>)}
          </select>
        </div>
      </div>
      <div className="field-row"><span>{t(copy.kind)}</span>
        <MiniSeg label={t(copy.kind)} value={edit.kind} onChange={(kind) => setEdit({ ...edit, kind })} options={[["fixed", t(copy.fixed)], ["flexible", t(copy.flexible)]]} />
      </div>
      <div className="row" style={{ gap: 8, marginTop: 10 }}>
        <button type="button" className="btn primary sm" disabled={busy || !valid}
          onClick={() => update.mutate({ routine, edit: { ...edit, title: edit.title.trim() } }, { onSuccess: () => { toast(t(copy.saved, { title: edit.title.trim() })); onDone(); }, onError: failed })}>
          {t(copy.save)}
        </button>
        <span className="spacer" />
        <button type="button" className="btn ghost sm" disabled={busy}
          // A promise, not a per-call callback: the deleted row unmounts this editor before the reply's callbacks run.
          onClick={() => void remove.mutateAsync(routine).then((undo) => toast(t(copy.deleted, { title: routine.title }), { undo: undo && (() => void undo().catch(failed)) }), failed)}>
          <Icon name="trash" size={13} />{t(copy.delete)}
        </button>
      </div>
    </div>
  );
}
