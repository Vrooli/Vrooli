import { useEffect, useRef, useState, type FormEvent } from "react";
import { currentPageFragment } from "../../lib/currentPageFragment";
import { ChevronDown, Plus, Search } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { NoochIcon } from "../../nooch/icons";
import { Text } from "@vrooli/react-component-library/Text/1";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { listInventoryBatches, listInventoryEvents, recordInventoryEvent, type InventoryAmountMode, type InventoryBatch, type InventoryEvent } from "../../api/inventory";
import { listRecipes } from "../../api/recipes";
import { getProfile } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { getCurrentLocale, i18n, useTranslation } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { priorityMealFromSearch } from "../../lib/priorityScope";
import { ActualDraftReview } from "../offline/ActualDraftReview";
import { connectionFailed, isOnline, useActualDrafts, type StockDraft } from "../offline/actualDrafts";
import { itemStockEventIds, latestStockLots, summarizeStockAmount, summarizeStockDraft, validateStockDraft } from "../offline/revalidateActualDrafts";
import { KitchenEquipment } from "./KitchenEquipment";
import { moveTabFocus } from "./moveTabFocus";
import { KitchenAcquisitions } from "./KitchenAcquisitions";
import { KitchenPreferences } from "./KitchenPreferences";
import "./kitchen-on-hand.css";

type KitchenKey = (typeof strings.kitchen)[keyof typeof strings.kitchen];
type KitchenState = "loading" | "ready" | "error";
type KitchenTab = "on-hand" | "equipment" | "preferences";
const storageChoices = ["fridge", "freezer", "pantry"] as const;
type Storage = typeof storageChoices[number];
type StorageFilter = "all" | Storage;
const storageLabels = {
  fridge: strings.kitchen.fridge, freezer: strings.kitchen.freezer, pantry: strings.kitchen.pantry, "": strings.kitchen.noStorage,
};
const amountModeLabels: Record<InventoryAmountMode, KitchenKey> = {
  exact: strings.kitchen.exact, estimated: strings.kitchen.estimated, qualitative: strings.kitchen.qualitative,
  out: strings.kitchen.out, unknown: strings.kitchen.unknown,
};

function isInventoryAmountMode(value: string): value is InventoryAmountMode {
  return Object.keys(amountModeLabels).some((mode) => mode === value);
}
const knownEventLabels: Record<string, KitchenKey | undefined> = {
  assertion: strings.kitchen.assertionEvent, purchase: strings.kitchen.purchaseEvent, purchase_reversal: strings.kitchen.reversalEvent,
};

function isStorage(value: string): value is Storage {
  return storageChoices.some((storage) => storage === value);
}

const tabs = [
  { id: "on-hand", label: strings.kitchen.onHand },
  { id: "equipment", label: strings.kitchen.equipment },
  { id: "preferences", label: strings.kitchenPreferences.heading },
] as const;
export function KitchenPage() {
  const { t } = useTranslation();
  const locale = getCurrentLocale();
  const [state, setState] = useState<KitchenState>("loading");
  const [error, setError] = useState("");
  const [batches, setBatches] = useState<InventoryBatch[]>([]);
  const [events, setEvents] = useState<InventoryEvent[]>([]);
  const [recipes, setRecipes] = useState<Recipe[]>([]);
  const [profile, setProfile] = useState<Profile>();
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get("tab");
  const tab = requestedTab === "equipment" || requestedTab === "preferences" ? requestedTab : "on-hand";
  const priorityMeal = priorityMealFromSearch(searchParams);
  const [stockFormOpen, setStockFormOpen] = useState(false);
  const addStockButton = useRef<HTMLButtonElement>(null);
  const ingredientInput = useRef<HTMLInputElement>(null);
  const amountModeInput = useRef<HTMLSelectElement>(null);
  const returnStockFocus = useRef<HTMLButtonElement | null>(null);
  const [stockItem, setStockItem] = useState("");
  const [stockMode, setStockMode] = useState<InventoryAmountMode>("exact");
  const [stockAmount, setStockAmount] = useState("");
  const [stockExpression, setStockExpression] = useState("");
  const [stockUnit, setStockUnit] = useState("");
  const [savingStock, setSavingStock] = useState(false);
  const [workspaceId, setWorkspaceId] = useState("");
  const [storageFilter, setStorageFilter] = useState<StorageFilter>("all");
  const [inventorySearch, setInventorySearch] = useState("");
  const [stockStorage, setStockStorage] = useState<Storage>("pantry");
  const [bestBeforeDate, setBestBeforeDate] = useState("");
  const [useSoon, setUseSoon] = useState(false);
  const [adjustingEventId, setAdjustingEventId] = useState("");
  const [movingStorage, setMovingStorage] = useState<Record<string, Storage>>({});
  const stockDrafts = useActualDrafts(workspaceId, "stock");

  function setTab(next: KitchenTab) {
    setSearchParams((previous) => {
      const params = new URLSearchParams(previous);
      if (next === "on-hand") params.delete("tab");
      else params.set("tab", next);
      if (next !== "preferences") {
        params.delete("mealDate");
        params.delete("mealSlot");
      }
      return params;
    });
  }

  useEffect(() => {
    let active = true;
    void ensureWorkspace().then(async ({ id }) => {
      if (active) setWorkspaceId(id);
      const [inventory, activity, mealList, savedProfile] = await Promise.all([
        listInventoryBatches(id),
        listInventoryEvents(id),
        listRecipes(id),
        getProfile(id).catch((reason: unknown) => {
          if (reason instanceof ConnectError && reason.code === Code.NotFound) return undefined;
          throw reason;
        }),
      ]);
      if (!active) return;
      setBatches(inventory);
      setEvents(activity);
      setRecipes(mealList);
      setProfile(savedProfile);
      setState("ready");
    }).catch((reason: unknown) => {
      if (!active) return;
      setError(reason instanceof Error ? reason.message : i18n.t(strings.kitchen.loadError));
      setState("error");
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!stockFormOpen) return;
    const control = adjustingEventId ? amountModeInput.current : ingredientInput.current;
    control?.focus();
  }, [stockFormOpen, adjustingEventId]);

  function closeStockForm() {
    setStockFormOpen(false);
    setAdjustingEventId("");
    setStockItem(""); setStockAmount(""); setStockExpression(""); setStockUnit(""); setBestBeforeDate(""); setUseSoon(false);
    setStockStorage("pantry"); setStockMode("exact");
    const trigger = returnStockFocus.current;
    (trigger?.isConnected ? trigger : addStockButton.current)?.focus();
  }

  async function addStockAssertion(event: FormEvent<HTMLFormElement>, quick = false) {
    event.preventDefault();
    if (!workspaceId || savingStock || (quick && stockFormOpen)) return;
    const baseline = events.find((entry) => entry.id === adjustingEventId);
    const itemId = stockItem.trim();
    if (!itemId) return;
    const mode = quick ? "unknown" : stockMode;
    if (await saveStock({
        kind: "stock",
        workspaceId, id: `assertion-${crypto.randomUUID()}`, lotId: baseline?.lotId || baseline?.id || `lot-${crypto.randomUUID()}`, itemId,
        baseEventId: baseline?.id ?? "", matchingEventIds: baseline ? [] : itemStockEventIds(latestByLot, itemId),
        amount: mode === "exact" || mode === "estimated" ? stockAmount.trim() : "unknown",
        amountMode: mode, expression: mode === "qualitative" ? stockExpression.trim() : "",
        storage: quick ? quickStorage : stockStorage, bestBeforeDate, useSoon,
        unit: mode === "exact" || mode === "estimated" ? stockUnit.trim() : "",
      })) {
      closeStockForm();
    }
  }

  async function recordEvidenceRevision(event: InventoryEvent, changes: Partial<Pick<InventoryEvent, "amount" | "amountMode" | "expression" | "storage" | "bestBeforeDate" | "useSoon" | "unit">>) {
    if (savingStock || !workspaceId) return;
    const mode = changes.amountMode ?? event.amountMode;
    const numeric = mode === "exact" || mode === "estimated";
    await saveStock({ workspaceId, id: `assertion-${crypto.randomUUID()}`, lotId: event.lotId || event.id, kind: "stock", itemId: event.itemId,
        baseEventId: event.id, matchingEventIds: [],
        amount: numeric ? changes.amount ?? event.amount : "unknown", amountMode: mode, expression: mode === "qualitative" ? changes.expression ?? event.expression : "",
        storage: changes.storage ?? event.storage, bestBeforeDate: changes.bestBeforeDate ?? event.bestBeforeDate, useSoon: changes.useSoon ?? event.useSoon,
        unit: numeric ? changes.unit ?? event.unit : "" });
  }

  async function confirmStock(draft: StockDraft, reviewed = true) {
    const { workspaceId, id, lotId, itemId, amount, amountMode, expression, storage, bestBeforeDate, useSoon, unit, baseEventId, matchingEventIds } = draft;
    const saved = await recordInventoryEvent({
      workspaceId, id, lotId, itemId, amount, amountMode, expression, storage, bestBeforeDate, useSoon, unit, kind: "assertion",
      ...(reviewed && { stockDraftBase: { latestEventId: baseEventId, matchingEventIds } }),
    });
    setEvents((current) => current.some((event) => event.id === saved.id) ? current : [...current, saved]);
  }

  async function saveStock(draft: StockDraft) {
    setError("");
    if (stockDrafts.drafts.some((item) => item.itemId.toLowerCase() === draft.itemId.toLowerCase()
      && (item.lotId === draft.lotId || !item.baseEventId && !draft.baseEventId))) {
      setError(t(strings.actualDrafts.stockPending));
      return false;
    }
    if (!isOnline()) return stockDrafts.save(draft);
    setSavingStock(true);
    try {
      await confirmStock(draft, false);
      return true;
    } catch (reason: unknown) {
      if (connectionFailed(reason)) return stockDrafts.save({ ...draft, receiptUnconfirmed: true });
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.stockSaveError));
      return false;
    } finally { setSavingStock(false); }
  }

  function prepareAmountAdjustment(event: InventoryEvent, trigger: HTMLButtonElement) {
    returnStockFocus.current = trigger;
    setStockItem(event.itemId);
    setStockMode(event.amountMode);
    setStockAmount(event.amount === "unknown" ? "" : event.amount);
    setStockExpression(event.expression);
    setStockUnit(event.unit);
    setStockStorage(isStorage(event.storage) ? event.storage : "pantry");
    setBestBeforeDate(event.bestBeforeDate);
    setUseSoon(event.useSoon);
    setAdjustingEventId(event.id);
    setStockFormOpen(true);
  }

  const today = localDateString();
  const ingredientNames = new Map(recipes.flatMap((recipe) => recipe.ingredients.filter((item) => item.id && item.name).map(({ id, name }) => [id, name] as const)));
  const latestByLot = latestStockLots(events);
  const currentLots = [...latestByLot.values()];
  const quickStorage = storageFilter === "all" ? "pantry" : storageFilter;
  const activeLots = currentLots.filter(item => item.kind !== "purchase_reversal");
  const outCount = activeLots.filter(item => item.amountMode === "out").length;
  const unknownCount = activeLots.filter(item => item.amountMode === "unknown").length;
  const useSoonItems = currentLots.filter((event) => {
    if (!event.itemId) return false;
    if (event.amountMode === "out" || event.kind === "purchase_reversal") return false;
    if (event.useSoon) return true;
    return dateDerivedUseSoon(event);
  });
  const useSoonIngredientIds = [...new Set(useSoonItems.map((event) => event.itemId))];
  const useSoonIngredientNames = Object.fromEntries(useSoonIngredientIds.map((id) => [id, ingredientNames.get(id) || ""]));
  const useSoonExploreParams = new URLSearchParams({
    ingredients: useSoonIngredientIds.join(","),
    ingredientNames: JSON.stringify(useSoonIngredientNames),
    filter: "ingredients",
    rules: profile?.activeRules.join(",") ?? "",
  });
  function dateDerivedUseSoon(event: InventoryEvent) {
    if (!event.bestBeforeDate) return false;
    const days = Math.floor((Date.parse(event.bestBeforeDate) - Date.parse(today)) / 86400000);
    return days >= 0 && days <= 3;
  }
  function stockFlagSource(manual: boolean) {
    return t(manual ? strings.kitchen.manualFlag : strings.kitchen.dateFlag);
  }

  function eventStatus(event: InventoryEvent, useSoon: boolean) {
    if (event.kind === "purchase_reversal") return t(strings.kitchen.reversed);
    if (event.amountMode === "out") return t(strings.kitchen.out);
    if (useSoon) return t(strings.kitchen.useSoonStatus, { source: stockFlagSource(event.useSoon) });
    return t(event.amountMode === "unknown" ? strings.kitchen.unknown : strings.kitchen.available);
  }
  const latestCheck = events.filter((event) => event.kind === "assertion").reduce((latest, event) => event.createdAt > latest ? event.createdAt : latest, "");
  const searchTerm = inventorySearch.trim().toLocaleLowerCase();
  const inventoryEvents = currentLots.filter((event) => (storageFilter === "all" || event.storage === storageFilter) && (!searchTerm || event.itemId.toLocaleLowerCase().includes(searchTerm) || ingredientNames.get(event.itemId)?.toLocaleLowerCase().includes(searchTerm)));
  function inventoryEventRow(event: InventoryEvent) {
    const eventLabel = knownEventLabels[event.kind];
    const itemName = ingredientNames.get(event.itemId) || event.itemId;
    const useSoon = event.kind !== "purchase_reversal" && event.amountMode !== "out" && (event.useSoon || dateDerivedUseSoon(event));
    const storage = movingStorage[event.id] ?? (isStorage(event.storage) ? event.storage : "pantry");
    const evidence = {
      date: new Date(event.createdAt).toLocaleString(locale),
      storage: t(storageLabels[isStorage(event.storage) ? event.storage : ""]),
      amountMode: t(amountModeLabels[event.amountMode]),
      expression: event.expression,
    };
    return <li key={event.lotId || event.id} className="kitchen-stock-row">
      <div className="kitchen-stock-name">
        <strong>{itemName}</strong>
        <span>{summarizeStockAmount(event)}</span>
        {event.bestBeforeDate && <span data-soon={useSoon}>{t(strings.kitchen.bestBeforeValue, { date: event.bestBeforeDate })}</span>}
      </div>
      <div className="kitchen-stock-quantity" data-mode={event.amountMode} data-reversed={event.kind === "purchase_reversal"}>
        <i aria-hidden="true" />
        <span className="kitchen-stock-status" data-use-soon={useSoon}>{eventStatus(event, useSoon)}</span>
      </div>
      {event.kind !== "purchase_reversal" && <details className="kitchen-stock-actions">
        <summary aria-label={t(strings.kitchen.itemActions, { item: itemName })}><span className="sr-only">{t(strings.kitchen.actions)}</span><ChevronDown aria-hidden="true" /></summary>
        <div className="kitchen-stock-actions-content">
        <span>{t(strings.kitchen.inventoryEvent, {
          event: eventLabel ? t(eventLabel) : event.kind.replace(/_/g, " "),
          date: new Date(event.createdAt).toLocaleDateString(locale),
        })}</span>

          <button type="button" className="kitchen-stock-secondary" onClick={(click) => prepareAmountAdjustment(event, click.currentTarget)}>{t(strings.kitchen.adjustAmount)}</button>
          <div className="kitchen-stock-move">
            <label className="kitchen-stock-field">{t(strings.kitchen.moveTo)}<select aria-label={t(strings.kitchen.moveIngredient, { item: itemName })} value={storage} onChange={(change) => {
              const next = change.target.value;
              if (isStorage(next)) setMovingStorage((current) => ({ ...current, [event.id]: next }));
            }}>{storageChoices.map((option) => <option key={option} value={option}>{t(storageLabels[option])}</option>)}</select></label>
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || storage === event.storage} onClick={() => void recordEvidenceRevision(event, { storage })}>{t(strings.kitchen.saveStorage)}</button>
          </div>
          <div className="kitchen-stock-action-buttons">
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || event.amountMode === "out"} onClick={() => void recordEvidenceRevision(event, { amountMode: "out", amount: "unknown", unit: "", useSoon: false })}>{t(strings.kitchen.markOut)}</button>
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || event.useSoon} onClick={() => void recordEvidenceRevision(event, { useSoon: true })}>{t(strings.kitchen.flagUseSoon)}</button>
          </div>
          <details><summary>{t(strings.kitchen.viewEvidence)}</summary><p>{t(event.expression ? strings.kitchen.evidenceExpression : strings.kitchen.evidence, evidence)}</p></details>
        </div>
      </details>}
    </li>;
  }

  const stockReview = <ActualDraftReview title={t(strings.actualDrafts.stockTitle)} {...stockDrafts}
    summarize={summarizeStockDraft} validate={(draft) => validateStockDraft(draft, setEvents)} commit={confirmStock} />;
  return <section className={tab === "equipment" ? "kitchen-equipment-page" : undefined} aria-labelledby="kitchen-heading">
    <Stack className="kitchen-page" gap="md">
    <header className={tab === "preferences" ? "kitchen-heading kitchen-preferences-heading" : "kitchen-heading"}>
      <Inline className="kitchen-heading-row" align="end" justify="between" gap="lg">
        <div>
          <h1 className="d1" id="kitchen-heading" aria-label={tab === "on-hand" ? t(strings.kitchen.title) : undefined}>{t(tab === "on-hand" ? strings.layout.nav.kitchen : tab === "equipment" ? strings.kitchen.methodsTitle : strings.kitchenPreferences.heading)}</h1>
          {tab === "preferences" && <Text as="span" tone="muted">{t(strings.kitchenPreferences.lead)}</Text>}
          {tab === "on-hand" && state === "ready" && <div className="say kitchen-summary">
            {activeLots.length ? <>
              <strong>{t(strings.kitchen.onHand)} · {activeLots.length - outCount - unknownCount}</strong>
              {useSoonItems.length > 0 && <b>{t(strings.kitchen.useSoon)} · {useSoonItems.length}</b>}
              {outCount > 0 && <b>{t(strings.kitchen.out)} · {outCount}</b>}
              {unknownCount > 0 && <b>{t(strings.kitchen.unknown)} · {unknownCount}</b>}
            </> : t(strings.kitchen.noCheck)}
          </div>}
        </div>
      </Inline>

    </header>
    {state === "loading" && <p role="status" className="kitchen-state">{t(strings.kitchen.loading)}</p>}
    {state === "error" && <p role="alert" className="kitchen-state">{error}</p>}
    {state !== "ready" && stockReview}
    {state === "ready" && <>
      <div className="kitchen-tabs" aria-label={t(strings.kitchen.sections)} role="tablist">
        {tabs.map((item) => <button key={item.id} id={`kitchen-tab-${item.id}`} type="button" role="tab" tabIndex={tab === item.id ? 0 : -1} aria-selected={tab === item.id} aria-controls="kitchen-panel" onKeyDown={(event) => moveTabFocus(event, tabs.map((entry) => entry.id), tab, setTab, "kitchen-tab-")} onClick={() => setTab(item.id)}>{t(item.label)}</button>)}
      </div>
      {error && !(tab === "on-hand" && stockFormOpen) && <p role="alert" className="kitchen-inline-error">{error}</p>}
      <div id="kitchen-panel" role="tabpanel" aria-labelledby={`kitchen-tab-${tab}`} className="kitchen-panel">
        {tab === "on-hand" && <div className="kitchen-on-hand">
          <section className="kitchen-ingredients" aria-labelledby="kitchen-ingredients-heading">
            <h2 className="sr-only" id="kitchen-ingredients-heading" tabIndex={-1}>{t(strings.kitchen.ingredients)}</h2>
            <div className="kitchen-stock-filters">
              <label className="kitchen-stock-field"><span className="sr-only">{t(strings.kitchen.searchIngredients)}</span>
                <span className="kitchen-stock-search"><Search aria-hidden="true" /><input type="search" value={inventorySearch} onChange={(event) => setInventorySearch(event.target.value)} placeholder={t(strings.kitchen.searchHint)} /></span>
              </label>
              <form className="kitchen-quick" onSubmit={event => void addStockAssertion(event, true)}>
                <button type="button" className="kitchen-stock-trigger" ref={addStockButton}
                  aria-controls="kitchen-stock-editor" aria-expanded={stockFormOpen} disabled={savingStock}
                  aria-label={t(stockFormOpen ? strings.kitchen.closeEditor : strings.kitchen.addIngredient)}
                  onClick={() => {
                    if (stockFormOpen) return closeStockForm();
                    returnStockFocus.current = addStockButton.current;
                    setStockStorage(quickStorage);
                    setStockFormOpen(true);
                  }}><Plus size={18} aria-hidden="true" /></button>
                <input aria-label={t(strings.kitchen.recordIngredient)} placeholder={t(strings.kitchen.addIngredient)}
                  disabled={stockFormOpen || savingStock} required value={stockFormOpen ? "" : stockItem}
                  onChange={event => setStockItem(event.target.value)} />
                {!stockFormOpen && stockItem.trim() && <button type="submit" disabled={savingStock}>{t(storageLabels[quickStorage])} ↵</button>}
              </form>
              <Cluster className="kitchen-storage-filters" gap="3xs" aria-label={t(strings.kitchen.storageFilters)} role="group">{(["all", ...storageChoices] as const).map((filter) => <button key={filter} type="button" aria-pressed={storageFilter === filter} onClick={() => setStorageFilter(filter)}>{t(filter === "all" ? strings.kitchen.all : storageLabels[filter])}</button>)}</Cluster>
            </div>
            <div id="kitchen-stock-editor" hidden={!stockFormOpen}>
              {stockFormOpen && <form className="kitchen-stock-form" aria-label={t(adjustingEventId ? strings.kitchen.adjustIngredient : strings.kitchen.addIngredient)} onSubmit={(event) => void addStockAssertion(event)}>
                <h3>{t(adjustingEventId ? strings.kitchen.adjustIngredient : strings.kitchen.recordIngredient)}</h3>
                <div className="kitchen-stock-fields">
                  <label className="kitchen-stock-field">{t(strings.kitchen.ingredient)}<input ref={ingredientInput} required readOnly={Boolean(adjustingEventId)} value={stockItem} onChange={(event) => setStockItem(event.target.value)} placeholder={t(strings.kitchen.ingredientExample)} /></label>
                  <label className="kitchen-stock-field">{t(strings.kitchen.storage)}<select value={stockStorage} onChange={(event) => { if (isStorage(event.target.value)) setStockStorage(event.target.value); }}>{storageChoices.map((option) => <option key={option} value={option}>{t(storageLabels[option])}</option>)}</select></label>
                  <label className="kitchen-stock-field">{t(strings.kitchen.amountMode)}<select ref={amountModeInput} value={stockMode} onChange={(event) => { if (isInventoryAmountMode(event.target.value)) setStockMode(event.target.value); }}>{Object.entries(amountModeLabels).map(([mode, label]) => <option key={mode} value={mode}>{t(label)}</option>)}</select></label>
                  {(stockMode === "exact" || stockMode === "estimated") && <div className="kitchen-stock-number">
                    <label className="kitchen-stock-field">{t(strings.kitchen.amount)}<input required inputMode="decimal" value={stockAmount} onChange={(event) => setStockAmount(event.target.value)} placeholder="0" /></label>
                    <label className="kitchen-stock-field">{t(strings.kitchen.unit)}<input required value={stockUnit} onChange={(event) => setStockUnit(event.target.value)} placeholder={t(strings.kitchen.unitExample)} /></label>
                  </div>}
                  {stockMode === "qualitative" && <label className="kitchen-stock-field">{t(strings.kitchen.originalExpression)}<input required value={stockExpression} onChange={(event) => setStockExpression(event.target.value)} placeholder={t(strings.kitchen.expressionExample)} /></label>}
                  <label className="kitchen-stock-field">{t(strings.kitchen.bestBefore)}<input type="date" value={bestBeforeDate} onChange={(event) => setBestBeforeDate(event.target.value)} /></label>
                  <label className="kitchen-stock-check"><input type="checkbox" checked={useSoon} onChange={(event) => setUseSoon(event.target.checked)} />{t(strings.kitchen.flaggedUseSoon)}</label>
                </div>
                {error && <p role="alert" className="kitchen-inline-error">{error}</p>}
                <div className="kitchen-stock-action-buttons">
                  <button type="submit" className="kitchen-stock-primary" disabled={savingStock || !workspaceId}>{t(savingStock ? strings.kitchen.saving : !stockDrafts.online ? strings.actualDrafts.saveStock : adjustingEventId ? strings.kitchen.saveAmount : strings.kitchen.addIngredient)}</button>
                  <button type="button" className="kitchen-stock-secondary" disabled={savingStock} onClick={closeStockForm}>{t(strings.actions.cancel)}</button>
                </div>
              </form>}
            </div>
            {stockReview}
            {useSoonItems.length > 0 && <section className="kitchen-use-soon" aria-label={t(strings.kitchen.useSoon)}>
              <div><h3>{t(strings.kitchen.useSoon)}</h3><Link to={`/meals/explore?${useSoonExploreParams.toString()}`}>{t(strings.kitchen.findMeals)}</Link></div>
              <p>{t(strings.kitchen.useSoonHelp)}</p>
              <ul>{[...new Set(useSoonItems.map((event) => event.itemId))].map((item) => <li key={item}>{t(strings.kitchen.useSoonOrigin, { item: ingredientNames.get(item) || item, source: stockFlagSource(useSoonItems.some((event) => event.itemId === item && event.useSoon)) })}</li>)}</ul>
            </section>}
            {inventoryEvents.length ? <div className="kitchen-stock-groups" role="group" aria-label={t(strings.kitchen.stockGroups)}>
              {(["fridge", "pantry", "freezer", ""] as const).map((storage) => {
                const items = inventoryEvents.filter((event) => event.storage === storage);
                if (!items.length) return null;
                items.sort((a, b) => (a.bestBeforeDate || "9999").localeCompare(b.bestBeforeDate || "9999"));
                return <details className="card kitchen-shelf" key={storage} open>
                  <summary>
                    <h3><NoochIcon name={storage === "fridge" ? "fridge" : storage === "freezer" ? "snow" : "shelf"} />
                      {t(storageLabels[storage])}<span aria-hidden="true">{items.length}</span>
                    </h3>
                    <ChevronDown size={18} aria-hidden="true" />
                  </summary>
                  <ul>{items.map(inventoryEventRow)}</ul>
                </details>;
              })}
            </div> : <p className="kitchen-empty-copy card pad">{t(strings.kitchen.stockEmpty)}</p>}
            <footer className="kitchen-stock-footer">
              <p>{t(strings.kitchen.lastChecked, { date: latestCheck ? new Date(latestCheck).toLocaleString(locale) : t(strings.kitchen.noCheck) })}</p>
              <p>{t(strings.kitchen.lotHelp)}</p>
              <a className="kitchen-batches-jump" href={currentPageFragment("kitchen-batches-heading")}>{t(strings.kitchen.batchJump, { count: batches.length })}</a>
              <Link to="/groceries">{t(strings.kitchen.manageShopping)}</Link>
            </footer>
          </section>
          <section className="kitchen-card kitchen-stock" aria-labelledby="kitchen-batches-heading">
            <div className="kitchen-card-heading"><h2 id="kitchen-batches-heading" tabIndex={-1}>{t(strings.kitchen.batches)}</h2><span>{t(strings.kitchen.batchCount, { count: batches.length })}</span></div>
            {batches.length ? <ul aria-label={t(strings.kitchen.preparedPortions)}>{batches.map((batch) => {
              const recipe = recipes.find((item) => item.id === batch.recipeId);
              const availableUnit = batch.unit === "servings" ? t(strings.kitchen.servingUnit, { count: Number(batch.availableAmount) }) : batch.unit;
              const yieldUnit = batch.unit === "servings" ? t(strings.kitchen.servingUnit, { count: Number(batch.yieldAmount) }) : batch.unit;
              return <li key={batch.id}><div><h3>{recipe?.name ?? t(strings.kitchen.savedRecipe)}</h3><p>{t(strings.kitchen.batchYield, { amount: batch.yieldAmount, unit: yieldUnit, revision: batch.recipeRevision.toString() })}</p></div><strong>{t(strings.kitchen.quantityWithUnit, { amount: batch.availableAmount, unit: availableUnit })}<span>{t(strings.kitchen.remaining)}</span></strong></li>;
            })}</ul> : <div className="kitchen-empty"><h3>{t(strings.kitchen.noBatches)}</h3><p>{t(strings.kitchen.batchesHelp)}</p><Link to="/meals">{t(strings.kitchen.browseMeals)}</Link></div>}
          </section>
          <KitchenAcquisitions workspaceId={workspaceId} names={ingredientNames} stockVersion={events.length} />
        </div>}

        {tab === "equipment" && <KitchenEquipment profile={profile} onSaved={setProfile} />}
        {tab === "preferences" && <KitchenPreferences profile={profile} recipes={recipes} meal={priorityMeal} onSaved={setProfile} />}
      </div>
    </>}
    </Stack>
  </section>;
}
