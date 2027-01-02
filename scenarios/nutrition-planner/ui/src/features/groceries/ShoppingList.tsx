import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { NoochIcon } from "../../nooch/icons";
import { Check, Info, Search } from "lucide-react";
import { Link } from "react-router-dom";
import type { ShoppingLine, ShoppingPurchaseActual } from "../../api/planning";
import { AisleSelect } from "./ManualGroceries";
import { aisleLabel, formatShoppingQuantity, isOnHand, otherAisle, pickupGroup, stillToPickUp } from "./shoppingLine";
import { PickupEditor } from "./PickupEditor";

const groupIcons = new Map([
  ["produce", "leaf"], ["frozen", "snow"], ["dairy-eggs", "fridge"], ["meat-seafood", "fridge"],
  ["other", "plus"], ["toBuy", "shop"], ["checkPantry", "search"], ["onHand", "kitchen"],
]);

export type ShoppingMode = "review" | "shop";
export type PurchaseEdit = { amount: string; unit: string; price: string; omitted: boolean; pickupId?: string; purchaseOnly?: boolean };

type ShoppingListProps = {
  mode: ShoppingMode;
  lines: ShoppingLine[];
  query: string;
  setQuery: (query: string) => void;
  saving: ReadonlySet<string>;
  pantrySaving: ReadonlySet<string>;
  online: boolean;
  workspaceId: string;
  purchaseOnlyAcquisitions: ReadonlyMap<string, ShoppingPurchaseActual>;
  sharedPreparationQuantity?: string;
  onCheck: (line: ShoppingLine, origin: HTMLElement, undo?: boolean) => void;
  onPickup: (line: ShoppingLine, amount: string, unit: string) => Promise<boolean>;
  onPantry: (line: ShoppingLine) => void;
  purchaseFor: (line: ShoppingLine) => PurchaseEdit;
  onEdit: (line: ShoppingLine, patch: Partial<PurchaseEdit>) => void;
  purchaseLocked: boolean;
  quickPickupKey?: string;
  aisleOrder: string[];
  manualSaving: boolean;
  onAisle: (line: ShoppingLine, aisle: string) => void;
  onRemove: (line: ShoppingLine) => void;
};

export function PurchaseFields({ label, edit, locked, unitLocked, quantityLocked, onEdit }: {
  label: string;
  edit: PurchaseEdit;
  locked: boolean;
  unitLocked?: boolean;
  quantityLocked?: boolean;
  onEdit: (patch: Partial<PurchaseEdit>) => void;
}) {
  const { t } = useTranslation();
  return <div className="groceries-purchase-fields">
    <label>{t(strings.groceries.actualQuantity)}<input aria-label={t(strings.groceries.actualQuantityLabel, { item: label })} inputMode="decimal" value={edit.amount} readOnly={quantityLocked} disabled={edit.omitted || locked} onChange={(event) => onEdit({ amount: event.target.value })} /></label>
    <label>{t(strings.groceries.actualUnit)}<input aria-label={t(strings.groceries.actualUnitLabel, { item: label })} value={edit.unit} readOnly={unitLocked || quantityLocked} disabled={edit.omitted || locked} onChange={(event) => onEdit({ unit: event.target.value })} /></label>
    <label className="groceries-purchase-price">{t(strings.groceries.actualPrice)}<input aria-label={t(strings.groceries.actualPriceLabel, { item: label })} placeholder={t(strings.groceries.actualPricePlaceholder)} value={edit.price} disabled={edit.omitted || locked} onChange={(event) => onEdit({ price: event.target.value })} /></label>
    <label className="groceries-omit"><input type="checkbox" aria-label={t(strings.groceries.omitLabel, { item: label })} checked={edit.omitted} disabled={locked} onChange={(event) => onEdit({ omitted: event.target.checked })} /> {t(strings.groceries.omitted)}</label>
  </div>;
}

export function ShoppingList(props: ShoppingListProps) {
  const { mode, lines, query, setQuery, saving, pantrySaving, online, workspaceId, onCheck, onPickup, onPantry, purchaseFor, onEdit, purchaseLocked, quickPickupKey, aisleOrder, manualSaving, onAisle, onRemove, purchaseOnlyAcquisitions, sharedPreparationQuantity } = props;
  const { t } = useTranslation();
  const reviewing = mode === "review";
  const searchTerm = query.trim().toLocaleLowerCase();
  const visible = lines.filter((line) => line.label.toLocaleLowerCase().includes(searchTerm));
  const picked = visible.filter((line) => line.checked);
  const unpicked = visible.filter(stillToPickUp);
  const groups = reviewing
    ? (["toBuy", "checkPantry", "onHand"] as const).map((title) => ({ key: title, label: t(strings.groceries[title]), rows: visible.filter((line) => pickupGroup(line) === title) }))
    : [
      ...(aisleOrder.length ? aisleOrder.map((aisle) => ({
        key: aisle, label: t(aisleLabel(aisle)), rows: unpicked.filter((line) => (line.aisle || otherAisle) === aisle),
      })) : [{ key: "stillToPickUp", label: t(strings.groceries.stillToPickUp), rows: unpicked }]),
      { key: "onHand", label: t(strings.groceries.onHand), rows: visible.filter((line) => !line.checked && isOnHand(line)) },
    ];

  const evidence = (value?: string) => !value || value === "unknown" ? t(strings.groceries.unknown) : value;
  function measurePickup(line: ShoppingLine) {
    return <PickupEditor workspaceId={workspaceId} line={line} online={online} busy={saving.has(line.key)}
      locked={purchaseLocked} onSave={(amount, unit) => onPickup(line, amount, unit)} />;
  }

  function itemGroup({ key, label, rows }: (typeof groups)[number]) {
    return <section className="groceries-item-group" key={key} id={key === "checkPantry" ? key : undefined} tabIndex={-1}>
      <h3><NoochIcon name={groupIcons.get(key) ?? "shelf"} size={15} />{label}<span aria-hidden="true">{rows.length}</span></h3>
      <ul aria-label={label} className="groceries-line-list">
        {rows.map((line) => {
          const showPantryCheck = reviewing && pickupGroup(line) === "checkPantry" && !line.manual;
          const pantryCheck = !line.manual && <label className="groceries-have"><input type="checkbox" aria-label={t(strings.groceries.haveLabel, { item: line.label })} checked={line.haveThis} disabled={!online || pantrySaving.has(line.key)} onChange={() => onPantry(line)} /> {t(strings.groceries.have)}</label>;
          const partial = Boolean(line.pickup && stillToPickUp(line));
          const checkDisabled = purchaseLocked || saving.has(line.key);
          const purchaseOnly = purchaseOnlyAcquisitions.get(line.key);
          return <li key={line.key} className={line.checked && !partial ? "is-picked-up" : ""}>
          <div className="groceries-line-name">
            {(!isOnHand(line) || line.checked) && <label className="groceries-check">
              <input data-groceries-focus="check" data-line-key={line.key} type="checkbox" aria-label={t(strings.groceries.checkedLabel, { item: line.label })}
                checked={line.checked && !partial} aria-checked={partial ? "mixed" : undefined}
                ref={(element) => { if (element) element.indeterminate = partial; }}
                aria-disabled={checkDisabled} onChange={(event) => { if (!checkDisabled) onCheck(line, event.currentTarget); }} />
            </label>}
            <div><h4>{line.label}</h4>
              {line.manual
                ? <p>{t(strings.manualGroceries.manual)}{line.manualFulfilled && <> · {t(strings.manualGroceries.fulfilled, { quantity: formatShoppingQuantity(line.manualFulfilled) })}</>}</p>
                : <>
                  <p>{line.need === "unknown" || !line.need ? t(strings.groceries.needUnknown) : t(strings.groceries.need, { quantity: formatShoppingQuantity(line.need) })} · {line.stock === "unknown" || !line.stock ? t(strings.groceries.stockUnknown) : t(strings.groceries.stock, { quantity: formatShoppingQuantity(line.stock) })}</p>
                  {line.availableStock && line.availableStock !== line.stock && <p>{line.availableStock === "unknown"
                    ? t(strings.groceries.availableStockUnknown)
                    : t(strings.groceries.availableStock, { quantity: formatShoppingQuantity(line.availableStock) })}</p>}
                </>}
            </div>
          </div>
          <div className="groceries-line-quantity">
            {showPantryCheck && pantryCheck}
            {!showPantryCheck && <strong>{!reviewing && partial && line.remainingToPickUp && line.remainingToPickUp !== "unknown"
              ? t(strings.pickup.remaining, { quantity: formatShoppingQuantity(line.remainingToPickUp) })
              : isOnHand(line) ? t(strings.groceries.stockCovers) : !line.missing || line.missing === "unknown" ? t(strings.groceries.checkPantry) : t(strings.groceries.buyQuantity, { quantity: formatShoppingQuantity(line.missing) })}</strong>}
            {!reviewing && partial && line.missing !== "unknown" && line.missing && <small>{t(strings.pickup.stockShortage, { quantity: formatShoppingQuantity(line.missing) })}</small>}
            {line.pickupMismatch && <small className="groceries-pickup-mismatch">{t(strings.pickup.planChanged)}</small>}
            {line.packageCount && line.packageCount !== "unknown" && !isOnHand(line) && <small>{t(line.packageCount === "1" ? strings.groceries.onePack : strings.groceries.packs, { countText: line.packageCount })}</small>}
            {purchaseOnly && <small>{t(strings.purchasePreview.recordedWithoutStock, { quantity: formatShoppingQuantity(`${purchaseOnly.amount} ${purchaseOnly.unit}`) })}</small>}
          </div>
          <details className="groceries-details">
            <summary aria-label={t(reviewing ? strings.groceries.reviewDetailLabel : strings.groceries.detailLabel, { item: line.label })}>
              <span className="sr-only">{reviewing ? t(strings.groceries.reviewDetail) : t(strings.groceries.details)}</span><span aria-hidden="true">{t(strings.groceries.details)}</span>
            </summary>
            <div className="groceries-detail-body">
              {line.manual ? <p>{t(strings.manualGroceries.requested, { quantity: formatShoppingQuantity(line.need) })}</p> : <>
              <p>{t(strings.groceries.packageEvidence, { need: evidence(formatShoppingQuantity(line.missing)), countText: evidence(line.packageCount), price: evidence(line.price) })}</p>
              <p>{t(strings.groceries.costEvidence, { portion: evidence(line.portionCost), checkout: evidence(line.checkoutTotal), actual: evidence(line.actualSpend) })}</p></>}
              {(line.actualQuantity || line.purchaseOmitted) && <p>{t(strings.groceries.lastTrip, { amount: line.purchaseOmitted ? t(strings.groceries.omitted) : formatShoppingQuantity(`${line.actualQuantity} ${line.actualUnit}`), price: evidence(line.actualPrice) })}</p>}
              {aisleOrder.length > 0 && <AisleSelect order={aisleOrder} value={line.aisle || otherAisle} label={t(strings.manualGroceries.aisleForItem, { item: line.label })}
                disabled={!online || manualSaving} onChange={(aisle) => onAisle(line, aisle)} />}
              {line.manual && reviewing && <button className="groceries-text-button" disabled={!online || manualSaving} type="button"
                onClick={() => onRemove(line)}>{t(strings.manualGroceries.remove, { item: line.label })}</button>}
              {!showPantryCheck && pantryCheck}
              {reviewing && <>
                <PurchaseFields label={line.label} edit={purchaseFor(line)} locked={purchaseLocked} unitLocked={line.manual}
                  quantityLocked={Boolean(line.pickup)} onEdit={(patch) => onEdit(line, patch)} />
              </>}
            </div>
          </details>
          {!reviewing && measurePickup(line)}
        </li>;
        })}
      </ul>
    </section>;
  }

  return <article className="groceries-list-card" aria-labelledby="groceries-list-heading">
    <div className="groceries-list-toolbar">
      <h2 id="groceries-list-heading">{reviewing ? t(strings.groceries.reviewHeading) : t(strings.groceries.shopHeading)}</h2>
      <label className="groceries-search"><Search size={17} aria-hidden="true" /><span className="sr-only">{t(strings.groceries.search)}</span>
        <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder={t(strings.groceries.search)} />
      </label>
    </div>
    {(reviewing || !lines.some((line) => line.pickup)) && <div className="groceries-context">
      <Info size={17} aria-hidden="true" />
      {(reviewing && sharedPreparationQuantity) ? <div>
        <strong>{t(strings.groceries.sharedPreparation, { quantity: sharedPreparationQuantity })}</strong>
        <p>{t(strings.groceries.sharedPreparationBody)}</p>
      </div> : <div><strong>{reviewing ? t(strings.groceries.reviewNotice) : t(strings.groceries.shopNotice)}</strong>
        <p>{reviewing ? t(strings.groceries.reviewNoticeBody) : t(strings.groceries.shopNoticeBody)}</p></div>}
    </div>}
    {!lines.length && <p className="groceries-empty">{t(strings.groceries.empty)} <Link to="/week">{t(strings.groceries.openWeek)}</Link></p>}
    {lines.length > 0 && !visible.length && <p className="groceries-empty">{t(strings.groceries.noMatch, { query: query.trim() })} <button type="button" onClick={() => setQuery("")}>{t(strings.groceries.clearSearch)}</button></p>}
    {!reviewing && !searchTerm && lines.length > 0 && !unpicked.length && <p className="groceries-empty">{t(strings.groceries.allPicked)}</p>}
    {groups.filter(({ key, rows }) => rows.length && (reviewing || key !== "onHand")).map(itemGroup)}
    {!reviewing && groups.filter(({ key, rows }) => key === "onHand" && rows.length).map(itemGroup)}
    {!reviewing && picked.length > 0 && <section className="groceries-picked">
      <h3>{t(picked.some((line) => line.pickup) ? strings.pickup.pickedPending : strings.groceries.picked)}</h3>
      <ul>{picked.map((line) => <li key={line.key}>
        <span className="groceries-picked-icon"><Check size={16} aria-hidden="true" /></span>
        <div><strong>{line.label}</strong>
          {line.pickup && <p><strong>{t(strings.pickup.queuedAmount, { quantity: formatShoppingQuantity(`${line.pickup.amount} ${line.pickup.unit}`) })}</strong></p>}
          {line.pickup && stillToPickUp(line) && line.remainingToPickUp && <p>{t(strings.pickup.remaining, { quantity: formatShoppingQuantity(line.remainingToPickUp) })}</p>}
          {line.pickup && line.missing && line.missing !== "unknown" && line.missing !== "0" && <p>{t(strings.pickup.stockShortage, { quantity: formatShoppingQuantity(line.missing) })}</p>}
          {line.pickupMismatch && <p className="groceries-pickup-mismatch">{t(strings.pickup.planChanged)}</p>}
          <p>{line.pickup ? t(strings.pickup.stockUnchanged) : line.actualQuantity && !isOnHand(line)
            ? line.missing === "unknown" ? t(strings.groceries.checkRemaining) : t(strings.groceries.stillNeeded, { quantity: formatShoppingQuantity(line.missing) })
            : t(strings.groceries.pickupStock)}</p></div>
        {quickPickupKey !== line.key && <button data-groceries-focus="undo" data-line-key={line.key} type="button" aria-label={t(strings.groceries.undoLabel, { item: line.label })} aria-disabled={saving.has(line.key)} onClick={(event) => onCheck(line, event.currentTarget, true)}>{t(strings.groceries.undo)}</button>}
        {!stillToPickUp(line) && measurePickup(line)}
      </li>)}</ul>
    </section>}
  </article>;
}
