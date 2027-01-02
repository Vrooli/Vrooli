import { useEffect, useMemo, useState, type CSSProperties, type ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useCaptureGoals } from "../../data/capture";
import { useGoalOutlook, useGoalsOverview, useLinkedWork, usePromises, useSetPace, type OutlookMove } from "../../data/goals";
import { reasonOf } from "../../data/rpcErrors";
import { useWorkspaceNow } from "../../data/today";
import { dur, monthDay } from "../../model/format";
import { paceRange, type GoalView } from "../../model/goals";
import { useWorkActions } from "../../overlays/workActions";
import { useOverlays } from "../../state/overlays";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";
import { ItemRow } from "../../ui/ItemRow";
import { Slider, type SliderSpec } from "../../ui/Slider";
import { LoadError, PageLoading } from "../../ui/states";
import { RowActions } from "../today/TodayList";
import { LandLine, LandSentence, LandSub } from "./Landing";
import { PromiseRow } from "./Promises";
import { StatusChip } from "./words";

const copy = strings.observatory.goals;
const detail = copy.detail;
const stagger = (i: number, extra: CSSProperties = {}): CSSProperties => ({ ["--i" as string]: i, ...extra });
const PACE_TICKS = [2, 4, 6, 8, 10, 12] as const;
const PACE_LABELS = [2, 6, 10, 14] as const;

/** `/goals/:goalId`: milestones, linked work, promises, the landing and pace what-if, why it moved. */
export function GoalDetail({ id }: { id: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const overview = useGoalsOverview();
  const back = (
    <button type="button" className="btn ghost sm rise" onClick={() => void navigate("/goals")}><Icon name="chevl" size={14} />{t(copy.title)}</button>
  );
  if (overview.isPending) return <PageLoading />;
  if (overview.isError) return <LoadError error={overview.error} onRetry={() => void overview.refetch()} />;
  const goal = overview.data.active.find((g) => g.id === id);
  if (!goal) return <>{back}<p className="muted" style={{ marginTop: 16 }}>{t(detail.missing)}</p></>;
  return <Detail goal={goal} back={back} />;
}

function Detail({ goal, back }: { goal: GoalView; back: ReactNode }) {
  const { t } = useTranslation();
  const linked = useLinkedWork(goal.id);
  const promises = usePromises();
  const open = linked.items.filter(({ record }) => !record.done).length;
  const mine = (promises.data ?? []).filter((p) => p.goalId === goal.id);
  return (
    <>
      {back}
      <div className="row rise" style={{ marginTop: 8, alignItems: "flex-end", flexWrap: "wrap" }}>
        <div style={{ flex: 1, minWidth: 0 }}>
          <StatusChip outlook={goal.outlook} />
          <h1 className="h-page" style={{ marginTop: 8 }}>{goal.title}</h1>
          <div className="sub">{goal.target ? t(detail.subTarget, { why: goal.why, date: monthDay(goal.target) }) : goal.why}</div>
        </div>
      </div>
      <div className="gd-grid">
        <div>
          <div className="card rise" style={stagger(1, { padding: "18px 20px" })}>
            <div className="label">{t(detail.milestones)}</div>
            <div className="mstl" style={{ marginTop: 14 }}>
              {goal.milestones.map((m) => (
                <div key={m.id} className={`mi${m.state ? ` ${m.state}` : ""}`}>
                  <b style={{ fontWeight: 600 }}>{m.title}</b>{m.due ? <> <span className="faint">· {monthDay(m.due)}</span></> : null}
                  {m.state === "cur" ? <div className="muted" style={{ fontSize: 13 }}>{t(open === 1 ? detail.nextUpOne : detail.nextUp, { n: open })}</div> : null}
                </div>
              ))}
              {!goal.milestones.length ? <div className="faint">{t(copy.none)}</div> : null}
            </div>
          </div>
          <LinkedWork goal={goal} linked={linked} />
          <div className="card rise" style={stagger(3, { padding: "16px 18px", marginTop: 16 })}>
            <div className="label">{t(detail.promises)}</div>
            {mine.map((p) => <PromiseRow key={p.id} promise={p} />)}
            {!mine.length ? <div className="faint" style={{ marginTop: 6 }}>{t(copy.none)}</div> : null}
          </div>
        </div>
        <div>
          <LandCard goal={goal} />
          <WhyItMoved goal={goal} />
        </div>
      </div>
    </>
  );
}

/** A `#word` that the capture parser resolves to this goal, so "Add" files new work under it. */
function useGoalTag(goal: GoalView): string {
  const goals = useCaptureGoals();
  return useMemo(() => {
    const words = goal.title.toLowerCase().split(/\W+/).filter((w) => w.length > 2);
    const word = words.find((w) => goals.find((g) => g.title.toLowerCase().split(/\W+/).some((x) => x.startsWith(w)))?.id === goal.id);
    return word ? `#${word} ` : "";
  }, [goals, goal]);
}

function LinkedWork({ goal, linked }: { goal: GoalView; linked: ReturnType<typeof useLinkedWork> }) {
  const { t } = useTranslation();
  const { openDrawer, openPalette } = useOverlays();
  const actions = useWorkActions();
  const tag = useGoalTag(goal);
  return (
    <div className="card rise" style={stagger(2, { padding: "14px 12px", marginTop: 16 })}>
      <div className="row" style={{ padding: "0 6px" }}>
        <span className="label">{t(detail.linkedWork, { n: linked.items.length })}</span>
        <span className="spacer" />
        <button type="button" className="tbtn" onClick={() => openPalette(tag)}><Icon name="plus" size={12} />{t(detail.add)}</button>
      </div>
      {linked.items.map(({ record, row }) => {
        const ref = { id: record.id, title: record.title, revision: record.revision, estimate: record.estimate };
        return (
          <ItemRow
            key={row.id}
            row={row}
            onOpen={() => openDrawer({ kind: "task", id: row.id })}
            onToggle={() => void (row.done ? actions.reopen(ref) : actions.complete(ref))}
            actions={<RowActions row={row} />}
          />
        );
      })}
    </div>
  );
}

/** "When will it land?" with the pace what-if; the engine answers every preview. */
function LandCard({ goal }: { goal: GoalView }) {
  const { t } = useTranslation();
  const toast = useToast();
  const setPace = useSetPace();
  const { today } = useWorkspaceNow();
  const storedHours = Math.round(goal.paceMinutes / 60);
  const [hours, setHours] = useState(storedHours);
  useEffect(() => setHours(storedHours), [storedHours]);
  const previewing = hours !== storedHours;
  const preview = useGoalOutlook(goal.id, previewing ? hours * 60 : null);
  const o = preview.data?.outlook ?? goal.outlook;
  const range = paceRange(goal.paceMinutes);
  const spec: SliderSpec = {
    ...range, step: 1, ticks: PACE_TICKS, labels: PACE_LABELS.filter((v) => v <= range.max),
    tickLabel: (v) => t(detail.paceTick, { h: v }), format: (v) => t(copy.land.paceValue, { h: v }), label: t(detail.hoursAWeek),
  };
  const apply = () => {
    setPace(goal, hours * 60)
      .then((undo) => toast(t(detail.paceSaved, { title: goal.title, h: hours }), { undo: () => { undo().catch((e: unknown) => toast(t(copy.failed, { message: reasonOf(e) }))); } }))
      .catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) })));
  };
  return (
    <div className="glass rise landcard" style={stagger(2, { padding: "18px 20px" })}>
      <div className="label">{t(detail.whenLand)}</div>
      {o ? (
        <>
          <div className="land-say"><LandSentence outlook={o} /></div>
          <div className="land-sub"><LandSub outlook={o} /></div>
          <LandLine outlook={o} today={o.asOf || today} />
        </>
      ) : <div className="land-sub">{t(copy.land.subNone)}</div>}
      {o?.basis === "hours" ? (
        <>
          <div className="hr" />
          <div className="row"><span className="label">{t(detail.tryPace)}</span><span className="spacer" /><span className="faint" style={{ fontSize: 12 }}>{t(detail.previewOnly)}</span></div>
          <div style={{ marginTop: 12 }}><Slider spec={spec} value={hours} onChange={setHours} /></div>
          <div className="row" style={{ marginTop: 12, gap: 8 }}>
            <button type="button" className="btn primary sm" disabled={!previewing} onClick={apply}>{t(detail.usePace)}</button>
            <button type="button" className="btn ghost sm" onClick={() => setHours(storedHours)}>{t(detail.resetTo, { h: storedHours })}</button>
          </div>
          <div className="faint" style={{ fontSize: 12, marginTop: 8 }}>{t(detail.paceNote)}</div>
        </>
      ) : null}
    </div>
  );
}

function useMoveLine() {
  const { t } = useTranslation();
  const w = detail.why;
  return (m: OutlookMove): string => {
    const date = monthDay(m.date);
    if (m.reason === "started") return t(detail.firstForecast, { date, finish: m.to ? monthDay(m.to) : "" });
    const subject = m.subject;
    const from = dur(m.fromMinutes);
    const to = dur(m.toMinutes);
    const n = Math.round(Math.abs(m.shiftDays));
    const why = {
      pace_changed: () => t(w.paceChanged, { from, to }),
      target_moved: () => t(w.targetMoved, { from: m.fromTarget ? monthDay(m.fromTarget) : "", to: m.toTarget ? monthDay(m.toTarget) : "" }),
      scope_added: () => (subject ? t(w.scopeAddedWith, { subject }) : t(w.scopeAdded)),
      estimate_changed: () => t(w.estimateChanged, { subject, from, to }),
      finished_over: () => t(w.finishedOver, { subject, from, to }),
      finished_under: () => t(w.finishedUnder, { subject, from, to }),
      slow_week: () => t(w.slowWeek, { to }),
      fast_week: () => t(w.fastWeek, { to }),
      milestone_late: () => t(w.milestoneLate, { subject, n }),
      milestone_early: () => t(w.milestoneEarly, { subject, n }),
    }[m.reason]();
    return m.from && m.to ? t(detail.moveLine, { date, from: monthDay(m.from), to: monthDay(m.to), why }) : t(detail.moveLineNoDates, { date, why });
  };
}

/** Why the likely finish moved, newest first (the engine's record). */
function WhyItMoved({ goal }: { goal: GoalView }) {
  const { t } = useTranslation();
  const stored = useGoalOutlook(goal.id, null);
  const line = useMoveLine();
  const moves = stored.data?.moves ?? [];
  return (
    <div className="card rise" style={stagger(3, { padding: "16px 18px", marginTop: 16 })}>
      <div className="label">{t(detail.whyMoved)}</div>
      <div className="hist" style={{ marginTop: 8 }}>
        {moves.length ? moves.map((m, i) => <div key={i}>{line(m)}</div>) : <span className="faint">{t(detail.noMoves)}</span>}
      </div>
    </div>
  );
}
