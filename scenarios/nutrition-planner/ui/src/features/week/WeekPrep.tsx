import { useEffect, useId, useState } from "react";
import { ArrowDownRight, ArrowRight, Clock3, CookingPot } from "lucide-react";
import { Trans } from "react-i18next";
import { Link, useHref, useLocation } from "react-router-dom";
import { strings } from "../../consts/strings";
import { getCurrentLocale, i18n, useTranslation } from "../../i18n";
import { formatCurrency, formatDate, formatNumber } from "../../i18n/format";
import { listInventoryBatches, type InventoryBatch } from "../../api/inventory";
import { listFastOccurrences } from "../../api/fasting";
import { getShoppingPreview, type DayPrepImpact, type PrepTiming, type PlanDraft, type PrepMeal, type PrepSlot, type PrepTask, type ShoppingActualSpend, type ShoppingLine } from "../../api/planning";
import { isPlannedCookSession, leftoverReviewPath, prepRecipePath } from "../../lib/prepLinks";
import { PreparationCostText } from "../cost/PreparationCostText";
import { ScheduleMealLink } from "../calendar/ScheduleMealLink";
import { prepHandoffURL, prepWithdrawalURL, useMealCalendarTarget } from "../calendar/mealCalendar";
import { mealSlotLabel, slotOrder, unresolvedMessage, userControlledSlotLabel } from "./weekCopy";
import { weekMealId } from "./weekAllocations";

const copy = strings.weekPrep;

const displayDate = (date: string) =>
  formatDate(new Date(date + "T12:00:00Z"), { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" });
const dateInZone = (instant: string, timezone: string) => {
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(new Date(instant));
  const part = (type: string) => parts.find((value) => value.type === type)?.value ?? "";
  return `${part("year")}-${part("month")}-${part("day")}`;
};
const dateBefore = (date: string, days: number) => {
  const value = new Date(`${date}T00:00:00Z`);
  value.setUTCDate(value.getUTCDate() - days);
  return value.toISOString().slice(0, 10);
};
const sourceKey = (date: string, slotName: string) => date + "|" + slotName;
const sourceLabel = ({ date, slotName }: PrepSlot) =>
  i18n.t(copy.datedSlot, { date: displayDate(date), slot: mealSlotLabel(slotName) });

const unitKeys = new Map([
  ["portions", copy.portions], ["portion", copy.portion], ["servings", copy.servings], ["serving", copy.serving],
]);
// Saved plans carry prep reasons and task labels as text. Translate the planner's
// fixed messages while retaining recipe instructions and unfamiliar saved values.
const timingReasonKeys = new Map([
  ["No compatible method with the saved kitchen equipment and rules.", copy.noCompatibleMethod],
  ["No compatible batch method can make the reserved portions in one run.", copy.noCompatibleBatch],
  ["This method has no timed steps.", copy.noTimedSteps],
  ["Recipe yield or planned portions are missing.", copy.missingYield],
  ["This yield needs a capacity review.", copy.reviewCapacity],
  ["This method has missing step durations.", copy.missingStepDurations],
]);
const taskKeys = new Map([
  ["Serve reserved portion", copy.serveReserved],
  ["Reheat and serve reserved portion", copy.reheatReserved],
  ["Portion and label leftovers", copy.packLeftovers],
  ["Clean up", copy.cleanUp],
]);

function servingUnit(unit = "portions", amount?: string) {
  let value = unit || "portions";
  if (amount !== undefined) {
    const singular = Number(amount) === 1;
    if (value === "portion" || value === "portions") value = singular ? "portion" : "portions";
    if (value === "serving" || value === "servings") value = singular ? "serving" : "servings";
  }
  const key = unitKeys.get(value);
  return key ? i18n.t(key) : unit;
}

function taskLabel(label: string) {
  const key = taskKeys.get(label);
  if (key) return i18n.t(key);
  const run = /^(.*) · run (\d+)$/.exec(label);
  return run?.[1] && run[2] ? i18n.t(copy.taskRun, { task: run[1], run: formatNumber(Number(run[2])) }) : label;
}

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
  const { t } = useTranslation();
  const workloadId = useId();
  const { pathname, search } = useLocation();
  const workloadHref = useHref({ pathname, search, hash: `#${workloadId}` });
  const timeline = dates.map((date) => {
    const prep = draft.prep?.days.find((day) => day.date === date);
    const gaps = draft.unresolved.filter((item) => item.date === date);
    const slots = draft.occurrences.filter((item) => item.date === date)
      .sort((left, right) => slotOrder(left.slotName ?? "meal") - slotOrder(right.slotName ?? "meal"))
      .map((occurrence) => {
        const slot = occurrence.slotName ?? "meal";
        const meal = prep?.meals.find((item) => item.slotName === slot && item.recipeId === occurrence.recipeId
          && (!occurrence.recipeRevision || item.revision === occurrence.recipeRevision));
        return { slot, occurrence, meal, gap: gaps.find((item) => item.slotName === slot) };
      });
    return { date, prep, slots, gaps: gaps.filter((gap) => !slots.some(({ slot }) => gap.slotName === slot)) };
  });
  const scheduled = timeline.flatMap(({ slots }) => slots).filter(({ occurrence }) => occurrence.recipeId);
  const known = scheduled.filter(({ meal }) => meal && !meal.unknown).length;
  const handoff = saved && !pending ? draft.prepHandoff : undefined;
  const withdrawn = handoff?.withdrawn ?? [];
  const calendarEnabled = saved && !pending && (withdrawn.length > 0 || scheduled.some(({ meal }) => meal && meal.revision > 0 && !meal.leftoverFrom));
  const calendar = useMealCalendarTarget(calendarEnabled);
  const calendarURL = calendar.isSuccess ? calendar.data : undefined;
  const handoffMeals = new Map(handoff?.meals.map((meal) => [sourceKey(meal.date, meal.slotName), meal]));
  const active = timeline.reduce((sum, { prep }) => sum + (prep?.activeMinutes ?? 0), 0);
  const elapsed = timeline.reduce((sum, { prep }) => sum + (prep?.elapsedMinutes ?? 0), 0);
  const separate = timeline.reduce((sum, { prep }) => sum + (prep?.separateActiveMinutes ?? 0), 0);
  const difference = separate - active;
  const fromDate = dates[0] ?? "";
  const toDate = dates[dates.length - 1] ?? "";
  const [batchResult, setBatchResult] = useState<{ workspaceId: string; batches: InventoryBatch[] }>();
  const [fasting, setFasting] = useState<Awaited<ReturnType<typeof listFastOccurrences>>["occurrences"]>([]);
  const fastRange = dates.length ? `${dates[0]}|${dates[dates.length - 1]}` : "";
  useEffect(() => {
    if (!fastRange || !workspaceId) { setFasting([]); return; }
    let active = true;
    const [fromDate, toDate] = fastRange.split("|");
    void listFastOccurrences(workspaceId, dateBefore(fromDate!, 2), toDate!).then((response) => {
      if (active) setFasting(response.occurrences);
    }).catch(() => { if (active) setFasting([]); });
    return () => { active = false; };
  }, [fastRange, workspaceId]);
  useEffect(() => {
    if (!saved || pending || !workspaceId) return;
    let active = true;
    void listInventoryBatches(workspaceId, { fresh: true })
      .then((batches) => { if (active) setBatchResult({ workspaceId, batches }); })
      .catch(() => { if (active) setBatchResult(undefined); });
    return () => { active = false; };
  }, [draft.currentRevision, pending, saved, workspaceId]);
  const batches = saved && !pending && batchResult?.workspaceId === workspaceId ? batchResult.batches : [];

  return <section className="week-prep" aria-label={t(copy.plan)}>
    {!pending && known > 0 && <a className="week-prep-jump" href={workloadHref}>
      <Clock3 aria-hidden="true" />
      <span><strong>{t(copy.compactWorkload, { minutes: formatNumber(active) })}</strong>
        <span>{t(known < scheduled.length ? copy.compactPartial : copy.howEstimatesWork)}</span></span>
    </a>}
    <ol className="week-evidence-list" aria-label={t(copy.dailyCoverage)}>
      {timeline.map(({ date, prep, slots, gaps }) => {
        const dayFasts = fasting.filter((item) => date >= dateInZone(item.startAt, item.timezone) && date <= dateInZone(item.endAt, item.timezone));
        return <li key={date}>
          <time dateTime={date}>{displayDate(date)}</time>
          <div className="week-time-day">
            {dayFasts.map((item) => <p className="week-prep-unmeasured" key={`${item.scheduleId}:${item.startAt}`}>
              <strong>{t(strings.fasting.dayWindows)}</strong>{" · "}
              {new Intl.DateTimeFormat(undefined, { dateStyle: "short", timeStyle: "short", timeZone: item.timezone }).format(new Date(item.startAt))}
              {"–"}
              {new Intl.DateTimeFormat(undefined, { dateStyle: "short", timeStyle: "short", timeZone: item.timezone }).format(new Date(item.endAt))}
              {" · "}{item.timezone}
            </p>)}
            {slots.map(({ slot, occurrence, meal, gap }) => {
              if (!meal || !prep) return <article id={weekMealId({ date, slotName: slot })} tabIndex={-1} className="week-prep-meal week-prep-unmeasured" key={slot}>
                <strong>{mealSlotLabel(slot)} · {occurrence.recipeName || t(
                  userControlledSlotLabel(occurrence) ?? strings.week.noMealChosen,
                )}</strong>
                {occurrence.recipeId && <p>{t(pending ? copy.saveToRefresh : copy.missingTiming)}</p>}
                {gap && <p>{unresolvedMessage(gap)}</p>}
              </article>;
              const activeSource = occurrence.leftoverSourceDate && occurrence.leftoverSourceSlot
                ? { date: occurrence.leftoverSourceDate, slotName: occurrence.leftoverSourceSlot } : undefined;
              const sourceDate = activeSource?.date ?? date;
              const sourceSlot = activeSource?.slotName ?? slot;
              const prepared = batches.filter((batch) => batch.recipeId === meal.recipeId && batch.recipeRevision === BigInt(meal.revision)
                && batch.id.startsWith("cook-session:") && isPlannedCookSession(batch.id.slice("cook-session:".length), sourceDate, sourceSlot));
              const activePrep = handoffMeals.get(sourceKey(date, meal.slotName));
              const prepHandoffHref = handoff && activePrep && calendarURL ? prepHandoffURL(calendarURL, handoff, activePrep) : undefined;
              return <PrepMealRow key={meal.slotName} date={date} meal={meal} activeSource={activeSource} prepared={prepared}
                locked={occurrence.locked} saved={saved && !pending} pending={pending} revision={draft.currentRevision}
                workspaceId={workspaceId} returnPath={returnPath} calendarURL={calendarURL} onReuse={onReuse}
                prepHandoffHref={prepHandoffHref}
                tasks={(prep.tasks ?? []).filter((task) => task.slotName === meal.slotName)}
                overview={dates.length > 1} />;
            })}
            {gaps.map((item) => <p className="week-prep-unmeasured" key={JSON.stringify([item.slotName, item.code])}>
              {item.slotName && <strong>{mealSlotLabel(item.slotName)} · </strong>}{unresolvedMessage(item)}
            </p>)}
            {withdrawn.filter((item) => item.date === date).map((item) => {
              const href = calendarURL ? prepWithdrawalURL(calendarURL, item) : undefined;
              return href && <p className="week-prep-unmeasured" key={item.objectId}>
                <strong>{mealSlotLabel(item.slotName)} · </strong>
                <a href={href} target="_blank" rel="noreferrer">{t(strings.mealCalendar.reviewRemovedPrep)}</a>
              </p>;
            })}
            {!slots.length && !gaps.length && <p>{t(copy.noMeals)}</p>}
          </div>
        </li>;
      })}
    </ol>
    <div className="week-prep-overview">
      <div className="week-prep-metrics" id={workloadId} tabIndex={-1}>
        <header><Clock3 aria-hidden="true" /><h2>{t(copy.workload)}</h2></header>
        {pending ? <p role="status">{t(copy.saveToRefresh)}</p> : known ? <>
          <dl>
            <div><dt>{t(copy.handsOn)}</dt><dd><PrepMinutes minutes={active} /></dd></div>
            <div><dt>{t(copy.elapsed)}</dt><dd><PrepElapsed minutes={elapsed} /></dd></div>
            <div><dt>{t(difference >= 0 ? copy.savings : copy.additionalWork)}</dt><dd><PrepMinutes minutes={Math.abs(difference)} /></dd></div>
          </dl>
          <p>{t(known < scheduled.length ? copy.partialEstimate : copy.fullEstimate, {
            known: formatNumber(known), total: formatNumber(scheduled.length), separate: formatNumber(separate), active: formatNumber(active),
          })}</p>
          <details>
            <summary>{t(copy.howEstimatesWork)}</summary>
            <p>{t(copy.sessionEstimate)}</p>
            <p>{t(copy.baselineEstimate)}</p>
          </details>
        </> : <p>{t(copy.unknownWorkload)}</p>}
      </div>
      <PrepCosts workspaceId={workspaceId} revision={draft.currentRevision} saved={saved && !pending} fromDate={fromDate} toDate={toDate} />
      {calendarEnabled && !calendar.isPending && !calendarURL && <p className="week-prep-calendar-note">{t(copy.calendarUnavailable)}</p>}
    </div>
  </section>;
}

function PrepMinutes({ minutes }: { minutes: number }) {
  const { t } = useTranslation();
  return <Trans i18nKey={copy.minutes} t={t} values={{ minutes: formatNumber(minutes) }}
    components={{ unit: <span>{t(copy.minuteUnit)}</span> }} />;
}

function PrepElapsed({ minutes }: { minutes: number }) {
  const { t } = useTranslation();
  if (minutes < 60) return <PrepMinutes minutes={minutes} />;

  const hours = formatNumber(Math.floor(minutes / 60));
  const remainder = minutes % 60;
  const hourPart = <bdi className="week-prep-duration-part">
    <Trans i18nKey={copy.hoursOnly} t={t} values={{ hours }} components={{ unit: <span>{t(copy.hourUnit)}</span> }} />
  </bdi>;
  if (!remainder) return hourPart;

  return <Trans i18nKey={copy.hoursAndMinutes} t={t} components={{
    hours: hourPart,
    minutes: <bdi className="week-prep-duration-part"><PrepMinutes minutes={remainder} /></bdi>,
  }} />;
}

function PrepMealRow({ date, meal, tasks, activeSource, prepared, locked, saved, pending, revision, workspaceId, returnPath, calendarURL, prepHandoffHref, onReuse, overview }: {
  date: string;
  meal: PrepMeal;
  tasks: PrepTask[];
  activeSource?: PrepSlot;
  prepared: InventoryBatch[];
  locked: boolean;
  saved: boolean;
  pending: boolean;
  revision: bigint;
  workspaceId: string;
  returnPath: string;
  calendarURL?: string;
  prepHandoffHref?: string;
  onReuse: (date: string, slot: string, source?: PrepSlot) => void;
  overview: boolean;
}) {
  const { t } = useTranslation();
  const sourceSelect = useId();
  const minutes = tasks.length ? Math.max(...tasks.map((task) => task.startMinute + task.activeMinutes + task.passiveMinutes)) -
    Math.min(...tasks.map((task) => task.startMinute)) : 0;
  const freshAction = meal.preparationMode === "ready_to_eat" ? copy.readyToEat
    : meal.preparationMode === "assembly" ? copy.assemble : copy.cookFresh;
  const action = activeSource ? copy.leftovers : meal.batchYield && !pending ? copy.batchPrep : freshAction;
  const unit = servingUnit(meal.servingUnit, meal.householdPortions ?? meal.portions);
  const batchUnit = servingUnit(meal.servingUnit, meal.batchYield);
  const portion = meal.householdPortions
    ? t(strings.household.amountWithUnit, { amount: meal.householdPortions, unit })
    : meal.portions === undefined
      ? t(copy.plannedUnknown, { unit })
      : t(copy.planned, { amount: meal.portions, unit });
  const timingReason = meal.unknown ? timingReasonKeys.get(meal.unknown) : undefined;
  const laterUses = meal.laterUses ?? [];
  const mealId = weekMealId({ date, slotName: meal.slotName });
  const mealReturn = `${returnPath}#${mealId}`;
  const active = tasks.reduce((total, task) => total + task.activeMinutes, 0);
  const shortTiming = pending || meal.unknown ? t(copy.timeUnknown)
      : tasks.length ? t(copy.timing, { active: formatNumber(active), elapsed: formatNumber(minutes) })
        : t(meal.preparationMode === "ready_to_eat" && !activeSource ? copy.readyToEat : copy.timeUnknown);
  const detail = <>
    <div className="week-prep-meal-heading">
      {activeSource ? <ArrowDownRight aria-hidden="true" /> : <CookingPot aria-hidden="true" />}
      <div>
        <p className="week-meal-slot">{t(copy.slotAction, { slot: mealSlotLabel(meal.slotName), action: t(action) })}</p>
        <h3>{meal.recipeName}</h3>
        <p>{meal.methodName && !activeSource ? t(copy.amountAndMethod, { portion, method: meal.methodName }) : portion}
          {locked && <> · {t(strings.week.locked)}</>}</p>
      </div>
      {saved && meal.revision > 0 && (activeSource
        ? <Link className="week-quiet-button" to={leftoverReviewPath({ date, slotName: meal.slotName }, mealReturn, workspaceId)}>{t(copy.reviewPreparedPortion)}</Link>
        : <Link className="week-quiet-button" to={prepRecipePath(meal, { date, slotName: meal.slotName }, mealReturn, workspaceId)}>{t(copy.openRecipe)}</Link>)}
    </div>
    {activeSource && <p><Trans i18nKey={copy.fromSource} t={t} components={{ sourceLink: <PrepSourceLink source={activeSource} returnPath={returnPath} /> }} /></p>}
    {!pending && meal.batchYield && <p>{laterUses.length
      ? <Trans i18nKey={copy.batchWithLaterUses} t={t} values={{ amount: meal.batchYield, unit: batchUnit }}
          components={{ laterUses: <PrepSourceList sources={laterUses} returnPath={returnPath} /> }} />
      : t(copy.batchTotal, { amount: meal.batchYield, unit: batchUnit })}</p>}
    {prepared.map((batch) => <p key={batch.id}>
      {t(activeSource ? strings.preparationCost.perUnit : strings.preparationCost.batch, { unit: servingUnit(batch.unit, "1") })}
      {" · "}<PreparationCostText cost={activeSource ? batch.costPerServing : batch.preparationCost} />
    </p>)}
    {!locked && (activeSource || Boolean(meal.reuseOptions?.length)) && <label className="week-prep-source" htmlFor={sourceSelect}>
      {t(copy.portionSource)}
      <select id={sourceSelect} value={activeSource ? sourceKey(activeSource.date, activeSource.slotName) : ""} onChange={(event) => {
        const id = event.target.value;
        const divider = id.indexOf("|");
        onReuse(date, meal.slotName, divider > 0 ? { date: id.slice(0, divider), slotName: id.slice(divider + 1) } : undefined);
      }}>
        <option value="">{t(copy.cookFresh)}</option>
        {(meal.reuseOptions ?? []).map((source) => <option key={sourceKey(source.date, source.slotName)} value={sourceKey(source.date, source.slotName)}>{t(copy.useLeftoversFrom, { source: sourceLabel(source) })}</option>)}
        {activeSource && !meal.reuseOptions?.some((source) => sourceKey(source.date, source.slotName) === sourceKey(activeSource.date, activeSource.slotName)) &&
          <option value={sourceKey(activeSource.date, activeSource.slotName)}>{t(copy.useLeftoversFrom, { source: sourceLabel(activeSource) })}</option>}
      </select>
    </label>}
    {!pending && meal.unknown && <p className="week-prep-unknown">{timingReason ? t(timingReason) : meal.unknown}</p>}
    {!pending && Boolean(tasks.length) && <details className="week-prep-tasks">
      <summary>{t(copy.taskSummary, {
        count: tasks.length, tasks: formatNumber(tasks.length), active: formatNumber(active),
      })}</summary>
      <ol aria-label={t(copy.tasksForRecipe, { recipe: meal.recipeName })}>{tasks.map((task, index) => <li key={`${task.label}-${index}`}>
        <span className="week-prep-task-start">{t(copy.startOffset, { minutes: formatNumber(task.startMinute) })}</span>
        <span>{taskLabel(task.label)}</span>
        <span className="week-prep-task-length">{t(task.passiveMinutes > 0 ? copy.activeAndPassiveTask : copy.activeTask, {
          active: formatNumber(task.activeMinutes), passive: formatNumber(task.passiveMinutes),
        })}</span>
      </li>)}</ol>
    </details>}
    {saved && meal.revision > 0 && !activeSource && <ScheduleMealLink
      calendarURL={calendarURL} workspaceId={workspaceId} date={date} slot={meal.slotName}
      kind={meal.batchYield ? "prep" : "cook"} title={meal.recipeName} revision={revision}
      recipeId={meal.recipeId} recipeRevision={meal.revision} methodId={meal.methodId}
      minutes={minutes > 0 ? minutes : undefined} />}
    {prepHandoffHref && <a href={prepHandoffHref} target="_blank" rel="noreferrer">{t(strings.mealCalendar.reviewActivePrep)}</a>}
  </>;
  return <article id={mealId} tabIndex={-1} className="week-prep-meal">
    {overview ? <details className="week-prep-meal-overview">
      <summary>
        <span>
          <strong>{mealSlotLabel(meal.slotName)} · {meal.recipeName}</strong>
          <small>{shortTiming}{activeSource && <> · {t(copy.leftovers)}</>}
            {!pending && meal.batchYield && <> · {t(copy.batchTotal, { amount: meal.batchYield, unit: batchUnit })}</>}
            {locked && <> · {t(strings.week.locked)}</>}
          </small>
        </span>
      </summary>
      <div className="week-prep-meal-expanded">{detail}</div>
    </details> : detail}
  </article>;
}

function PrepSourceLink({ source, returnPath }: { source: PrepSlot; returnPath: string }) {
  return <Link className="underline" to={prepDayPath(source.date, returnPath)}>{sourceLabel(source)}</Link>;
}

function PrepSourceList({ sources, returnPath }: { sources: PrepSlot[]; returnPath: string }) {
  const remaining = sources.values();
  const list = new Intl.ListFormat(getCurrentLocale(), { type: "conjunction" }).formatToParts(sources.map(sourceLabel));
  return <>{list.map((part) => {
    if (part.type === "literal") return part.value;
    const source = remaining.next().value;
    return source && <PrepSourceLink key={sourceKey(source.date, source.slotName)} source={source} returnPath={returnPath} />;
  })}</>;
}

function PrepCosts({ workspaceId, revision, saved, fromDate, toDate }: { workspaceId: string; revision: bigint; saved: boolean; fromDate: string; toDate: string }) {
  const { t } = useTranslation();
  const summaryHeadingId = useId();
  const [result, setResult] = useState<{ key: string; lines: ShoppingLine[]; actualSpend?: ShoppingActualSpend }>();
  const key = [workspaceId, revision.toString(), fromDate, toDate].join("|");
  useEffect(() => {
    if (!saved || !workspaceId || !fromDate || !toDate) return;
    let mounted = true;
    void getShoppingPreview({ workspaceId, expectedRevision: revision, fromDate, toDate })
      .then(({ lines, actualSpend }) => { if (mounted) setResult({ key, lines, actualSpend }); })
      .catch(() => { if (mounted) setResult({ key, lines: [] }); });
    return () => { mounted = false; };
  }, [saved, workspaceId, revision, fromDate, toDate, key]);
  const current = saved && result?.key === key ? result : undefined;
  const lines = current?.lines ?? [];
  const actualSpend = current?.actualSpend;
  const groceryQuery = new URLSearchParams({ workspace: workspaceId, fromDate, toDate }).toString();
  return <section className="week-context-summary" aria-labelledby={summaryHeadingId}>
    <h2 id={summaryHeadingId}>{t(copy.checkoutAndPortionCost)}</h2>
    {lines.length || actualSpend ? <dl className="week-prep-costs">
      <div><dt>{t(copy.portionCost)}</dt><dd>{moneyCoverage(lines.map((line) => line.portionCost))}</dd></div>
      <div><dt>{t(copy.incrementalCheckout)}</dt><dd>{moneyCoverage(lines.map((line) => line.checkoutTotal))}</dd></div>
      <div><dt>{t(copy.actualSpend)}</dt><dd>{actualSpend ? actualSpendCoverage(actualSpend) : moneyCoverage(lines.map((line) => line.actualSpend))}</dd></div>
    </dl> : <p>{t(saved ? copy.unknownCosts : copy.saveForCosts)}</p>}
    <Link to={"/groceries?" + groceryQuery}>{t(copy.groceryQuantities)} <ArrowRight aria-hidden="true" /></Link>
  </section>;
}

function actualSpendCoverage(spend: ShoppingActualSpend) {
  const total = formatNumber(spend.totalLines);
  const known = formatNumber(spend.pricedLines);
  const [amount, currency] = spend.knownAmount.split(" ");
  if (!amount || !currency) {
    return spend.pricedLines > 0 ? i18n.t(copy.mixedSpendCoverage, { known, total })
      : i18n.t(copy.unknownCostCoverage, { total });
  }
  const digits = amount.split(".")[1]?.length ?? 0;
  const amounts = String(Number(amount)) === amount
    ? formatCurrency(Number(amount), currency, { currencyDisplay: "code", maximumFractionDigits: Math.max(digits, 3) })
    : spend.knownAmount;
  return i18n.t(copy.knownCostCoverage, { amounts, known, total });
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
  const total = formatNumber(values.length);
  if (known === 0) return i18n.t(copy.unknownCostCoverage, { total });
  const amounts = Array.from(totals, ([currency, amount]) =>
    formatCurrency(amount, currency, { currencyDisplay: "code" }));
  return i18n.t(copy.knownCostCoverage, {
    amounts: amounts.join(i18n.t(copy.costAmountSeparator)), known: formatNumber(known), total,
  });
}

export function PrepImpact({ changes }: { changes?: DayPrepImpact[] }) {
  const { t } = useTranslation();
  if (!changes?.length) return null;
  function timing(value: PrepTiming) {
    const missing = value.unknownMeals;
    const active = formatNumber(value.activeMinutes);
    const elapsed = formatNumber(value.elapsedMinutes);
    if (!missing) return t(copy.timing, { active, elapsed });
    if (value.activeMinutes === 0 && value.elapsedMinutes === 0) return t(copy.timeUnknown);
    return t(copy.partialTiming, { count: missing, missing: formatNumber(missing), active, elapsed });
  }
  return <div className="mt-2 text-sm text-app-foreground">
    <h4 className="font-medium">{t(copy.workloadChanges)}</h4>
    <ul className="mt-1 list-disc ps-5">{changes.map(({ date, before, after }) => <li key={date}>
      {t(copy.timingChange, { date: displayDate(date), before: timing(before), after: timing(after) })}
    </li>)}</ul>
  </div>;
}
