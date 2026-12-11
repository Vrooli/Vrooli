import { Check, PackageCheck } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import type { BatchStockChange, InventoryBatch } from "../../api/inventory";
import { PreparationCostText } from "../cost/PreparationCostText";
import { getPreparedCoverage, type PreparedCoverageGroup } from "../../api/planning";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { localDateString } from "../../lib/dates";
import { leftoverReviewPath } from "../../lib/prepLinks";
import { mealSlotLabel } from "../week/weekCopy";
import { isValidYield, servingUnitForAmount } from "./methodGraph";
import { normalizeQuantity } from "../offline/actualDrafts";
import type { PreparationReview } from "./useBatchPreparation";
import "./cook-batch-review.css";

export type RawIngredient = { label: string; itemId: string; amount: string; unit: string };

type BatchReviewProps = {
  ingredients: RawIngredient[];
  amounts: string[];
  yieldField: ReactNode;
  canRecord: boolean;
  isPlanned: boolean;
  online: boolean;
  pendingReceipt: boolean;
  review: PreparationReview;
  saving: boolean;
  onAmount: (index: number, amount: string) => void;
  onConfirm: () => void;
  onRefresh: () => void;
};

export function CookBatchReview({ ingredients, amounts, yieldField, canRecord, isPlanned, online, pendingReceipt, review, saving, onAmount, onConfirm, onRefresh }: BatchReviewProps) {
  const { t } = useTranslation();
  const copy = strings.cook;
  const invalidAmounts = amounts.some((amount) => amount.trim() && !isValidYield(amount));
  const impact = review.status === "ready" && !pendingReceipt ? review.preview : undefined;
  const group = impact?.coverage;
  const shortfall = group && isValidYield(group.shortfall);
  const affected = shortfall
    ? group.reservations.find(({ meal, shortfall: amount }) => isValidYield(amount) && (meal.date !== group.source.date || meal.slotName !== group.source.slotName))
      ?? group.reservations.find(({ shortfall: amount }) => isValidYield(amount))
    : undefined;
  const recordLabel = pendingReceipt ? t(copy.checkBatch)
    : affected ? t(copy.recordBatchReview, { slot: `${formatDate(new Date(affected.meal.date + "T12:00:00Z"), { weekday: "long", timeZone: "UTC" })} ${mealSlotLabel(affected.meal.slotName)}` })
      : t(copy.recordBatch);

  return <div className="cook-batch-layout">
    <section className="recipe-panel cook-batch-record" aria-labelledby="cook-batch-record">
      <h2 id="cook-batch-record">{t(copy.actualBatch)}</h2>
      {yieldField}
      {impact && !impact.alreadyRecorded && <RawStockProjection changes={impact.stockChanges} ingredients={ingredients} />}
      {ingredients.length > 0 && <fieldset className="cook-raw-use" disabled={saving || pendingReceipt}>
        <legend>{t(copy.rawUse)}</legend>
        <p>{t(copy.rawReview)}</p>
        <ul>{ingredients.map(({ label, itemId, unit, amount: planned }, index) => {
          const amount = amounts[index] ?? "";
          const valid = !amount.trim() || isValidYield(amount);
          const canDeduct = Boolean(itemId && unit);
          const hint = !canDeduct ? t(copy.rawMissingBasis)
            : !amount.trim() ? t(planned ? copy.rawOmitted : copy.rawUnmeasured)
              : planned ? t(copy.rawPlanned, { amount: planned, unit }) : t(copy.rawPlannedUnknown);
          const hintId = `cook-raw-hint-${index}`;
          return <li key={`${itemId}:${index}`} className="cook-raw-row">
            <div>
              {canDeduct ? <label htmlFor={`cook-raw-${index}`}>{label}</label> : <strong>{label || t(copy.rawUnknownIngredient)}</strong>}
              <p id={hintId} className={valid ? undefined : "recipe-warning"}>{valid ? hint : t(strings.recipe.positiveYield)}</p>
            </div>
            {canDeduct && <div className="cook-raw-amount">
              <input id={`cook-raw-${index}`} className="recipe-control recipe-yield" aria-invalid={!valid}
                aria-describedby={`cook-raw-unit-${index} ${hintId}`} inputMode="decimal" maxLength={64} value={amount} onChange={(event) => onAmount(index, event.target.value)} />
              <span id={`cook-raw-unit-${index}`}>{unit}</span>
            </div>}
          </li>;
        })}</ul>
      </fieldset>}
    </section>
    <section className="cook-batch-confirm" aria-labelledby="cook-batch-confirm">
      <PackageCheck size={22} aria-hidden="true" />
      <h2 id="cook-batch-confirm" className={shortfall ? "recipe-warning" : undefined}>{shortfall
        ? t(copy.projectedShortfall, { amount: group.shortfall, unit: servingUnitForAmount(group.unit, group.shortfall) })
        : t(copy.batchConfirmation)}</h2>
      {group && /^\d+(?:\.\d+)?$/.test(group.shortfall) && <>
        {shortfall && <p>{t(copy.projectedShortfallDescription)}</p>}
        <PreparedReservationList group={group} />
      </>}
      {impact && isPlanned && (!group || group.shortfall === "unknown") && <p>{t(copy.projectedReservationsUnknown)}</p>}
      {impact?.alreadyRecorded && <p role="status">{t(copy.batchAlreadyRecorded)}</p>}
      {!online && <p>{t(copy.stockPreviewOffline)}</p>}
      {!pendingReceipt && review.status === "loading" && <p role="status">{t(copy.stockPreviewLoading)}</p>}
      {(review.status === "failed" || review.status === "stale") && !pendingReceipt && <>
        <p role="alert">{t(review.status === "stale" ? copy.stockPreviewStale : copy.stockPreviewFailed)}</p>
        <button type="button" className="recipe-control" disabled={!online || saving} onClick={onRefresh}>{t(copy.refreshStockPreview)}</button>
      </>}
      {impact?.preparationCost && <dl className="cook-batch-costs">
        <div><dt>{t(strings.preparationCost.review)}</dt><dd><PreparationCostText cost={impact.preparationCost} /></dd></div>
      </dl>}
      <p>{t(copy.batchConfirmationDescription)}</p>
      {pendingReceipt && <p role="status">{t(copy.batchReceiptPending)}</p>}
      <button type="button" className="recipe-control recipe-primary" disabled={saving || !canRecord || invalidAmounts}
        data-testid="cook-record-batch"
        onClick={onConfirm}>{saving ? t(copy.updatingStock) : recordLabel}</button>
    </section>
  </div>;
}

function RawStockProjection({ changes, ingredients }: { changes: BatchStockChange[]; ingredients: RawIngredient[] }) {
  const { t } = useTranslation();
  const copy = strings.cook;
  function quantity(amount: string, unit: string) {
    return /^-?\d+(?:\.\d+)?$/.test(amount)
      ? t(strings.kitchen.quantityWithUnit, { amount, unit }) : t(copy.stockAmountUnknown);
  }
  const positions = new Map(ingredients.map(({ itemId }, index) => [itemId, index]));
  const [first, ...other] = [...changes].sort((a, b) => (positions.get(a.itemId) ?? ingredients.length) - (positions.get(b.itemId) ?? ingredients.length));
  function stockRow({ itemId, unit, beforeAmount, usedAmount, afterAmount }: BatchStockChange) {
    const item = ingredients.find((ingredient) => ingredient.itemId === itemId);
    return <li key={itemId + "\0" + unit}>
      <strong>{item?.label || itemId}</strong>
      <dl className="cook-stock-delta">
        <div><dt>{t(copy.stockBefore)}</dt><dd>{quantity(beforeAmount, unit)}</dd></div>
        <div><dt>{t(copy.stockUsed)}</dt><dd>{quantity(usedAmount, unit)}</dd></div>
        <div><dt>{t(copy.stockAfter)}</dt><dd className={Number(afterAmount) < 0 ? "recipe-warning" : undefined}>{quantity(afterAmount, unit)}</dd></div>
      </dl>
    </li>;
  }
  return <section className="cook-stock-projection" aria-labelledby="cook-stock-projection">
    <h3 id="cook-stock-projection">{t(copy.stockProjection)}</h3>
    {first ? <ul>{stockRow(first)}</ul> : <p>{t(copy.stockNoRawUse)}</p>}
    {other.length > 0 && <details><summary>{t(copy.otherRawStock)}</summary><ul>{other.map(stockRow)}</ul></details>}
  </section>;
}

function PreparedReservationList({ group }: { group: PreparedCoverageGroup }) {
  const { t } = useTranslation();
  const copy = strings.cook;
  return <dl className="cook-prepared-reservations">
    {group.reservations.map((reservation) => {
      const { date, slotName } = reservation.meal;
      const day = formatDate(new Date(date + "T12:00:00Z"), { weekday: "long", timeZone: "UTC" });
      const hasShortfall = isValidYield(reservation.shortfall);
      return <div key={date + "\0" + slotName}>
        <dt>{day} · {mealSlotLabel(slotName)}</dt>
        <dd className={hasShortfall ? "recipe-warning" : undefined}>{t(hasShortfall ? copy.reservationShort : copy.reservationCovered, {
          covered: reservation.covered, planned: reservation.planned, unit: servingUnitForAmount(group.unit, reservation.planned), shortfall: reservation.shortfall,
        })}</dd>
      </div>;
    })}
  </dl>;
}

export function CookBatchReceipt({ batch, focus, workspaceId, sourceDate, online, recordedYield }: {
  batch: InventoryBatch; focus: boolean; workspaceId: string; sourceDate?: string; online: boolean; recordedYield?: string;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  const quantity = (amount: string) => t(strings.kitchen.quantityWithUnit, {
    amount, unit: servingUnitForAmount(batch.unit, amount),
  });
  useEffect(() => {
    if (focus) heading.current?.focus();
  }, [focus]);
  return <div className="cook-batch-layout">
    <section className="recipe-panel cook-batch-record cook-batch-receipt" data-testid={selectors.cookActions.batchReceipt} aria-labelledby="cook-batch-receipt">
      <Check size={22} aria-hidden="true" />
      <h2 id="cook-batch-receipt" ref={heading} tabIndex={-1}>{t(strings.cook.batchRecorded)}</h2>
      <dl className="cook-batch-totals">
        <div><dt>{t(strings.cook.measuredOutput)}</dt><dd>{quantity(batch.yieldAmount)}</dd></div>
        <div><dt>{t(strings.cook.availableStock)}</dt><dd>{quantity(batch.availableAmount)}</dd></div>
      </dl>
      {recordedYield && isValidYield(recordedYield) && normalizeQuantity(recordedYield) !== normalizeQuantity(batch.yieldAmount) && <p className="cook-correction-evidence" role="note">
        {t(strings.cook.originalRecordedYield, { amount: recordedYield, unit: servingUnitForAmount(batch.unit, recordedYield) })}
      </p>}
      <dl className="cook-batch-costs">
        <div><dt>{t(strings.preparationCost.batch)}</dt><dd><PreparationCostText cost={batch.preparationCost} /></dd></div>
        {batch.costPerServing?.knownAmount && batch.costPerServing.pricedIngredients === batch.costPerServing.totalIngredients && <div>
          <dt>{t(strings.preparationCost.perUnit, { unit: servingUnitForAmount(batch.unit, "1") })}</dt>
          <dd><PreparationCostText cost={batch.costPerServing} /></dd>
        </div>}
      </dl>
    </section>
    {sourceDate && <CookPreparedCoverage batchId={batch.id} workspaceId={workspaceId} sourceDate={sourceDate} online={online} />}
  </div>;
}

function CookPreparedCoverage({ batchId, workspaceId, sourceDate, online }: {
  batchId: string; workspaceId: string; sourceDate: string; online: boolean;
}) {
  const { t } = useTranslation();
  const copy = strings.cook;
  const [coverage, setCoverage] = useState<PreparedCoverageGroup | "loading" | "unavailable">("loading");
  useEffect(() => {
    if (!online) return;
    let active = true;
    setCoverage("loading");
    getPreparedCoverage({ workspaceId, fromDate: sourceDate, toDate: sourceDate }, { fresh: true })
      .then(({ groups }) => {
        if (active) setCoverage(groups.find((group) => group.batchIds.includes(batchId)) ?? "unavailable");
      })
      .catch(() => { if (active) setCoverage("unavailable"); });
    return () => { active = false; };
  }, [batchId, online, sourceDate, workspaceId]);

  const group = online && typeof coverage !== "string" ? coverage : undefined;
  const shortfall = group && isValidYield(group.shortfall);
  const affected = group?.reservations.find(({ canRepair, shortfall }) => canRepair && isValidYield(shortfall))
    ?? group?.reservations.find(({ shortfall }) => isValidYield(shortfall));
  const focusDate = affected?.meal.date ?? sourceDate;
  const end = new Date(sourceDate + "T12:00:00");
  end.setDate(end.getDate() + 6);
  const weekStart = focusDate <= localDateString(end) ? sourceDate : focusDate;
  const params = new URLSearchParams({ workspace: workspaceId, start: weekStart, date: focusDate, view: "time-cost", range: "all" });
  const weekHref = `/week?${params}#prepared-shortfall`;
  const todayHref = `/today?${new URLSearchParams({ workspace: workspaceId })}`;

  return <section className="cook-batch-confirm" aria-labelledby="cook-prepared-heading">
    <h2 id="cook-prepared-heading" className={shortfall ? "recipe-warning" : undefined}>{shortfall
      ? t(copy.futureShortfall, { amount: group.shortfall, unit: servingUnitForAmount(group.unit, group.shortfall) }) : t(copy.viewWeekReservations)}</h2>
    {!group || !/^\d+(?:\.\d+)?$/.test(group.shortfall)
      ? <p role="status">{t(online && coverage === "loading" ? copy.futureCoveragePending : copy.futureCoverageUnknown)}</p>
      : <>
        {shortfall && <p>{t(copy.futureShortfallDescription)}</p>}
        <PreparedReservationList group={group} />
      </>}
    <Link className="recipe-control recipe-primary" to={weekHref}>{t(shortfall ? copy.reviewShortfall : copy.viewWeekReservations)}</Link>
    {group && sourceDate <= localDateString() && <Link className="recipe-control recipe-quiet" to={leftoverReviewPath(group.source, todayHref, workspaceId)}>
      {t(strings.preparedEating.record)}
    </Link>}
  </section>;
}
