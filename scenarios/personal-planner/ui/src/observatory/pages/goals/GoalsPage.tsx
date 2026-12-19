import type { CSSProperties } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useGoalsOverview, usePromises } from "../../data/goals";
import { monthDay } from "../../model/format";
import { notches, type GoalView } from "../../model/goals";
import { Icon } from "../../ui/Icon";
import { LoadError, PageLoading } from "../../ui/states";
import { GoalDetail } from "./GoalDetail";
import { NewGoalCard } from "./NewGoalCard";
import { FinishedCard, PromiseCard } from "./Promises";
import { landsText, StatusChip, useDiff, useProgressWords, useWeekWords } from "./words";

const copy = strings.observatory.goals;
const stagger = (i: number, extra: CSSProperties = {}): CSSProperties => ({ ["--i" as string]: i, ...extra });
const LIST_GRID: CSSProperties = { display: "grid", gridTemplateColumns: "repeat(auto-fill,minmax(300px,1fr))", gap: 12 };

/** Goals (`/goals`) and one goal (`/goals/:goalId`). */
export default function GoalsPage() {
  const { goalId } = useParams();
  return goalId ? <GoalDetail key={goalId} id={goalId} /> : <GoalsList />;
}

function GoalsList() {
  const { t } = useTranslation();
  const overview = useGoalsOverview();
  const promises = usePromises();
  if (overview.isPending) return <PageLoading />;
  if (overview.isError) return <LoadError error={overview.error} onRetry={() => void overview.refetch()} />;
  const { active, finished } = overview.data;
  // One stagger sequence through the whole page, as v4 counts it.
  let i = 2;
  return (
    <>
      <div className="rise">
        <div className="kicker">{t(copy.kicker)}</div>
        <h1 className="h-page">{t(copy.title)}</h1>
        <div className="sub" style={{ maxWidth: 560 }}>{t(copy.sub)}</div>
      </div>
      <div className="goals-grid">
        {active.map((g) => <GoalCard key={g.id} goal={g} index={i++} />)}
        <NewGoalCard index={i++} used={active.map((g) => g.color)} />
      </div>
      <div className="group-h" style={{ marginTop: 30 }}><span className="label">{t(copy.promises)}</span><span className="ln" /></div>
      {promises.isError ? <LoadError error={promises.error} onRetry={() => void promises.refetch()} /> : (
        <div style={LIST_GRID}>
          {(promises.data ?? []).map((p) => <PromiseCard key={p.id} promise={p} index={i++} />)}
          {promises.data && !promises.data.length ? <div className="faint">{t(copy.none)}</div> : null}
        </div>
      )}
      {finished.length ? (
        <>
          <div className="group-h" style={{ marginTop: 30 }}><span className="label">{t(copy.finished)}</span><span className="ln" /></div>
          <div style={LIST_GRID}>{finished.map((g) => <FinishedCard key={g.id} goal={g} index={i++} />)}</div>
        </>
      ) : null}
    </>
  );
}

/** One goal: status, progress bar with milestone notches, next milestone, landing and this week. */
function GoalCard({ goal, index }: { goal: GoalView; index: number }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const progressWords = useProgressWords();
  const weekWords = useWeekWords();
  const diff = useDiff();
  const pct = goal.progress.pct;
  const { value, rest } = progressWords(goal.progress);
  const next = goal.milestones.find((m) => m.state === "cur");
  const o = goal.outlook;
  const open = () => void navigate(`/goals/${goal.id}`);
  return (
    <div
      className="card goal rise"
      style={stagger(index, { ["--gc" as string]: goal.color })}
      role="link"
      tabIndex={0}
      onClick={open}
      onKeyDown={(e) => { if (e.key === "Enter") open(); }}
    >
      <div className="row">
        <StatusChip outlook={o} />
        <span className="spacer" />
        {goal.target ? <span className="faint" style={{ fontSize: 12.5 }}>{t(copy.target, { date: monthDay(goal.target) })}</span> : null}
      </div>
      <div className="gt">{goal.title}</div>
      <div className="muted" style={{ fontSize: 13.5 }}>{goal.why}</div>
      <div className="gprog">
        <div className="row">
          <span className="gnum">{value}<small> {rest}</small></span>
          <span className="spacer" />
          <span className="gpct">{pct}%</span>
        </div>
        <div className="gbar" role="img" aria-label={t(copy.pctDone, { pct })}>
          <i style={{ width: `${pct}%` }} />
          {notches(goal.milestones).map((n) => <b key={n.left} className={n.state} style={{ left: `${n.left}%` }} />)}
        </div>
        {next ? (
          <div className="gnext"><Icon name="flag" size={13} />{t(copy.next)} <b>{next.title}</b>{next.due ? ` · ${monthDay(next.due)}` : ""}</div>
        ) : null}
      </div>
      <div className="gfoot">
        <span>{t(copy.lands)}<b>{landsText(o)}</b>{o?.likely && o.target ? <em className={o.daysEarly < 0 ? "late" : "early"}>{diff(o.daysEarly)}</em> : null}</span>
        <span>{t(copy.thisWeek)}<b>{weekWords(o, goal.paceMinutes)}</b></span>
      </div>
    </div>
  );
}
