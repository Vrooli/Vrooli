import { useMemo, useState, type CSSProperties } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useGoalsOverview } from "../../data/goals";
import { MAX_PRIORITIES, useCapacityDays, useWeekReview, useWeeklyPriorities, type Priority, type TimePart, type WeekGoal } from "../../data/review";
import { reasonOf } from "../../data/rpcErrors";
import { useWorkspaceNow } from "../../data/today";
import { useActiveWork } from "../../data/work";
import { dayName, dur, weekdayLong } from "../../model/format";
import { nextWeekOf, weekStory } from "../../model/review";
import { addDays, weekStart } from "../../model/time";
import { useToast } from "../../state/toast";
import { Rich } from "../../overlays/Rich";
import { Icon } from "../../ui/Icon";
import { LoadError, PageLoading } from "../../ui/states";
import { useLateness } from "../goals/words";
import { Donut, WeekChart, type LabelledPart } from "./charts";
import { useKindLabel } from "./kinds";

const copy = strings.observatory.review.week;
const stagger = (i: number, extra: CSSProperties = {}): CSSProperties => ({ ["--i" as string]: i, ...extra });
const HATCH_PLANNED = "repeating-linear-gradient(45deg,var(--muted) 0 1px,transparent 1px 4px)";
const HATCH_OVER = "repeating-linear-gradient(45deg,var(--warning) 0 2px,transparent 2px 4px)";

/** "This week": planned against done, where the time went, goals, and next week (v4 Review "week"). */
export function WeekView() {
  const { t } = useTranslation();
  const { today } = useWorkspaceNow();
  const week = useWeekReview(weekStart(today));
  const kindLabel = useKindLabel();
  if (week.isPending) return <PageLoading />;
  if (week.isError) return <LoadError error={week.error} onRetry={() => void week.refetch()} />;
  const w = week.data;
  const parts: LabelledPart[] = w.parts.map((p: TimePart) => ({
    ...p, label: p.type === "goal" ? p.title : p.type === "kind" ? kindLabel(p.kind) : t(copy.notLinked),
  }));
  return (
    <>
      <div className="row" style={{ gap: 16, flexWrap: "wrap", marginTop: 14, alignItems: "stretch" }}>
        <div className="glass rise" style={stagger(1, { padding: "18px 20px", flex: 2, minWidth: 330 })}>
          <div className="row" style={{ flexWrap: "wrap" }}>
            <span className="label">{t(copy.plannedVsDone)}</span>
            <span className="spacer" />
            <span className="fitlegend" style={{ margin: 0 }}>
              <span><i style={{ background: HATCH_PLANNED, border: "1px solid var(--border)" }} />{t(copy.legendPlanned)}</span>
              <span><i style={{ background: "var(--primary)" }} />{t(copy.legendDone)}</span>
              <span><i style={{ background: HATCH_OVER }} />{t(copy.legendOver)}</span>
            </span>
          </div>
          <div className="statrow" style={{ marginTop: 12 }}>
            <div className="stat"><div className="v">{w.planDonePct}<small>%</small></div><div className="k">{t(copy.ofPlanDone)}</div></div>
            <div className="stat"><div className="v">{dur(w.averageMinutes)}</div><div className="k">{t(copy.aDay)}</div></div>
            <div className="stat"><div className="v" style={w.overDays ? { color: "var(--warning)" } : undefined}>{w.overDays}</div><div className="k">{t(w.overDays === 1 ? copy.dayOver : copy.daysOver)}</div></div>
          </div>
          <WeekChart days={w.days} average={w.days.length ? w.averageMinutes : null} />
          <div style={{ marginTop: 6, fontSize: 14 }}><Story days={w.days} /></div>
        </div>
        <div className="glass rise" style={stagger(2, { padding: "18px 20px", flex: 1, minWidth: 280 })}>
          <div className="label">{t(copy.whereTime)}</div>
          <div style={{ marginTop: 14 }}>{parts.length ? <Donut parts={parts} /> : <div className="faint">{t(copy.noTime)}</div>}</div>
          <div className="hr" />
          <div className="label">{t(copy.goalsThisWeek)}</div>
          {w.goals.map((g) => <GoalLine key={g.id} goal={g} />)}
          {!w.goals.length ? <div className="faint" style={{ marginTop: 10 }}>{t(copy.noGoals)}</div> : null}
        </div>
      </div>
      <NextWeek />
    </>
  );
}

/** "Tuesday ran 50 min over; Wednesday came in short. Hover a day for the breakdown." */
function Story({ days }: { days: Parameters<typeof weekStory>[0] }) {
  const { t } = useTranslation();
  const s = weekStory(days);
  const parts = [
    ...s.over.map((o) => t(copy.ranOver, { day: weekdayLong(o.date), d: dur(o.minutes) })),
    ...s.short.map((d) => t(copy.cameShort, { day: weekdayLong(d) })),
  ];
  return <>{parts.length ? t(copy.story, { parts: parts.join(t(copy.storyJoin)) }) : t(copy.storyCalm)}</>;
}

function GoalLine({ goal: g }: { goal: WeekGoal }) {
  const { t } = useTranslation();
  const lateness = useLateness();
  const state = g.state === "at_risk"
    ? <span style={{ color: "var(--warning)" }}>{t(copy.slipped, { late: lateness(-g.daysEarly) })}</span>
    : t(g.state === "on_track" ? copy.onTrack : g.state === "no_target" ? copy.noTarget : copy.unknown);
  return (
    <div className="row" style={{ marginTop: 10, gap: 10 }}>
      <span style={{ width: 8, height: 8, borderRadius: "50%", background: g.color }} />
      <div style={{ flex: 1 }}>
        <b style={{ fontWeight: 600 }}>{g.title}</b>
        <div className="muted" style={{ fontSize: 12.5 }}>{t(copy.spent, { d: dur(g.minutes) })} · {state}</div>
      </div>
    </div>
  );
}

/** Next week's capacity in one sentence, its top three, and a way into the calendar. */
function NextWeek() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { today } = useWorkspaceNow();
  const monday = addDays(weekStart(today), 7);
  const capacity = useCapacityDays(monday, addDays(monday, 6));
  const priorities = useWeeklyPriorities(monday);
  const [choosing, setChoosing] = useState(false);
  const n = useMemo(() => (capacity.data ? nextWeekOf(capacity.data) : null), [capacity.data]);
  const span = !n?.first || !n.last ? "" : n.first === n.last ? dayName(n.first) : n.contiguous
    ? t(copy.span, { from: dayName(n.first), to: dayName(n.last) })
    : n.days.map(dayName).join(", ");
  return (
    <div className="glass rise" style={stagger(3, { padding: "18px 20px", marginTop: 16 })}>
      <div className="label">{t(copy.nextWeek)}</div>
      <div style={{ marginTop: 8, fontSize: 15 }}>
        {capacity.isError ? <LoadError error={capacity.error} onRetry={() => void capacity.refetch()} />
          : !n ? t(strings.observatory.common.loading)
            : !n.first ? t(copy.noHours)
              : <Rich k={copy.capacity} values={{ span, hours: dur(n.hours), busy: dur(n.busy), buffer: dur(n.buffer), toPlan: dur(n.toPlan), planned: dur(n.planned) }} />}
      </div>
      {priorities.data?.items.length ? (
        <div className="row" style={{ marginTop: 10, gap: 6, flexWrap: "wrap" }}>
          <span className="faint" style={{ fontSize: 12.5 }}>{t(copy.topThree)}</span>
          {priorities.data.items.map((p) => <span key={`${p.kind}:${p.id}`} className="chip pri">{p.title}</span>)}
        </div>
      ) : null}
      <div className="row" style={{ marginTop: 12, gap: 8 }}>
        <button type="button" className="btn primary" aria-expanded={choosing} onClick={() => setChoosing((v) => !v)}>{t(copy.chooseTop)}</button>
        <button type="button" className="btn" onClick={() => void navigate(`/calendar?day=${monday}`)}>{t(copy.openNext)}</button>
      </div>
      {choosing && priorities.data ? (
        <TopThreePicker
          current={priorities.data.items}
          onCancel={() => setChoosing(false)}
          onSave={(items) => priorities.save(items, priorities.data.revision).then(() => setChoosing(false))}
        />
      ) : null}
    </div>
  );
}

/** Pick at most three goals or pieces of work for next week (D6). */
function TopThreePicker({ current, onSave, onCancel }: { current: readonly Priority[]; onSave: (items: Priority[]) => Promise<void>; onCancel: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const goals = useGoalsOverview();
  const work = useActiveWork();
  const [picked, setPicked] = useState<Priority[]>([...current]);
  const [busy, setBusy] = useState(false);
  const candidates: Priority[] = [
    ...(goals.data?.active ?? []).map((g): Priority => ({ kind: "goal", id: g.id, title: g.title })),
    ...[...(work.data?.values() ?? [])].filter((w) => !w.done && w.triage === "planned").map((w): Priority => ({ kind: "work", id: w.id, title: w.title })),
  ];
  const isOn = (c: Priority) => picked.some((p) => p.kind === c.kind && p.id === c.id);
  const toggle = (c: Priority) => setPicked((list) => (isOn(c) ? list.filter((p) => !(p.kind === c.kind && p.id === c.id)) : list.length < MAX_PRIORITIES ? [...list, c] : list));
  const save = () => {
    setBusy(true);
    onSave(picked)
      .then(() => toast(t(copy.topSaved), { ms: 2600 }))
      .catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) })))
      .finally(() => setBusy(false));
  };
  return (
    <div style={{ marginTop: 14 }}>
      <div className="faint" style={{ fontSize: 12.5 }}>{t(copy.pickHint, { n: picked.length, max: MAX_PRIORITIES })}</div>
      <div className="choice" style={{ marginTop: 8, flexWrap: "wrap" }}>
        {candidates.map((c) => {
          const on = isOn(c);
          return (
            <button type="button" key={`${c.kind}:${c.id}`} className={on ? "on" : ""} aria-pressed={on} disabled={!on && picked.length >= MAX_PRIORITIES} onClick={() => toggle(c)}>
              {c.kind === "goal" ? <><Icon name="goals" size={11} /> {c.title}</> : c.title}
            </button>
          );
        })}
      </div>
      <div className="row" style={{ marginTop: 10, gap: 8 }}>
        <span className="spacer" />
        <button type="button" className="btn ghost sm" onClick={onCancel}>{t(copy.cancel)}</button>
        <button type="button" className="btn primary sm" disabled={busy} onClick={save}>{t(copy.saveTop)}</button>
      </div>
    </div>
  );
}
