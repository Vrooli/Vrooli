import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { consumeInventoryBatchPortion, listInventoryBatches, listInventoryEvents, undoInventoryBatchPortion, type InventoryBatch, type InventoryEvent } from "../../api/inventory";
import { getCoverage } from "../../api/nutrition";
import { getPlan, getPreparedCoverage } from "../../api/planning";
import { ensureWorkspace } from "../../api/workspace";
import { formatShortDate, mealSlotLabel } from "../week/weekCopy";
import { preparedResidualAmount } from "../../lib/prepLinks";
import { localDateString } from "../../lib/dates";
import { PreparedEatingReview } from "./PreparedEatingReview";

const copy = strings.leftoverReview;
const prepared = strings.preparedShortfall;
const exactAmount = /^(\d+)(?:\.(\d+))?$/;

function portionText(covered: string, taken: string, cap: string) {
  const parts = [covered, taken, cap].map((amount) => exactAmount.exec(amount));
  if (parts.some((part) => part === null)) return "";
  const scale = Math.max(...parts.map((part) => part?.[2]?.length ?? 0));
  const [available = 0n, served = 0n, batch = 0n] = parts.map((part) => BigInt((part?.[1] ?? "") + (part?.[2] ?? "").padEnd(scale, "0")));
  const remaining = available - served;
  const amount = remaining < batch ? remaining : batch;
  if (amount <= 0n) return "";
  const digits = amount.toString().padStart(scale + 1, "0");
  if (scale === 0) return digits;
  const fraction = digits.slice(-scale).replace(/0+$/, "");
  return digits.slice(0, -scale) + (fraction ? "." + fraction : "");
}

export function LeftoverReview({ date, slot, returnPath }: { date: string; slot: string; returnPath: string }) {
  const { t } = useTranslation();
  const [loaded, setLoaded] = useState<Awaited<ReturnType<typeof load>>>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const prefix = ["plan-portion", date, encodeURIComponent(slot)].join(":");

  useEffect(() => {
    let current = true;
    void load(date, slot).then((result) => { if (current) setLoaded(result); })
      .catch(() => { if (current) setError(t(copy.loadError)); });
    return () => { current = false; };
  }, [date, slot, t]);

  const group = loaded?.group;
  const row = loaded?.row;
  const completions = new Map(loaded?.events.map((event) => [event.id, event]));
  const servings: { event: InventoryEvent; cycle: number }[] = [];
  let nextCycle = 0;
  for (let event = completions.get(`${prefix}:serve:${nextCycle}`); event; event = completions.get(`${prefix}:serve:${++nextCycle}`)) {
    if (!completions.has(`${prefix}:undo:${nextCycle}`)) servings.push({ event, cycle: nextCycle });
  }
  const latest = servings.at(-1);
  const backToWeek = returnPath.startsWith("/week") && returnPath.includes("#prepared-shortfall") ? returnPath
    : "/week?" + new URLSearchParams({ workspace: loaded?.workspaceId ?? "", date, start: date }).toString() + "#prepared-shortfall";
  const isShort = Number(row?.shortfall) > 0;
  const needsReview = Boolean(row?.canRepair && isShort);
  const canTake = !isShort && row?.state !== "unknown";
  const meal = loaded?.meal;
  const daily = loaded?.nutrition;
  const receipts = daily?.preparedIntakes.filter((receipt) => receipt.slotName === slot) ?? [];
  const hasUnlinkedIntake = daily?.mealIntakes.some((entry) => entry.slotName === slot);
  const choices = loaded && meal && row && canTake && daily && !hasUnlinkedIntake && date <= localDateString()
    ? loaded.batches.flatMap((batch, index) => {
      const reserved = portionText(row.covered, row.taken, batch.availableAmount);
      const maximum = portionText(meal.quantity ?? "", row.taken, reserved);
      return maximum ? [{ id: batch.id, maximum, position: index + 1 }] : [];
    }) : [];

  function displayPortion(amount: string, unit: string) {
    const isPortion = /^(serving|portion)s?$/i.test(unit);
    return isPortion ? t(Number(amount) === 1 ? strings.week.portionOne : strings.week.portionOther, { amount })
      : t(prepared.amount, { amount, unit });
  }

  async function changePortion(kind: "serve" | "undo", batch?: InventoryBatch) {
    if (!loaded || inFlight.current) return;
    const amount = kind === "undo" ? latest?.event.amount : batch && row && canTake && portionText(row.covered, row.taken, batch.availableAmount);
    const unit = kind === "undo" ? latest?.event.unit : batch?.unit;
    const batchId = kind === "undo" ? latest?.event.batchId : batch?.id;
    const recipeId = kind === "undo" ? latest?.event.recipeId : group?.recipeId;
    const cycle = kind === "undo" ? latest?.cycle : nextCycle;
    if (!amount || !batchId || !unit || cycle === undefined) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      const perform = kind === "undo" ? undoInventoryBatchPortion : consumeInventoryBatchPortion;
      await perform({ workspaceId: loaded.workspaceId, eventId: `${prefix}:${kind}:${cycle}`, batchId, amount, unit, recipeId });
      setLoaded(await load(date, slot));
    } catch {
      setError(t(copy.updateError));
      try { setLoaded(await load(date, slot)); } catch { setLoaded(undefined); }
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  async function retryLoad() {
    setError("");
    try { setLoaded(await load(date, slot)); } catch { setError(t(copy.loadError)); }
  }

  return <section className="groceries-page flex flex-col gap-6" aria-labelledby="leftover-review-heading">
    <header className="groceries-heading">
      <div><p>{formatShortDate(date)} · {mealSlotLabel(slot)}</p><h1 id="leftover-review-heading">{t(copy.heading)}</h1></div>
      <Link to={returnPath}>{t(copy.back)}</Link>
    </header>
    <article className="groceries-ledger-card leftover-batch-review space-y-3">
      {error && <p role="alert">{error}</p>}
      {!loaded && !error && <p role="status">{t(copy.loading)}</p>}
      {!loaded && error && <button className="week-quiet-button" type="button" onClick={() => void retryLoad()}>{t(strings.week.reviewLatest)}</button>}
      {latest && <div className="leftover-batch-status">
        <p role="status">{t(copy.taken, { amount: displayPortion(latest.event.amount, latest.event.unit) })}</p>
        <p>{t(copy.nutritionNote)}</p>
        <button className="week-quiet-button" type="button" disabled={busy} onClick={() => void changePortion("undo")}>{t(copy.undo)}</button>
      </div>}
      {loaded && !group && <p>{t(loaded.meal?.leftoverSourceDate ? copy.noBatches : copy.missingSource)}</p>}
      {group && row && <>
        <div>
          <h2>{group.recipeName}</h2>
          <p>{group.actual && Number.isFinite(Number(group.actual))
            ? t(prepared.donor, { meal: `${formatShortDate(group.source.date)} · ${mealSlotLabel(group.source.slotName)}`, actual: group.actual, planned: group.planned, unit: group.unit })
            : t(prepared.unknownDonor, { meal: `${formatShortDate(group.source.date)} · ${mealSlotLabel(group.source.slotName)}` })}</p>
          <p><strong>{row.state === "unknown" ? t(prepared.unknownCoverage) : t(prepared.coverage, { covered: row.covered, planned: row.planned })}</strong>
            {Number(row.taken) > 0 && <> · {t(prepared.served, { amount: row.taken })}</>}
            {Number(row.shortfall) > 0 && <> · <span className="text-app-danger">{t(prepared.short, { amount: row.shortfall })}</span></>}
            {loaded.residual && <> · <span className="text-app-danger">{t(prepared.unresolvedCount, { amount: loaded.residual })}</span></>}
          </p>
          {needsReview && <Link className="week-primary-button" to={backToWeek}>{t(prepared.review)}</Link>}
          {canTake && Number(group.available) > Number(row.covered) - Number(row.taken) && <p>{t(prepared.otherStock)}</p>}
        </div>
        {loaded.nutritionFailed && <p role="alert">{t(strings.preparedEating.readFailed)}</p>}
        <div className={receipts.length ? "prepared-correction-layout" : undefined}>
          {meal?.recipeRevision && <PreparedEatingReview
            workspaceId={loaded.workspaceId} date={date} slotName={slot} recipeId={meal.recipeId}
            recipeName={meal.recipeName} recipeRevision={meal.recipeRevision} planRevision={loaded.revision}
            choices={choices} receipts={receipts} disabled={busy}
            onRefresh={async () => { setLoaded(await load(date, slot)); }}
            onBusy={(value) => { inFlight.current = value; setBusy(value); }}
          />}
          {receipts.length > 0 && <aside className="prepared-correction-context">
            <h2>{t(strings.preparedEating.savedSummary)}</h2>
            {Number.isFinite(Number(group.available)) && <p>{t(strings.preparedEating.batchRemaining, {
              amount: displayPortion(group.available, group.unit),
            })}</p>}
            {date === localDateString() && <Link to={`/today?${new URLSearchParams({ workspace: loaded.workspaceId, scope: "recorded" })}#today-nutrition`}>
              {t(strings.preparedEating.recordedToday)}
            </Link>}
            <Link to={`/kitchen?${new URLSearchParams({ workspace: loaded.workspaceId })}`}>{t(strings.preparedEating.reviewStock)}</Link>
            {loaded.related.map(({ meal, amount }) => <p key={meal.date + ":" + meal.slotName}>
              <Link to={`/week?${new URLSearchParams({ workspace: loaded.workspaceId, date: meal.date, start: meal.date, view: "time-cost", range: "all" })}#prepared-shortfall`}>
                {formatShortDate(meal.date)} · {mealSlotLabel(meal.slotName)}
              </Link>
              <span className="text-app-danger">{t(prepared.unresolvedCount, { amount })}</span>
            </p>)}
          </aside>}
        </div>
        {loaded.batches.length > 0 && <ul aria-label={t(copy.sourceBatches)} className="leftover-batch-rows divide-y">
          {loaded.batches.map((batch) => {
            const amount = canTake ? portionText(row.covered, row.taken, batch.availableAmount) : "";
            return <li className="flex flex-wrap items-center justify-between gap-2 py-3" key={batch.id}>
              <span>{t(copy.batchAmounts, { available: displayPortion(batch.availableAmount, batch.unit), yield: displayPortion(batch.yieldAmount, batch.unit) })}</span>
              {amount && <button className="week-quiet-button" type="button" disabled={busy} onClick={() => void changePortion("serve", batch)}>
                {t(copy.take, { amount: displayPortion(amount, batch.unit) })}
              </button>}
            </li>;
          })}
        </ul>}
      </>}
    </article>
  </section>;
}

async function load(date: string, slot: string) {
  const workspace = await ensureWorkspace({ fresh: true });
  const scope = { workspaceId: workspace.id, fromDate: date, toDate: date };
  const [coverage, batches, events] = await Promise.all([
    getPreparedCoverage(scope, { fresh: true }),
    listInventoryBatches(workspace.id, { fresh: true }),
    listInventoryEvents(workspace.id, { fresh: true }),
  ]);
  const group = coverage.groups.find((entry) => entry.reservations.some((row) => row.meal.date === date && row.meal.slotName === slot));
  const row = group?.reservations.find((entry) => entry.meal.date === date && entry.meal.slotName === slot);
  const dates = [date, ...group?.reservations.map((entry) => entry.meal.date) ?? []].sort();
  const [plan, nutrition] = await Promise.all([
    getPlan({ ...scope, fromDate: dates[0] ?? date, toDate: dates.at(-1) ?? date }, { fresh: true }),
    group?.batchIds.length ? getCoverage({ ...scope, localDate: localDateString() }, { fresh: true })
      .then((days) => days[0]).catch(() => undefined) : undefined,
  ]);
  if (plan.draft.currentRevision !== coverage.revision) throw new Error("The saved meal changed while loading its reservation.");
  const meal = plan.draft.occurrences.find((item) => item.date === date && (item.slotName ?? "meal") === slot);
  const related = group?.reservations.flatMap(({ meal }) => {
    if (meal.date === date && meal.slotName === slot) return [];
    const amount = preparedResidualAmount(plan.draft, meal);
    return amount ? [{ meal, amount }] : [];
  }) ?? [];
  return {
    workspaceId: workspace.id, meal, group, row, events, related, revision: coverage.revision,
    nutrition, nutritionFailed: Boolean(group?.batchIds.length && !nutrition),
    residual: preparedResidualAmount(plan.draft, { date, slotName: slot }),
    batches: batches.filter((batch) => group?.batchIds.includes(batch.id)),
  };
}
