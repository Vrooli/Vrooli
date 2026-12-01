import { useState } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { ArrowRight, Check, Info } from "lucide-react";
import type { ShoppingLine } from "../../api/planning";
import { MealMediaFrame } from "../media/mealMedia";
import { PurchaseFields, type PurchaseEdit } from "./ShoppingList";
import { isOnHand, purchaseQuantityImpact } from "./shoppingLine";

type Meal = { id: string; name: string; revision: bigint };
type TripActionProps = {
  confirmed: boolean;
  onNewTrip: () => void;
  onPreview: () => void;
  onShop: () => void;
  canPreview: boolean;
  pending: boolean;
  enabled: boolean;
  reviewing: boolean;
};

export function TripActions({ confirmed, onNewTrip, onPreview, onShop, canPreview, pending, enabled, reviewing }: TripActionProps) {
  const { t } = useTranslation();
  if (!enabled) return null;
  if (confirmed) return <div className="groceries-trip-actions">
    <p role="status"><Check size={16} aria-hidden="true" /> {t(strings.groceries.tripConfirmed)}</p>
    <button className="groceries-quiet-button" type="button" onClick={onNewTrip}>{t(strings.groceries.newTrip)}</button>
  </div>;
  return <div className="groceries-trip-actions">
    {reviewing && !canPreview && !pending ? <>
      <button className="groceries-primary-button" type="button" onClick={onShop}><ArrowRight size={16} aria-hidden="true" /> {t(strings.groceries.startShopping)}</button>
      <button className="groceries-text-button" type="button" onClick={onPreview}>{t(strings.groceries.previewPurchase)}</button>
    </> : <button className="groceries-primary-button" type="button" onClick={onPreview}>
      <ArrowRight size={16} aria-hidden="true" /> {t(pending ? strings.groceries.resumePending : reviewing ? strings.groceries.previewPurchase : strings.groceries.reviewPurchases)}
    </button>}
  </div>;
}

function checkoutEstimate(lines: ShoppingLine[]): string | undefined {
  const amounts = lines.filter((line) => !isOnHand(line)).map((line) => /^(\d+)(?:\.(\d+))? ([A-Z]{3})$/.exec(line.checkoutTotal ?? ""));
  const currency = amounts[0]?.[3];
  if (!currency || amounts.some((amount) => amount?.[3] !== currency)) return;
  const scale = amounts.reduce((max, amount) => Math.max(max, amount?.[2]?.length ?? 0), 0);
  const scaled = amounts.reduce((sum, amount) => amount ? sum + BigInt(`${amount[1] ?? "0"}${(amount[2] ?? "").padEnd(scale, "0")}`) : sum, 0n);
  const digits = scaled.toString().padStart(scale + 1, "0");
  return `${scale > 0 ? `${digits.slice(0, -scale)}.${digits.slice(-scale)}` : digits} ${currency}`;
}

export function ShoppingSummary({ meals, lines, actions, compact }: {
  meals: Meal[];
  lines: ShoppingLine[];
  actions: TripActionProps;
  compact: boolean;
}) {
  const { t } = useTranslation();
  const meal = meals[0];
  const estimate = checkoutEstimate(lines);
  const details = <>
    {meals.length > 0 && <ul aria-label={t(strings.groceries.contributors)}>
      {meals.slice(0, 3).map((item) => <li key={item.id}>{item.name}</li>)}
    </ul>}
    {meals.length > 3 && <details className="groceries-extra-meals">
      <summary>{t(strings.groceries.moreMeals, { count: meals.length - 3 })}</summary>
      <ul>{meals.slice(3).map((item) => <li key={item.id}>{item.name}</li>)}</ul>
    </details>}
    {!meals.length && <p>{t(strings.groceries.noContributors)}</p>}
    <dl>
      <div><dt>{t(strings.groceries.checkoutEstimate)}</dt><dd>{estimate ?? t(strings.groceries.notRecorded)}</dd></div>
    </dl>
    {!estimate && <p>{t(strings.groceries.addPrices)}</p>}
  </>;
  if (compact) return <details className="groceries-summary groceries-summary-compact">
    <summary>{t(strings.groceries.mealsAndCheckout)}</summary>{details}
  </details>;

  return <aside className="groceries-summary" aria-labelledby="groceries-summary-heading">
    {meal && <MealMediaFrame recipeId={meal.id} recipeRevision={Number(meal.revision)} label={meal.name}
      className="groceries-meal-art" fallbackText={t(strings.groceries.noMealPhoto, { meal: meal.name })} showOnlyWhenAvailable />}
    <h2 id="groceries-summary-heading">{t(strings.groceries.plannedMeals)}</h2>
    {details}
    <TripActions {...actions} />
  </aside>;
}

type PurchaseRow = PurchaseEdit & { key: string; label: string; line?: ShoppingLine };

export function PurchaseRecovery({ rows, stored, receiptCheck, working, online, onLookup, onRetry, onBack }: {
  rows: PurchaseRow[];
  stored: boolean;
  receiptCheck: "unchecked" | "missing" | "conflict";
  working: boolean;
  online: boolean;
  onLookup: () => void;
  onRetry: () => void;
  onBack: () => void;
}) {
  const { t } = useTranslation();
  const copy = strings.groceries;
  return <section className="groceries-purchase-preview" aria-label={t(copy.retainedPurchase)} aria-busy={working}>
    <div className="groceries-context groceries-recovery-notice">
      <Info size={17} aria-hidden="true" />
      <div><strong>{t(copy.unresolved)}</strong>
        <p>{t(copy.pendingReview, { storageStatus: t(stored ? copy.pendingStored : copy.pendingNotStored) })}</p></div>
    </div>
    <div className="groceries-purchase-columns">
      <article className="groceries-purchase-entry groceries-retained-purchase">
        <h2>{t(copy.retainedPurchase)}</h2>
        <dl>{rows.map((row) => <div key={row.key}>
          <dt>{row.label}</dt>
          <dd>{row.omitted ? t(copy.omitted) : `${row.amount} ${row.unit}`}</dd>
          <dd>{t(copy.actualPriceValue, { price: row.price && !row.omitted ? row.price : t(copy.notRecorded) })}</dd>
        </div>)}</dl>
      </article>
      <aside className="groceries-summary groceries-recovery-summary">
        <h2>{t(copy.findReceipt)}</h2>
        <p>{t(copy.findReceiptBody)}</p>
        {receiptCheck === "missing" && <p role="status">{t(copy.missingReceipt)}</p>}
        {receiptCheck === "conflict" && <p role="alert">{t(copy.conflictingReceipt)}</p>}
        {!online && <p>{t(copy.reconnect)}</p>}
        <div className="groceries-trip-actions">
          <button className="groceries-primary-button" type="button" disabled={working || !online} onClick={receiptCheck === "missing" ? onRetry : onLookup}>
            {t(working ? copy.saving : receiptCheck === "missing" ? copy.retryExact : copy.lookupReceipt)}
          </button>
          <button className="groceries-quiet-button" type="button" disabled={working} onClick={onBack}>{t(copy.keepPending)}</button>
        </div>
      </aside>
    </div>
  </section>;
}

export function PurchaseReview({ rows, draftText, requiresLiveReview, draftConflict, updatedList, working, online, onEdit, onBack, onConfirm, onReview, onDiscard, onRemoveDraftLine }: {
  rows: PurchaseRow[];
  draftText?: string;
  requiresLiveReview: boolean;
  draftConflict: boolean;
  updatedList?: string;
  working: boolean;
  online: boolean;
  onEdit: (line: ShoppingLine, patch: Partial<PurchaseEdit>) => void;
  onBack: () => void;
  onConfirm: () => void;
  onReview: () => void;
  onDiscard: () => void;
  onRemoveDraftLine: (key: string) => void;
}) {
  const { t } = useTranslation();
  const reviewed = rows.filter((row) => row.amount.trim() || row.omitted);
  const entries = reviewed.filter((row) => !row.omitted);
  const manualCount = entries.filter((row) => row.key.startsWith("manual:")).length;
  const partialStockEffect = entries.length === 0 || entries.length > manualCount;
  const ready = reviewed.length > 0 && entries.every((row) => row.unit.trim());
  const [shown, setShown] = useState(() => new Set(rows.filter((row) => row.line?.checked || row.amount || row.omitted).map((row) => row.key)));
  const visibleRows = rows.filter((row) => shown.has(row.key) || row.amount || row.price || row.omitted);
  const visibleKeys = new Set(visibleRows.map(({ key }) => key));
  const otherRows = rows.filter((row) => !visibleKeys.has(row.key));
  function purchaseEntry(row: PurchaseRow) {
    const line = row.line;
    const impact = line && !row.omitted ? purchaseQuantityImpact(line, row.amount, row.unit) : undefined;
    return <article className="groceries-purchase-entry" key={row.key}>
      <h2>{row.label}</h2>
      {line && <p>{line.missing === "unknown" || !line.missing ? t(strings.groceries.unknownRemaining) : t(strings.groceries.needBeforeConfirmation, { quantity: line.missing })}</p>}
      {line && <PurchaseFields label={row.label} edit={row} locked={working} unitLocked={line.manual} onEdit={(patch) => onEdit(line, patch)} />}
      {row.omitted && <p>{t(strings.groceries.omitted)}</p>}
      {!line && !row.omitted && <p>{row.amount} {row.unit}</p>}
      {impact?.differentUnit && <p>{t(strings.groceries.differentUnit)}</p>}
      {impact && !impact.differentUnit && (impact.after || impact.remaining) && <dl className="groceries-entry-impact">
        {impact.after && <div><dt>{t(strings.groceries.estimatedStock)}</dt><dd>{impact.after}</dd></div>}
        {impact.remaining && <div><dt>{t(strings.groceries.stillToAcquire)}</dt><dd>{impact.remaining}</dd></div>}
      </dl>}
      {(row.amount || row.price || row.omitted) && <small>{t(strings.groceries.actualPriceValue, { price: row.price && !row.omitted ? row.price : t(strings.groceries.notRecorded) })}</small>}
      {draftConflict && !line && <button className="groceries-quiet-button" type="button" disabled={working} onClick={() => onRemoveDraftLine(row.key)}>
        {t(strings.groceries.removeDraftRow, { item: row.label })}
      </button>}
    </article>;
  }
  return <section className="groceries-purchase-preview" aria-label={t(strings.groceries.previewRegion)}>
    <div className="groceries-context">
      <Info size={17} aria-hidden="true" />
      <div><strong>{t(strings.groceries.recordActuals)}</strong>
        <p>{t(strings.groceries.recordActualsBody)}</p></div>
    </div>
    {draftText && <p className="groceries-feedback" role="status">{draftText}</p>}
    {updatedList && <p className="groceries-feedback" role="status">{updatedList}</p>}
    {draftConflict && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(strings.groceries.purchaseRowsChanged)}</p>}
    <div className="groceries-purchase-columns">
      <div className="groceries-purchase-entries">
        {visibleRows.map(purchaseEntry)}
        {otherRows.length > 0 && <label className="groceries-more-purchases">
          {t(strings.groceries.addPurchaseItem)}
          <select value="" onChange={(event) => {
            const key = event.target.value;
            if (key) setShown((current) => new Set(current).add(key));
          }}>
            <option value="">{t(strings.groceries.choosePurchaseItem)}</option>
            {otherRows.map((row) => <option value={row.key} key={row.key}>{row.label}</option>)}
          </select>
        </label>}
      </div>
      <aside className="groceries-summary groceries-purchase-summary">
        <h2>{t(strings.groceries.afterConfirmation)}</h2>
        {reviewed.length > 0 ? <dl>
          <div><dt>{t(strings.groceries.stockAdditions)}</dt><dd>{entries.length - manualCount}</dd></div>
          <div><dt>{t(strings.groceries.markedOmitted)}</dt><dd>{reviewed.length - entries.length}</dd></div>
          <div><dt>{t(strings.groceries.stayOnList)}</dt><dd>{rows.length - reviewed.length}</dd></div>
        </dl> : <p>{t(strings.groceries.enterQuantity)}</p>}
        {manualCount > 0 && <div><p>{t(strings.manualGroceries.purchaseCount, { count: manualCount })}</p><p>{t(strings.manualGroceries.purchaseEffect)}</p></div>}
        {partialStockEffect && <p>{t(strings.groceries.stockEffect)}</p>}
        {!online && <p>{t(strings.groceries.reconnect)}</p>}
        <div className="groceries-trip-actions">
          {requiresLiveReview && online
            ? <button className="groceries-primary-button" type="button" disabled={working || !reviewed.length} onClick={onReview}>{t(working ? strings.actualDrafts.checking : strings.groceries.reviewLivePurchaseList)}</button>
            : <button className="groceries-primary-button" type="button" disabled={!ready || working || !online || draftConflict} onClick={onConfirm}>
              <Check size={16} aria-hidden="true" /> {t(working ? strings.groceries.saving : strings.groceries.recordPurchase)}
            </button>}
          <button className="groceries-quiet-button" type="button" disabled={working} onClick={onBack}>{t(strings.groceries.backToReview)}</button>
          {draftText && <button className="groceries-quiet-button" type="button" disabled={working} onClick={onDiscard}>{t(strings.actualDrafts.discard)}</button>}
        </div>
      </aside>
    </div>
  </section>;
}
