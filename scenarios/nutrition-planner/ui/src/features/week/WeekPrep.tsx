import { useEffect, useId, useState } from "react";
import { ArrowDownRight, ArrowRight, Clock3, CookingPot } from "lucide-react";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { getShoppingPreview, type DayPrepImpact, type PrepTiming, type PlanDraft, type PrepMeal, type PrepSlot, type PrepTask, type ShoppingLine } from "../../api/planning";
import { leftoverReviewPath, prepRecipePath } from "../../lib/prepLinks";
import { ScheduleMealLink, useMealCalendarTarget } from "../calendar/ScheduleMealLink";

function displayDate(date: string) {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" }).format(new Date(date + "T12:00:00Z"));
}

const sourceKey = (date: string, slotName: string) => date + "|" + slotName;
const sourceLabel = ({ date, slotName }: PrepSlot) => displayDate(date) + " · " + slotName;

function prepDayPath(date: string, origin: string) {
  const params = new URLSearchParams(origin.split("?")[1]);
  const start = params.get("start");
  if (start) {
    const end = new Date(start + "T12:00:00Z");
    end.setUTCDate(end.getUTCDate() + 6);
    if (date < start || date > end.toISOString().slice(0, 10)) params.set("start", date);
  } else {
    params.set("start", date);
  }
  params.set("view", "time-cost");
  params.set("range", "day");
  params.set("date", date);
  return "/week?" + params.toString();
}

export function WeekPrep({ draft, dates, returnPath, pending, saved, workspaceId, onReuse }: {
  draft: PlanDraft;
  dates: string[];
  returnPath: string;
  pending: boolean;
  saved: boolean;
  workspaceId: string;
  onReuse: (date: string, slot: string, source?: PrepSlot) => void;
}) {
  const days = (draft.prep?.days ?? []).filter((day) => dates.includes(day.date));
  const meals = days.flatMap((day) => day.meals);
  const known = meals.filter((meal) => !meal.unknown).length;
  const calendarEnabled = saved && !pending && meals.some((meal) => meal.revision > 0 && !meal.leftoverFrom);
  const calendar = useMealCalendarTarget(calendarEnabled);
  const active = days.reduce((sum, day) => sum + day.activeMinutes, 0);
  const elapsed = days.reduce((sum, day) => sum + day.elapsedMinutes, 0);
  const separate = days.reduce((sum, day) => sum + day.separateActiveMinutes, 0);
  const difference = separate - active;
  const fromDate = dates[0] ?? "";
  const toDate = dates[dates.length - 1] ?? "";

  return <section className="week-prep" aria-label="Prep plan">
    <div className="week-prep-overview">
      <div className="week-prep-metrics">
        <header><Clock3 aria-hidden="true" /><h2>Prep workload</h2></header>
        {pending ? <p role="status">Save your meal changes to refresh the prep estimate.</p> : known ? <>
          <dl>
            <div><dt>Hands-on</dt><dd>{active} <span>min</span></dd></div>
            <div><dt>Elapsed</dt><dd>{elapsed} <span>min</span></dd></div>
            <div><dt>{difference >= 0 ? "Hands-on savings" : "Additional hands-on"}</dt><dd>{Math.abs(difference)} <span>min</span></dd></div>
          </dl>
          <p>
            {known < meals.length ? ("Partial estimate · " + known + " of " + meals.length + " meals have timing evidence. ") : "Estimated · "}
            Cooking the same portions separately takes {separate} hands-on min. This plan takes {active} hands-on min.
          </p>
          <details>
            <summary>How these estimates work</summary>
            <p>Each day is treated as one flexible prep session. Independent tasks can overlap while the cook or a device is free. Elapsed time adds the sessions and excludes the hours between them. Batch work counts on its source date.</p>
            <p>The separate-cooking baseline uses the same recipe method and portions. Both estimates include 2 min of cleanup per cooking or assembly run. Batching adds 1 min per planned leftover meal to portion and label. Reheating uses the method’s serving estimate.</p>
          </details>
        </> : <p>Active time and elapsed duration remain unknown until timed recipe estimates are verified.</p>}
      </div>
      <PrepCosts workspaceId={workspaceId} revision={draft.currentRevision} saved={saved && !pending} fromDate={fromDate} toDate={toDate} />
    </div>
    {calendarEnabled && !calendar.isPending && !calendar.data && <p className="text-sm text-app-muted-foreground">Calendar scheduling is unavailable. Prep stays untimed in Nooch.</p>}
    <ol className="week-evidence-list" aria-label="Daily time and cost coverage">
      {dates.map((date) => {
        const day = days.find((item) => item.date === date);
        return <li key={date}>
          <time dateTime={date}>{displayDate(date)}</time>
          <div className="week-time-day">
            {day?.meals.map((meal) => {
              const occurrence = draft.occurrences.find((item) => item.date === date && (item.slotName ?? "meal") === meal.slotName);
              if (!occurrence?.recipeId) return null;
              const activeSource = occurrence.leftoverSourceDate && occurrence.leftoverSourceSlot
                ? { date: occurrence.leftoverSourceDate, slotName: occurrence.leftoverSourceSlot } : undefined;
              return <PrepMealRow key={meal.slotName} date={date} meal={meal} activeSource={activeSource}
                locked={occurrence.locked} saved={saved && !pending} pending={pending} revision={draft.currentRevision}
                workspaceId={workspaceId} returnPath={returnPath} calendarURL={calendar.data} onReuse={onReuse}
                tasks={(day.tasks ?? []).filter((task) => task.slotName === meal.slotName)} />;
            })}
            {!day?.meals.length && draft.occurrences.some((item) => item.date === date && item.recipeId) && <p>Prep and cook time: unknown. Add timing to this recipe.</p>}
            {!day?.meals.length && !draft.occurrences.some((item) => item.date === date && item.recipeId) && <p>No meals to prepare.</p>}
          </div>
        </li>;
      })}
    </ol>
  </section>;
}

function PrepMealRow({ date, meal, tasks, activeSource, locked, saved, pending, revision, workspaceId, returnPath, calendarURL, onReuse }: {
  date: string;
  meal: PrepMeal;
  tasks: PrepTask[];
  activeSource?: PrepSlot;
  locked: boolean;
  saved: boolean;
  pending: boolean;
  revision: bigint;
  workspaceId: string;
  returnPath: string;
  calendarURL?: string;
  onReuse: (date: string, slot: string, source?: PrepSlot) => void;
}) {
  const { t } = useTranslation();
  const sourceSelect = useId();
  const minutes = tasks.length ? Math.max(...tasks.map((task) => task.startMinute + task.activeMinutes + task.passiveMinutes)) -
    Math.min(...tasks.map((task) => task.startMinute)) : 0;
  const freshAction = meal.preparationMode === "ready_to_eat" ? "Ready to eat" : meal.preparationMode === "assembly" ? "Assemble" : "Cook fresh";
  return <article className="week-prep-meal">
    <div className="week-prep-meal-heading">
      {activeSource ? <ArrowDownRight aria-hidden="true" /> : <CookingPot aria-hidden="true" />}
      <div>
        <p className="week-meal-slot">{meal.slotName} · {activeSource ? "Leftovers" : meal.batchYield && !pending ? "Batch prep" : freshAction}</p>
        <h3>{meal.recipeName}</h3>
        <p>{meal.householdPortions ? t(strings.household.amountWithUnit, { amount: meal.householdPortions, unit: meal.servingUnit || "portions" }) : `${meal.portions ?? "Unknown"} ${meal.servingUnit || "portions"} planned`}{meal.methodName && !activeSource ? " · " + meal.methodName : ""}</p>
      </div>
      {saved && meal.revision > 0 && (activeSource
        ? <Link className="week-quiet-button" to={leftoverReviewPath({ date, slotName: meal.slotName }, returnPath)}>Review prepared portion</Link>
        : <Link className="week-quiet-button" to={prepRecipePath(meal, { date, slotName: meal.slotName }, returnPath)}>Open recipe</Link>)}
    </div>
    {activeSource && <p>From <Link className="underline" to={prepDayPath(activeSource.date, returnPath)}>{sourceLabel(activeSource)}</Link></p>}
    {!pending && meal.batchYield && <p>Prepare {meal.batchYield} {meal.servingUnit || "portions"} in total. Set aside portions for {(meal.laterUses ?? []).map((use, index) =>
      <span key={sourceKey(use.date, use.slotName)}>{index > 0 && ", "}<Link className="underline" to={prepDayPath(use.date, returnPath)}>{sourceLabel(use)}</Link></span>
    )}.</p>}
    {!locked && (activeSource || Boolean(meal.reuseOptions?.length)) && <label className="week-prep-source" htmlFor={sourceSelect}>
      Portion source
      <select id={sourceSelect} value={activeSource ? sourceKey(activeSource.date, activeSource.slotName) : ""} onChange={(event) => {
        const id = event.target.value;
        const divider = id.indexOf("|");
        onReuse(date, meal.slotName, divider > 0 ? { date: id.slice(0, divider), slotName: id.slice(divider + 1) } : undefined);
      }}>
        <option value="">Cook fresh</option>
        {(meal.reuseOptions ?? []).map((source) => <option key={sourceKey(source.date, source.slotName)} value={sourceKey(source.date, source.slotName)}>Use leftovers from {sourceLabel(source)}</option>)}
        {activeSource && !meal.reuseOptions?.some((source) => sourceKey(source.date, source.slotName) === sourceKey(activeSource.date, activeSource.slotName)) &&
          <option value={sourceKey(activeSource.date, activeSource.slotName)}>Use leftovers from {sourceLabel(activeSource)}</option>}
      </select>
    </label>}
    {!pending && meal.unknown && <p className="week-prep-unknown">{meal.unknown}</p>}
    {!pending && Boolean(tasks.length) && <details className="week-prep-tasks">
      <summary>{tasks.length} {tasks.length === 1 ? "task" : "tasks"} · {tasks.reduce((sum, task) => sum + task.activeMinutes, 0)} min hands-on</summary>
      <ol aria-label={"Prep tasks for " + meal.recipeName}>{tasks.map((task, index) => <li key={task.label + index}>
        <span className="week-prep-task-start">+{task.startMinute} min</span>
        <span>{task.label}</span>
        <span className="week-prep-task-length">{task.activeMinutes} min active{task.passiveMinutes > 0 ? " · " + task.passiveMinutes + " min unattended" : ""}</span>
      </li>)}</ol>
    </details>}
    {saved && meal.revision > 0 && !activeSource && <ScheduleMealLink calendarURL={calendarURL} workspaceId={workspaceId} date={date} slot={meal.slotName} kind={meal.batchYield ? "prep" : "cook"} title={meal.recipeName} revision={revision} minutes={minutes > 0 ? minutes : undefined} />}
  </article>;
}


function PrepCosts({ workspaceId, revision, saved, fromDate, toDate }: { workspaceId: string; revision: bigint; saved: boolean; fromDate: string; toDate: string }) {
  const [result, setResult] = useState<{ key: string; lines: ShoppingLine[] }>();
  const key = [workspaceId, revision.toString(), fromDate, toDate].join("|");
  useEffect(() => {
    if (!saved || !workspaceId || !fromDate || !toDate) return;
    let mounted = true;
    void getShoppingPreview({ workspaceId, expectedRevision: revision, fromDate, toDate })
      .then(({ lines }) => { if (mounted) setResult({ key, lines }); })
      .catch(() => { if (mounted) setResult({ key, lines: [] }); });
    return () => { mounted = false; };
  }, [saved, workspaceId, revision, fromDate, toDate, key]);
  const lines = saved && result?.key === key ? result.lines : [];
  const groceryQuery = new URLSearchParams({ fromDate, toDate }).toString();
  return <aside className="week-context-summary">
    <h2>Checkout & portion cost</h2>
    {lines.length ? <dl className="week-prep-costs">
      <div><dt>Portion cost</dt><dd>{moneyCoverage(lines.map((line) => line.portionCost))}</dd></div>
      <div><dt>Incremental checkout</dt><dd>{moneyCoverage(lines.map((line) => line.checkoutTotal))}</dd></div>
      <div><dt>Actual spend</dt><dd>{moneyCoverage(lines.map((line) => line.actualSpend))}</dd></div>
    </dl> : <p>{saved ? "Portion cost, checkout total, and actual spend: unknown." : "Save this plan to see its price coverage."}</p>}
    <Link to={"/groceries?" + groceryQuery}>Review grocery quantities <ArrowRight aria-hidden="true" /></Link>
  </aside>;
}

function moneyCoverage(values: (string | undefined)[]) {
  const totals = new Map<string, number>();
  let known = 0;
  for (const value of values) {
    const match = value?.match(/^(\d+(?:\.\d+)?) ([A-Z]{3})$/);
    if (!match?.[1] || !match[2]) continue;
    totals.set(match[2], (totals.get(match[2]) ?? 0) + Number(match[1]));
    known++;
  }
  if (known === 0) return "Unknown · 0 of " + values.length + " lines";
  const amounts = Array.from(totals, ([currency, amount]) =>
    new Intl.NumberFormat(undefined, { style: "currency", currency, currencyDisplay: "code" }).format(amount));
  return amounts.join(" · ") + " · " + known + " of " + values.length + " lines";
}


export function PrepImpact({ changes }: { changes?: DayPrepImpact[] }) {
  if (!changes?.length) return null;
  function timing(value: PrepTiming) {
    const missing = value.unknownMeals;
    const estimate = value.activeMinutes + " min hands-on · " + value.elapsedMinutes + " min elapsed";
    if (!missing) return estimate;
    if (value.activeMinutes === 0 && value.elapsedMinutes === 0) return "Time unknown";
    return estimate + " · " + missing + (missing === 1 ? " meal" : " meals") + " untimed";
  }
  return <div className="mt-2 text-sm text-app-foreground">
    <h4 className="font-medium">Prep workload changes</h4>
    <ul className="mt-1 list-disc pl-5">{changes.map(({ date, before, after }) => <li key={date}>
      {displayDate(date)} · {timing(before)} → {timing(after)}
    </li>)}</ul>
  </div>;
}
