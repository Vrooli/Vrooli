import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useCaptureGoals } from "../data/capture";
import { useDraftGuard } from "../data/liveChanges";
import { useFocusClock, useFocusSession } from "../data/focus";
import { useTodayView } from "../data/today";
import {
  PLANNER_TASKS_SOURCE, useActiveWork, useEstimatePadding, usePromiseLinks, useWorkDetail, useWorkHistory, useWorkRules,
  WORK_KINDS, type HistoryLine, type WorkRecord, type WorkRef, type WorkRules, type WorkStep,
} from "../data/work";
import { useSourceRefs } from "../data/sources";
import { ESTIMATE_RANGE, estimateTick } from "../model/estimate";
import { clockFace } from "../model/focus";
import { dayShort, dur, monthDay } from "../model/format";
import type { WorkKind } from "../model/items";
import { clock, hm } from "../model/time";
import { useOverlays } from "../state/overlays";
import { Chk, MiniSeg, Ring, SourceChip, Switch } from "../ui/bits";
import { Drawer } from "../ui/Drawer";
import { Icon } from "../ui/Icon";
import { Morph } from "../ui/Morph";
import { Slider } from "../ui/Slider";
import { useWorkActions } from "./workActions";

const copy = strings.observatory.task;
/** Estimate slider (v4): 5 min to 4 h in 5-minute steps, notches at the usual lengths. */
/** Minimum-session choices for the task's rules. */
const MINIMUMS = [0, 15, 30, 60] as const;
const STEP_HOLD_MS = 700;

const refOf = (r: WorkRecord): WorkRef => ({ id: r.id, title: r.title, revision: r.revision, estimate: r.estimate });

/** The task drawer: everything about one piece of work, editable in place. Opened from every page. */
export function TaskDrawer({ id, closing }: { id: string; closing: boolean }) {
  const { t } = useTranslation();
  const { closeDrawer } = useOverlays();
  const detail = useWorkDetail(id);
  const record = detail.data?.record;
  return (
    <Drawer label={t(copy.label)} closing={closing} onClose={closeDrawer} head={record ? <Head record={record} /> : null}>
      {record ? <Body record={record} steps={detail.data?.steps ?? []} /> : detail.isError ? <p className="muted">{t(copy.missing)}</p> : null}
    </Drawer>
  );
}

function useSource(record: WorkRecord) {
  const { t } = useTranslation();
  const sourceRef = useSourceRefs();
  const id = record.sourceId;
  const ref = sourceRef(id);
  return { id, name: ref?.name ?? (id === PLANNER_TASKS_SOURCE ? t(strings.observatory.settings.calendars.tasks) : record.sourceLabel), color: ref?.color ?? "var(--src-tasks)" };
}

function Head({ record }: { record: WorkRecord }) {
  const { t } = useTranslation();
  const source = useSource(record);
  return (
    <>
      <SourceChip color={source.color} label={source.name} />
      {record.done ? <span className="chip ok">{t(copy.done)}</span> : null}
    </>
  );
}

function Body({ record, steps }: { record: WorkRecord; steps: WorkStep[] }) {
  const { t } = useTranslation();
  const actions = useWorkActions();
  const { openDrawer, togglePop, setFocusOpen } = useOverlays();
  const session = useFocusSession();
  const view = useTodayView();
  const goals = useCaptureGoals();
  const { data: promises } = usePromiseLinks();
  const { data: padding } = useEstimatePadding();
  const history = useWorkHistory(record.id);
  const ref = refOf(record);
  const locked = record.readOnly;
  const mine = view.placements.filter((p) => p.workItemId === record.id && !p.missed).sort((a, b) => a.date.localeCompare(b.date) || (a.start ?? 0) - (b.start ?? 0));
  const next = mine.find((p) => p.date >= view.today) ?? mine[mine.length - 1];
  const slipped = view.groups.slipped.some((e) => e.row.id === record.id);
  const source = useSource(record);
  const goal = goals.find((g) => g.id === record.goalId);
  const promise = promises?.get(record.id);
  const [estimate, setEstimate] = useState(record.estimate);
  const [titleDirty, setTitleDirty] = useState(false);
  const [notes, setNotes] = useState(record.notes);
  const [notesDirty, setNotesDirty] = useState(false);
  const titleRef = useRef<HTMLDivElement>(null);
  const estimateDirty = estimate !== record.estimate;
  useDraftGuard(titleDirty || notesDirty || estimateDirty);
  useEffect(() => { if (!estimateDirty) setEstimate(record.estimate); }, [record.estimate, estimateDirty]);
  useEffect(() => { if (!notesDirty) setNotes(record.notes); }, [record.notes, notesDirty]);
  useLayoutEffect(() => {
    const el = titleRef.current;
    if (el && !titleDirty && el.textContent !== record.title) el.textContent = record.title;
  }, [record.title, titleDirty]);
  const multiplier = record.kind ? padding?.get(record.kind) : undefined;
  const fail = actions.failed;

  const save = (patch: Parameters<typeof actions.commands.update>[1]) => {
    const done = actions.commands.update(ref, patch);
    done.catch(fail);
    return done;
  };
  const when = next
    ? `${next.date === view.today ? t(copy.today) : dayShort(next.date)} · ${next.start !== undefined ? `${hm(next.start)}–${hm(next.start + next.minutes)}` : t(copy.anyTime)}`
    : t(copy.notScheduled);
  const isFocus = session.focus?.workItemId === record.id;

  return (
    <>
      <div
        ref={titleRef}
        className="dt"
        contentEditable={!locked}
        tabIndex={0}
        suppressContentEditableWarning
        spellCheck={false}
        role="textbox"
        aria-label={t(copy.title)}
        onInput={(e) => setTitleDirty(e.currentTarget.textContent !== record.title)}
        onKeyDown={(e: KeyboardEvent<HTMLDivElement>) => { if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); } }}
        onBlur={(e) => {
          const title = e.currentTarget.textContent.trim();
          if (title && title !== record.title) {
            setTitleDirty(true);
            void save({ title }).then(() => setTitleDirty(false), () => undefined);
          } else {
            e.currentTarget.textContent = record.title;
            setTitleDirty(false);
          }
        }}
      />
      {locked ? <div className="faint" style={{ fontSize: 12.5 }}>{t(copy.readOnly, { name: source.name })}</div> : null}
      {isFocus ? <FocusBox /> : (
        <div className="dacts">
          <button type="button" className="btn primary" onClick={() => void session.start({ id: record.id, title: record.title }).then((ok) => ok && setFocusOpen(true))}>
            <Icon name="play" size={14} />{t(copy.startFocus)}
          </button>
          <button type="button" className="btn" onClick={() => openDrawer({ kind: "place", id: record.id })}><Icon name="sched" size={15} />{t(copy.schedule)}</button>
          <button type="button" className="btn" disabled={locked} onClick={() => void (record.done ? actions.reopen(ref) : actions.complete(ref))}>
            <Icon name="check" size={14} />{t(record.done ? copy.notDone : copy.markDone)}
          </button>
          <button type="button" className="iconbtn" data-pop-anchor aria-label={t(copy.notNow)} onClick={(e) => togglePop(`snooze:${record.id}`, e.currentTarget)}><Icon name="later" /></button>
        </div>
      )}
      <div className="field-row">
        <span>{t(copy.when)}</span>
        <button type="button" className="fbtn" onClick={() => openDrawer({ kind: "place", id: record.id })}>
          <Icon name="cal" size={14} />{when}{slipped ? <> <span className="chip warn">{t(copy.slipped)}</span></> : null}
        </button>
      </div>
      <div className="field-row" style={{ alignItems: "start" }}>
        <span style={{ paddingTop: 6 }}>{t(copy.estimate)}</span>
        <div>
          <div className="row">
            <Morph text={dur(estimate)} style={{ fontFamily: "var(--serif)", fontWeight: 400, fontSize: 21 }} />
            <span className="spacer" />
            <span className="faint" style={{ fontSize: 12 }}>{record.kind ? t(copy.kinds[record.kind]) : ""}</span>
          </div>
          <Slider
            spec={{ ...ESTIMATE_RANGE, format: dur, label: t(copy.estimate), tickLabel: estimateTick }}
            value={estimate}
            onChange={setEstimate}
            onCommit={(v) => { if (!locked && v !== record.estimate) actions.commands.setEstimate(ref, v).catch(fail); }}
          />
          {record.kind && multiplier ? (
            <div className="faint" style={{ fontSize: 12, marginTop: 2 }}>
              {t(copy.kindHint, { kind: t(copy.kinds[record.kind]), x: multiplier.toFixed(1), d: dur(Math.round((estimate * multiplier) / 5) * 5) })}
            </div>
          ) : null}
        </div>
      </div>
      <div className="field-row">
        <span>{t(copy.kind)}</span>
        <MiniSeg<WorkKind | "">
          label={t(copy.kind)}
          value={record.kind ?? ""}
          options={WORK_KINDS.map((k) => [k, t(copy.kinds[k])] as const)}
          onChange={(k) => { if (k && !locked) void save({ kind: k }); }}
        />
      </div>
      <div className="field-row">
        <span>{t(copy.goal)}</span>
        <button type="button" className="fbtn" data-pop-anchor disabled={locked} onClick={(e) => togglePop(`goalpick:${record.id}`, e.currentTarget)}>
          <Icon name="goals" size={14} />{goal ? goal.title : <span className="faint">{t(copy.addGoal)}</span>}
        </button>
      </div>
      {promise ? (
        <div className="field-row"><span>{t(copy.promise)}</span><span>{promise.title} {promise.due ? <span className="faint">{t(copy.promiseDue, { date: monthDay(promise.due) })}</span> : null}</span></div>
      ) : null}
      {source.id !== PLANNER_TASKS_SOURCE ? (
        <div className="field-row">
          <span>{t(copy.from)}</span>
          <span>
            {source.name}
            {next?.link ? <a className="link" style={{ marginInlineStart: 6 }} href={next.link} target="_blank" rel="noopener noreferrer">{t(copy.open)} <Icon name="arrowr" size={11} /></a> : null}
          </span>
        </div>
      ) : null}
      <Steps record={record} steps={steps} />
      <div className="sect-h"><span className="label">{t(copy.notes)}</span></div>
      <textarea
        className="notes-in"
        placeholder={t(copy.notesPlaceholder)}
        value={notes}
        readOnly={locked}
        onChange={(e) => { const value = e.target.value; setNotes(value); setNotesDirty(value !== record.notes); }}
        onBlur={(e) => {
          const value = e.currentTarget.value;
          if (value !== record.notes) {
            setNotesDirty(true);
            void save({ notes: value }).then(() => setNotesDirty(false), () => undefined);
          } else {
            setNotesDirty(false);
          }
        }}
      />
      <Rules record={record} />
      <div className="sect-h"><span className="label">{t(copy.history.title)}</span></div>
      <div className="histl">
        {(history.data ?? []).length ? (history.data ?? []).map((h, i) => <div key={i}><HistoryText h={h} /></div>) : <div>{t(copy.history.none)}</div>}
      </div>
    </>
  );
}

/** The session in progress for this task, with its controls. */
function FocusBox() {
  const { t } = useTranslation();
  const session = useFocusSession();
  const { focus } = session;
  const figures = useFocusClock(focus);
  const { setFocusOpen } = useOverlays();
  if (!focus || !figures) return null;
  const face = clockFace(figures, focus.countsDown);
  const running = focus.snapshot.working;
  return (
    <div className="focusbox">
      <div className="ringw">
        <Ring progress={figures.progress} size={76}>
          <span className={`lclock${face.over ? " over" : ""}`} style={{ fontSize: 16 }}>{face.plus ? "+" : ""}{clock(face.seconds)}</span>
        </Ring>
      </div>
      <div>
        <div className="kicker">{t(copy.minutesOf, { state: t(running ? copy.focusing : copy.paused), m: Math.round(figures.elapsed / 60), t: focus.targetMinutes ?? 0 })}</div>
        <div className="row" style={{ gap: 8, marginTop: 10, flexWrap: "wrap" }}>
          <button type="button" className="btn primary sm" onClick={() => void session.toggle()}><Icon name={running ? "pause" : "play"} size={13} />{t(running ? copy.pause : copy.resume)}</button>
          <button type="button" className="btn sm" onClick={() => setFocusOpen(true)}><Icon name="expand" size={13} />{t(copy.focusView)}</button>
          <button type="button" className="btn sm" onClick={() => void session.finish()}><Icon name="check" size={13} />{t(copy.markDone)}</button>
        </div>
      </div>
    </div>
  );
}

/** Steps: check off with the burst, add with Enter. */
function Steps({ record, steps }: { record: WorkRecord; steps: WorkStep[] }) {
  const { t } = useTranslation();
  const actions = useWorkActions();
  const [pending, setPending] = useState<Record<string, boolean>>({});
  const [draft, setDraft] = useState("");
  useDraftGuard(draft.trim().length > 0);
  const shown = steps.map((s) => ({ ...s, done: pending[s.id] ?? s.done }));
  const toggle = (s: WorkStep) => {
    const done = !(pending[s.id] ?? s.done);
    setPending((p) => ({ ...p, [s.id]: done }));
    actions.commands.setStepDone(record.id, s.id, done)
      .catch(actions.failed)
      .finally(() => window.setTimeout(() => setPending(({ [s.id]: _, ...rest }) => rest), STEP_HOLD_MS));
  };
  const add = () => {
    const title = draft.trim();
    if (!title) return;
    setDraft("");
    actions.commands.setSteps(refOf(record), [...steps, { id: "", title, done: false }]).catch(actions.failed);
  };
  return (
    <>
      <div className="sect-h">
        <span className="label">{t(copy.steps)}</span><span className="spacer" />
        <span className="faint" style={{ fontSize: 12 }}>{shown.filter((s) => s.done).length}/{shown.length}</span>
      </div>
      <div className="steps2">
        {shown.map((s) => (
          <div key={s.id} className={`item${s.done ? " is-done" : ""}`}>
            <Chk label={t(copy.stepDone)} popping={pending[s.id] === true} onToggle={() => toggle(s)} />
            <div className="tt"><span className="ti"><span className="strike">{s.title}</span></span></div>
          </div>
        ))}
        {record.readOnly ? null : (
          <div className="item add-step">
            <span className="plus"><Icon name="plus" size={14} /></span>
            <input
              className="step-in"
              placeholder={t(copy.addStep)}
              aria-label={t(copy.addStep)}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter") add(); }}
            />
          </div>
        )}
      </div>
    </>
  );
}

/** Rules for this task: what it must follow and how its sessions are cut (old Plan form). */
function Rules({ record }: { record: WorkRecord }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const rules = useWorkRules(record.id, open);
  const active = useActiveWork();
  const actions = useWorkActions();
  const data = rules.data;
  const titleOf = (id: string) => active.data?.get(id)?.title ?? id;
  const others = [...(active.data?.values() ?? [])].filter((w) => w.id !== record.id && !data?.after.some((a) => a.workItemId === w.id));

  const setAfter = (after: WorkRules["after"]) => {
    if (!data) return;
    actions.commands.setPrerequisites(record.id, data.revision, after).catch(actions.failed);
  };
  const policy = data?.policy;
  const setPolicy = (patch: { allowSplit?: boolean; minimumMinutes?: number }) => {
    if (!data) return;
    const next = { allowSplit: policy?.allowSplit ?? false, minimumMinutes: policy?.minimumMinutes ?? 0, preferredMinutes: policy?.preferredMinutes ?? 0, maximumMinutes: policy?.maximumMinutes ?? 0, setupMinutes: policy?.setupMinutes ?? 0, allowShortFinal: policy?.allowShortFinal ?? false, ...patch };
    actions.commands.setSessionPolicy(record.id, data.policyRevision, next).catch(actions.failed);
  };

  return (
    <details className="rules" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary><Icon name="chev" />{t(copy.rules.summary)}</summary>
      {data ? (
        <div style={{ paddingBottom: 8 }}>
          {data.after.length ? data.after.map((a, i) => (
            <div className="field-row" key={i}>
              <span />
              <span>
                {a.workItemId ? t(copy.rules.after, { title: titleOf(a.workItemId) }) : t(copy.rules.wait, { label: a.label ?? "" })}
                {a.lagMinutes ? t(copy.rules.lag, { d: dur(a.lagMinutes) }) : ""}
                {record.readOnly ? null : <button type="button" className="link" style={{ marginInlineStart: 8 }} onClick={() => setAfter(data.after.filter((_, j) => j !== i))}>{t(copy.rules.remove)}</button>}
              </span>
            </div>
          )) : <div className="faint" style={{ fontSize: 13 }}>{t(copy.rules.none)}</div>}
          {record.readOnly ? null : (
            <>
              <select className="field" aria-label={t(copy.rules.addAfter)} value="" onChange={(e) => e.target.value && setAfter([...data.after, { workItemId: e.target.value, lagMinutes: 0, state: "" }])}>
                <option value="">{t(copy.rules.addAfter)}</option>
                {others.map((w) => <option key={w.id} value={w.id}>{w.title}</option>)}
              </select>
              <div className="field-row"><span>{t(copy.rules.split)}</span><Switch on={policy?.allowSplit ?? false} label={t(copy.rules.split)} onChange={(v) => setPolicy({ allowSplit: v })} /></div>
              <div className="field-row">
                <span>{t(copy.rules.minimum)}</span>
                <MiniSeg<string>
                  label={t(copy.rules.minimum)}
                  value={String(policy?.minimumMinutes ?? 0)}
                  options={MINIMUMS.map((m) => [String(m), m ? dur(m) : t(copy.rules.noMinimum)] as const)}
                  onChange={(v) => setPolicy({ minimumMinutes: Number(v) })}
                />
              </div>
            </>
          )}
        </div>
      ) : null}
    </details>
  );
}

function HistoryText({ h }: { h: HistoryLine }) {
  const { t } = useTranslation();
  const date = h.at ? monthDay(h.at) : "";
  const reason = h.reason ? t(copy.history.reason, { reason: h.reason }) : "";
  const day = (d: string) => (d ? monthDay(d) : "");
  const text = (() => {
    switch (h.kind) {
      case "estimate": return t(copy.history.estimate, { from: dur(h.from), to: dur(h.to), date });
      case "snoozed": return t(copy.history.snoozed, { to: day(h.toDate), date });
      case "rescheduled": return t(copy.history.rescheduled, { from: day(h.fromDate), to: day(h.toDate) });
      case "actual": return t(copy.history.actual, { d: dur(h.to), date });
      default: return t(copy.history[h.kind], { date });
    }
  })();
  return <>{text}{reason}</>;
}
