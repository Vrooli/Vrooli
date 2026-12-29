import { useState, type ReactNode } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { ArrowRight, Check, Info, ShoppingCart } from "lucide-react";
import type { ShoppingLine, ShoppingPreparation } from "../../api/planning";
import { normalizeQuantity } from "../offline/actualDrafts";
import { MealMediaFrame } from "../media/mealMedia";
import { PurchaseFields, type PurchaseEdit } from "./ShoppingList";
import { ShoppingPreparations } from "./ShoppingPreparations";
import { checkoutEstimate, formatShoppingQuantity, purchaseQuantityImpact } from "./shoppingLine";
import "./purchaseReview.css";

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
    <p data-testid={selectors.groceriesActions.tripConfirmed} role="status"><Check size={16} aria-hidden="true" /> {t(strings.groceries.tripConfirmed)}</p>
    <button className="groceries-quiet-button" type="button" onClick={onNewTrip}>{t(strings.groceries.newTrip)}</button>
  </div>;
  return <div className="groceries-trip-actions">
    {reviewing && !canPreview && !pending ? <>
      <button data-testid={selectors.groceriesActions.startShopping} className="groceries-primary-button" type="button" onClick={onShop}><ShoppingCart size={16} aria-hidden="true" /> {t(strings.groceries.startShopping)}</button>
      <button data-testid={selectors.groceriesActions.previewPurchase} className="groceries-text-button" type="button" onClick={onPreview}>{t(strings.groceries.previewPurchase)}</button>
    </> : <button data-testid={selectors.groceriesActions.previewPurchase} className="groceries-primary-button" type="button" onClick={onPreview}>
      <ArrowRight size={16} aria-hidden="true" /> {t(pending ? strings.groceries.resumePending : reviewing ? strings.groceries.previewPurchase : strings.groceries.reviewPurchases)}
    </button>}
  </div>;
}

export function ShoppingSummary({ workspaceId, meals, preparations, lines, actions, compact, calendarHref, changes }: {
  workspaceId: string;
  meals: Meal[];
  preparations: ShoppingPreparation[];
  lines: ShoppingLine[];
  actions: TripActionProps;
  compact: boolean;
  calendarHref?: string;
  changes?: ReactNode;
}) {
  const { t } = useTranslation();
  const meal = meals[0];
  const estimate = checkoutEstimate(lines);
  const mealNames = <>
    {meals.length > 0 && <ul aria-label={t(strings.groceries.contributors)}>
      {meals.slice(0, 3).map((item) => <li key={item.id}>{item.name}</li>)}
    </ul>}
    {meals.length > 3 && <details className="groceries-extra-meals">
      <summary>{t(strings.groceries.moreMeals, { count: meals.length - 3 })}</summary>
      <ul>{meals.slice(3).map((item) => <li key={item.id}>{item.name}</li>)}</ul>
    </details>}
    {!meals.length && <p>{t(strings.groceries.noContributors)}</p>}
  </>;
  const trip = <section className="groceries-trip card" aria-label={t(strings.groceries.checkoutEstimate)}>
    <div className="groceries-trip-total">
      <div><span>{t(strings.groceries.checkoutEstimate)}</span>
        <strong data-priced={Boolean(estimate)}>{estimate ?? t(strings.groceries.notRecorded)}</strong>
      </div>
      {calendarHref && <a href={calendarHref} target="_blank" rel="noreferrer">{t(strings.mealCalendar.scheduleShopping)}</a>}
    </div>
    {!estimate && <p>{t(strings.groceries.addPrices)}</p>}
    {!compact && <TripActions {...actions} />}
    {changes}
  </section>;
  if (compact) return <div className="groceries-trip-stack">
    {trip}
    <details className="groceries-summary groceries-summary-compact">
      <summary>{t(strings.groceries.mealsAndCheckout)}</summary>
      {preparations.length > 0 ? <ShoppingPreparations workspaceId={workspaceId} preparations={preparations} compact /> : mealNames}
    </details>
  </div>;

  return <div className="groceries-trip-stack">
    {trip}
    <aside className="groceries-summary" aria-labelledby="groceries-summary-heading">
    {preparations.length > 0 ? <ShoppingPreparations workspaceId={workspaceId} preparations={preparations} compact={false} /> : <>
      {meal && <MealMediaFrame workspaceId={workspaceId} recipeId={meal.id} recipeRevision={Number(meal.revision)} label={meal.name}
        className="groceries-meal-art" fallbackText={t(strings.groceries.noMealPhoto, { meal: meal.name })} showOnlyWhenAvailable />}
      <h2 id="groceries-summary-heading">{t(strings.groceries.plannedMeals)}</h2>
      {mealNames}
    </>}
    </aside>
  </div>;
}

type PurchaseRow = PurchaseEdit & { key: string; label: string; line?: ShoppingLine };

function reviewPickup(row: PurchaseRow) {
  const pickup = row.line?.pickup;
  return pickup?.id === row.pickupId ? pickup : undefined;
}

function isManualPurchase(row: PurchaseRow) {
  return row.line?.manual || row.key.startsWith("manual:");
}

function updatesStock(row: PurchaseRow) {
  return row.line && !isManualPurchase(row) && !row.purchaseOnly && (!row.pickupId || reviewPickup(row)?.stockCompatible);
}

export function PurchaseRecovery({ rows, stockBefore, stored, receiptCheck, working, online, onLookup, onRetry, onBack }: {
  rows: PurchaseRow[];
  stockBefore?: Readonly<Record<string, string>>;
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
  const recovery = strings.purchaseRecovery;
  const savedStock = rows.filter(({ key }) => stockBefore?.[key]);
  return <section className="groceries-purchase-preview" aria-label={t(copy.retainedPurchase)} aria-busy={working}>
    <div className="groceries-context groceries-recovery-notice">
      <Info size={17} aria-hidden="true" />
      <div><strong>{t(copy.unresolved)}</strong>
        <p>{t(copy.pendingReview, { storageStatus: t(stored ? copy.pendingStored : copy.pendingNotStored) })}</p></div>
    </div>
    <div className="groceries-purchase-columns">
      <article className="groceries-purchase-entry groceries-retained-purchase">
        <h2>{t(copy.retainedPurchase)}</h2>
        <dl>
          {rows.map((row) => <div key={row.key}>
            <dt>{row.label}</dt>
            <dd>{row.omitted ? t(copy.omitted) : formatShoppingQuantity(`${row.amount} ${row.unit}`)}</dd>
            <dd>{t(copy.actualPriceValue, { price: row.price && !row.omitted ? row.price : t(copy.notRecorded) })}</dd>
          </div>)}
          {savedStock.map((row) => <div key={`stock:${row.key}`}>
            <dt>{t(savedStock.length === 1 ? recovery.stockBefore : recovery.itemStockBefore, { item: row.label })}</dt>
            <dd>{formatShoppingQuantity(stockBefore?.[row.key] ?? "")}</dd>
            <dd>{t(recovery.asReviewed)}</dd>
          </div>)}
          <div>
            <dt>{t(recovery.attempt)}</dt>
            <dd>{t(receiptCheck === "missing" ? recovery.noReceipt : receiptCheck === "conflict" ? recovery.mismatched : recovery.unverified)}</dd>
            <dd>{t(recovery.samePurchase)}</dd>
          </div>
        </dl>
      </article>
      <aside className="groceries-summary groceries-recovery-summary">
        <h2>{t(copy.findReceipt)}</h2>
        <p>{t(copy.findReceiptBody)}</p>
        {receiptCheck === "missing" && <p role="status">{t(copy.missingReceipt)}</p>}
        {receiptCheck === "conflict" && <p role="alert">{t(copy.conflictingReceipt)}</p>}
        {!online && <p>{t(copy.reconnect)}</p>}
      </aside>
      <div className="groceries-trip-actions groceries-recovery-actions">
        <button className="groceries-primary-button" type="button" disabled={working || !online} onClick={receiptCheck === "missing" ? onRetry : onLookup}>
          {t(working ? copy.saving : receiptCheck === "missing" ? copy.retryExact : copy.lookupReceipt)}
        </button>
        <button className="groceries-quiet-button" type="button" disabled={working} onClick={onBack}>{t(copy.keepPending)}</button>
      </div>
    </div>
  </section>;
}

function PickupUnitCorrection({ line, working, onSave }: {
  line: ShoppingLine;
  working: boolean;
  onSave: (line: ShoppingLine, amount: string) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const copy = strings.purchasePreview;
  const [amount, setAmount] = useState("");
  const normalized = normalizeQuantity(amount.trim());
  const validAmount = normalized && normalized !== "0";
  const weight = /^(?:mg|g|kg|oz|lb)$/.test(line.pickupUnit ?? "");
  return <details className="purchase-review-measurement">
    <summary>{t(weight ? copy.enterWeight : copy.enterMeasurement)}</summary>
    <form onSubmit={(event) => {
      event.preventDefault();
      if (validAmount && !working) {
        const active = document.activeElement;
        const heading = event.currentTarget.closest("article")?.querySelector("h2");
        void onSave(line, normalized).then((saved) => {
          if (saved && (document.activeElement === active || document.activeElement === document.body)) heading?.focus();
        });
      }
    }}>
      <label>{t(weight ? copy.weightLabel : copy.measurementLabel, { unit: line.pickupUnit })}
        <input inputMode="decimal" maxLength={64} value={amount} disabled={working}
          aria-invalid={Boolean(amount && !validAmount)} onChange={(event) => setAmount(event.target.value)} />
      </label>
      <button className="groceries-quiet-button" disabled={!validAmount || working} type="submit">{t(copy.useMeasurement)}</button>
    </form>
  </details>;
}

export function PurchaseReview({ rows, draftText, requiresLiveReview, draftConflict, updatedList, working, online, onEdit, onResolvePickup, onRestagePickup, onBack, onConfirm, onReview, onDiscard, onRemoveDraftLine }: {
  rows: PurchaseRow[];
  draftText?: string;
  requiresLiveReview: boolean;
  draftConflict: boolean;
  updatedList?: string;
  working: boolean;
  online: boolean;
  onEdit: (line: ShoppingLine, patch: Partial<PurchaseEdit>) => void;
  onResolvePickup?: (line: ShoppingLine, amount: string) => Promise<boolean>;
  onRestagePickup?: () => void;
  onBack: () => void;
  onConfirm: () => void;
  onReview: () => void;
  onDiscard: () => void;
  onRemoveDraftLine: (key: string) => void;
}) {
  const { t } = useTranslation();
  const copy = strings.groceries;
  const preview = strings.purchasePreview;
  const reviewed = rows.filter((row) => row.amount.trim() || row.omitted);
  const entries = reviewed.filter((row) => !row.omitted);
  const typedReview = reviewed.some((row) => row.pickupId);
  const changedPickups = new Set(reviewed.filter((row) => row.line && row.pickupId !== row.line.pickup?.id).map((row) => row.key));
  const stockRows = entries.filter((row) => !changedPickups.has(row.key) && updatesStock(row));
  const manualCount = entries.filter(isManualPurchase).length;
  const purchaseOnlyCount = entries.filter((row) => row.purchaseOnly && !isManualPurchase(row)).length;
  const projections = new Map(stockRows.flatMap((row) => {
    const impact = row.line && purchaseQuantityImpact(row.line, row.amount, row.unit);
    return impact ? [[row.key, impact] as const] : [];
  }));
  const ready = reviewed.length > 0 && entries.every((row) => {
    if (!row.unit.trim()) return false;
    if (!row.pickupId) return true;
    return Boolean(row.purchaseOnly || isManualPurchase(row) || reviewPickup(row)?.stockCompatible);
  });
  const [shown, setShown] = useState(() => new Set(rows.filter((row) => row.line?.checked || row.amount || row.omitted).map((row) => row.key)));
  const visibleRows = rows.filter((row) => shown.has(row.key) || row.amount || row.price || row.omitted);
  const visibleKeys = new Set(visibleRows.map(({ key }) => key));
  const otherRows = rows.filter((row) => !visibleKeys.has(row.key));
  const untouchedManualRows = otherRows.filter((row) => row.line?.manual);
  const onlyPurchase = purchaseOnlyCount > 0 && entries.length === purchaseOnlyCount + manualCount;
  const confirmLabel = onlyPurchase ? t(preview.confirmOnly)
    : typedReview && entries.length > 0 ? t(preview.confirmCount, { count: entries.length }) : t(copy.recordPurchase);

  function purchaseEntry(row: PurchaseRow) {
    const line = row.line;
    const pickup = reviewPickup(row);
    const impact = projections.get(row.key);
    const changed = changedPickups.has(row.key);
    const needsMeasurement = Boolean(pickup && !pickup.stockCompatible && !line?.manual && !row.omitted);
    const priceNote = t(copy.actualPriceValue, { price: row.price && !row.omitted ? row.price : t(copy.notRecorded) });
    const purchaseOnly = line && pickup && !line.manual && !row.omitted && <label className="purchase-review-choice">
      <input type="checkbox" aria-label={t(preview.purchaseOnlyLabel, { item: row.label })} checked={Boolean(row.purchaseOnly)}
        disabled={working} onChange={(event) => onEdit(line, { purchaseOnly: event.target.checked })} />
      {t(preview.purchaseOnly)}
    </label>;
    return <article className="groceries-purchase-entry purchase-review-entry" data-reviewed-pickup={pickup ? "" : undefined} key={row.key}>
      <h2 tabIndex={-1}>{row.label}</h2>
      {line && !needsMeasurement && (pickup ? <p>{t(preview.reviewedPickup)}</p> : <p>{line.missing === "unknown" || !line.missing ? t(copy.unknownRemaining) : t(copy.needBeforeConfirmation, { quantity: formatShoppingQuantity(line.missing) })}</p>)}
      {line && needsMeasurement && <>
        <p className="purchase-review-unit-note">{t(line.pickupUnit && onResolvePickup ? preview.missingMeasurement : preview.incompatible)}</p>
        {line.pickupUnit && onResolvePickup && <PickupUnitCorrection line={line} working={working || !online} onSave={onResolvePickup} />}
        {purchaseOnly}
      </>}
      {line && <PurchaseFields label={row.label} edit={row} locked={working || changed} unitLocked={line.manual}
        quantityLocked={Boolean(row.pickupId)} onEdit={(patch) => onEdit(line, patch)} />}
      {!needsMeasurement && purchaseOnly}
      {row.omitted && <p>{t(pickup ? preview.omittedPickup : copy.omitted)}</p>}
      {!line && !row.omitted && <p>{formatShoppingQuantity(`${row.amount} ${row.unit}`)}</p>}
      {impact?.differentUnit && <p>{t(copy.differentUnit)}</p>}
      {impact && !impact.differentUnit && <dl className="purchase-review-line-impact">
        {pickup ? <div><dt>{t(preview.acquiredQuantity)}</dt><dd>{formatShoppingQuantity(impact.acquired)}</dd></div> :
          impact.after && <div><dt>{t(copy.estimatedStock)}</dt><dd>{formatShoppingQuantity(impact.after)}</dd></div>}
        <div className={pickup && impact.remaining ? "purchase-review-desktop-shortage" : undefined}>
          <dt>{t(copy.stillToAcquire)}{pickup && impact.remaining && line && <small>{t(preview.shortageMath, { shortage: formatShoppingQuantity(line.missing), acquired: formatShoppingQuantity(impact.acquired) })}</small>}</dt>
          <dd>{impact.remaining ? formatShoppingQuantity(impact.remaining) : t(copy.unknown)}</dd>
        </div>
      </dl>}
      {pickup && !row.omitted && !impact && <dl className="purchase-review-line-impact">
        <div><dt>{t(preview.acquiredQuantity)}</dt><dd>{formatShoppingQuantity(`${pickup.amount} ${pickup.unit}`)}</dd></div>
        {line && !line.manual && row.purchaseOnly && <div>
          <dt>{t(preview.stockShortage)}</dt><dd>{line.missing === "unknown" || !line.missing ? t(copy.unknown) : formatShoppingQuantity(line.missing)}</dd>
        </div>}
      </dl>}
      {!pickup && (row.amount || row.price || row.omitted) && <small>{priceNote}</small>}
      {((draftConflict && !line) || changed) && <button className="groceries-quiet-button" type="button" disabled={working} onClick={() => onRemoveDraftLine(row.key)}>
        {t(copy.removeDraftRow, { item: row.label })}
      </button>}
    </article>;
  }

  return <section className="purchase-review" data-typed-review={typedReview ? "" : undefined} aria-label={t(copy.previewRegion)}>
    <div className="purchase-review-messages">
      <div className="groceries-context">
        <Info size={17} aria-hidden="true" />
        <div><strong>{t(copy.recordActuals)}</strong>
          <p>{t(typedReview ? preview.confirmationScope : copy.recordActualsBody)}</p></div>
      </div>
      {updatedList && <p className="groceries-feedback" role="status">{updatedList}</p>}
      {draftConflict && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(copy.purchaseRowsChanged)}</p>}
      {changedPickups.size > 0 && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(preview.pickupChanged)}</p>}
      {onRestagePickup && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(preview.reviewPriorReceipt)}</p>}
    </div>
    <aside className="purchase-review-effects" aria-labelledby="purchase-review-effects-heading">
      <h2 id="purchase-review-effects-heading">{t(copy.afterConfirmation)}</h2>
      {typedReview && stockRows.map((row) => {
        const impact = projections.get(row.key);
        if (!impact || impact.differentUnit) return null;
        return <div className="purchase-review-projection" key={row.key}>
          {stockRows.length > 1 && <h3>{row.label}</h3>}
          <dl aria-label={row.label}>
            <div><dt>{t(preview.onHandNow)}</dt><dd>{impact.before ? formatShoppingQuantity(impact.before) : t(copy.unknown)}</dd></div>
            <div><dt>{t(preview.acquired)}</dt><dd>{formatShoppingQuantity(impact.acquired)}</dd></div>
            <div><dt>{t(preview.onHandAfter)}</dt><dd>{impact.after ? formatShoppingQuantity(impact.after) : t(copy.unknown)}</dd></div>
          </dl>
          {row.pickupId && impact.remaining && <p className="purchase-review-compact-shortage">{t(preview.remainingQuantity, { quantity: formatShoppingQuantity(impact.remaining) })}</p>}
        </div>;
      })}
      {typedReview && stockRows.length > 0 && <div className="groceries-context purchase-review-inventory">
        <Info size={17} aria-hidden="true" />
        <div><strong>{t(preview.stockUpdate)}</strong><p>{t(preview.stockUpdateBody)}</p></div>
      </div>}
      {!typedReview && reviewed.length > 0 && <dl className="purchase-review-counts">
        <div><dt>{t(copy.stockAdditions)}</dt><dd>{stockRows.length}</dd></div>
        <div><dt>{t(copy.markedOmitted)}</dt><dd>{reviewed.length - entries.length}</dd></div>
        <div><dt>{t(copy.stayOnList)}</dt><dd>{rows.length - reviewed.length}</dd></div>
      </dl>}
      {!reviewed.length && <p>{t(copy.enterQuantity)}</p>}
      {manualCount > 0 && <>
        <p>{t(strings.manualGroceries.purchaseCount, { count: manualCount })}</p>
        <p>{t(strings.manualGroceries.purchaseEffect)}</p>
      </>}
      {purchaseOnlyCount > 0 && <div className="groceries-context purchase-review-inventory">
        <Info size={17} aria-hidden="true" />
        <div><strong>{t(preview.stockUpdatesOff)}</strong><p>{t(preview.purchaseOnlyEffect, { count: purchaseOnlyCount })}</p></div>
      </div>}
      {reviewed.some((row) => row.pickupId && row.omitted) && <p>{t(preview.keptPickups)}</p>}
      {!typedReview && (entries.length === 0 || stockRows.length > 0) && <p>{t(copy.stockEffect)}</p>}
      {!online && <p>{t(copy.reconnect)}</p>}
      {draftText && <p role="status">{draftText}</p>}
    </aside>
    <div className="groceries-purchase-entries">
      {visibleRows.map(purchaseEntry)}
      {typedReview && untouchedManualRows.length > 0 && <ul className="purchase-review-untouched" aria-label={t(copy.stayOnList)}>
        {untouchedManualRows.map((row) => <li key={row.key}><strong>{row.label}</strong><span>{t(preview.staysOnList)}</span></li>)}
      </ul>}
      {otherRows.length > 0 && <label className="groceries-more-purchases">
        {t(copy.addPurchaseItem)}
        <select value="" onChange={(event) => {
          const key = event.target.value;
          if (key) setShown((current) => new Set(current).add(key));
        }}>
          <option value="">{t(copy.choosePurchaseItem)}</option>
          {otherRows.map((row) => <option value={row.key} key={row.key}>{row.label}</option>)}
        </select>
      </label>}
    </div>
    <div className="purchase-review-footer">
      {onRestagePickup && online
        ? <button className="groceries-primary-button" type="button" disabled={working} onClick={onRestagePickup}>{t(preview.returnToShop)}</button>
        : requiresLiveReview && online
        ? <button className="groceries-primary-button" type="button" disabled={working || !reviewed.length} onClick={onReview}>{t(working ? strings.actualDrafts.checking : copy.reviewLivePurchaseList)}</button>
        : <button data-testid={selectors.groceriesActions.confirmPurchase} className="groceries-primary-button" type="button" disabled={!ready || working || !online || draftConflict || changedPickups.size > 0} onClick={onConfirm}>
          <Check size={16} aria-hidden="true" /> {working ? t(copy.saving) : confirmLabel}
        </button>}
      <button className="groceries-quiet-button" type="button" disabled={working} onClick={onBack}>{t(typedReview ? preview.keepDraft : copy.backToReview)}</button>
    </div>
    {draftText && <div className="purchase-review-discard">
      <button className="groceries-text-button" type="button" disabled={working} onClick={onDiscard}>{t(strings.actualDrafts.discard)}</button>
    </div>}
  </section>;
}
