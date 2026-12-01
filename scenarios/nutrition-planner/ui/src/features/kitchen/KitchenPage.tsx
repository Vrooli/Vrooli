import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { currentPageFragment } from "../../lib/currentPageFragment";
import { ChevronDown, Plus, Search } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { listInventoryBatches, listInventoryEvents, recordInventoryEvent, type InventoryAmountMode, type InventoryBatch, type InventoryEvent } from "../../api/inventory";
import { listRecipes } from "../../api/recipes";
import { applyProfile, getProfile, saveKitchenDevices } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { getCurrentLocale, i18n, useTranslation } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { priorityMealFromSearch } from "../../lib/priorityScope";
import { ActualDraftReview } from "../offline/ActualDraftReview";
import { connectionFailed, isOnline, useActualDrafts, type StockDraft } from "../offline/actualDrafts";
import { itemStockEventIds, latestStockLots, summarizeStockAmount, summarizeStockDraft, validateStockDraft } from "../offline/revalidateActualDrafts";
import { EquipmentScene } from "./EquipmentScene";
import { KitchenPreferences } from "./KitchenPreferences";
import "./kitchen-on-hand.css";

type KitchenKey = (typeof strings.kitchen)[keyof typeof strings.kitchen];
type KitchenState = "loading" | "ready" | "error";
type KitchenTab = "on-hand" | "equipment" | "preferences";
type EquipmentCategory = "Appliances" | "Cookware" | "Tools";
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
const knownEventLabels: Record<string, KitchenKey | undefined> = {
  assertion: strings.kitchen.assertionEvent, purchase: strings.kitchen.purchaseEvent, purchase_reversal: strings.kitchen.reversalEvent,
};

function isStorage(value: string): value is Storage {
  return storageChoices.some((storage) => storage === value);
}

const applianceChoices = [
  { id: "stove", label: strings.kitchen.cooktop },
  { id: "oven", label: strings.kitchen.oven },
  { id: "microwave", label: strings.kitchen.microwave },
  { id: "air_fryer", label: strings.kitchen.airFryer },
  { id: "rice_cooker", label: strings.kitchen.riceCooker },
  { id: "slow_cooker", label: strings.kitchen.slowCooker },
  { id: "blender", label: strings.kitchen.blender },
] as const;
const cookwareChoices = [
  { id: "frying_pan", label: strings.kitchen.fryingPan }, { id: "saucepan", label: strings.kitchen.saucepan },
  { id: "stockpot", label: strings.kitchen.stockpot }, { id: "baking_sheet", label: strings.kitchen.bakingSheet },
] as const;
const toolChoices = [
  { id: "chef_knife", label: strings.kitchen.chefsKnife }, { id: "cutting_board", label: strings.kitchen.cuttingBoard },
  { id: "mixing_bowl", label: strings.kitchen.mixingBowl }, { id: "spatula", label: strings.kitchen.spatula },
] as const;
const tabs = [
  { id: "on-hand", label: strings.kitchen.onHand },
  { id: "equipment", label: strings.kitchen.equipment },
  { id: "preferences", label: strings.kitchenPreferences.heading },
] as const;
const equipmentCategoryLabels: Record<EquipmentCategory, KitchenKey> = {
  Appliances: strings.kitchen.appliances, Cookware: strings.kitchen.cookware, Tools: strings.kitchen.tools,
};
const equipmentCategories = ["Appliances", "Cookware", "Tools"] as const;
const deviceTypeLabels: Record<string, KitchenKey | undefined> = {
  range: strings.kitchen.range, multicooker: strings.kitchen.multicooker, microwave: strings.kitchen.microwave, other: strings.kitchen.otherDevice,
};
const deviceCapabilities: Record<string, Array<{ id: string; label: KitchenKey }> | undefined> = {
  range: [{ id: "cooktop", label: strings.kitchen.cooktop }, { id: "oven", label: strings.kitchen.oven }],
  multicooker: [{ id: "pressure_cook", label: strings.kitchen.pressureCook }, { id: "slow_cook", label: strings.kitchen.slowCook }, { id: "saute", label: strings.kitchen.saute }, { id: "rice_cook", label: strings.kitchen.riceCook }],
  microwave: [{ id: "microwave_heat", label: strings.kitchen.microwaveHeat }],
  other: [{ id: "custom", label: strings.kitchen.customFunction }],
};

function moveTabFocus<T extends string>(event: KeyboardEvent<HTMLButtonElement>, items: readonly T[], selected: T, select: (item: T) => void, prefix: string) {
  const current = items.indexOf(selected);
  const inlineStep = event.currentTarget.closest("[dir]")?.getAttribute("dir") === "rtl" ? -1 : 1;
  let next = current;
  if (event.key === "ArrowRight") next = (current + inlineStep + items.length) % items.length;
  else if (event.key === "ArrowLeft") next = (current - inlineStep + items.length) % items.length;
  else if (event.key === "ArrowDown") next = (current + 1) % items.length;
  else if (event.key === "ArrowUp") next = (current + items.length - 1) % items.length;
  else if (event.key === "Home") next = 0;
  else if (event.key === "End") next = items.length - 1;
  else return;
  event.preventDefault();
  const item = items[next];
  if (!item) return;
  select(item);
  document.getElementById(`${prefix}${item}`)?.focus();
}

export function KitchenPage() {
  const { t } = useTranslation();
  const locale = getCurrentLocale();
  const [state, setState] = useState<KitchenState>("loading");
  const [error, setError] = useState("");
  const [batches, setBatches] = useState<InventoryBatch[]>([]);
  const [events, setEvents] = useState<InventoryEvent[]>([]);
  const [recipes, setRecipes] = useState<Recipe[]>([]);
  const [profile, setProfile] = useState<Profile>();
  const [appliances, setAppliances] = useState<string[]>([]);
  const [cookware, setCookware] = useState<string[]>([]);
  const [tools, setTools] = useState<string[]>([]);
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get("tab");
  const tab = requestedTab === "equipment" || requestedTab === "preferences" ? requestedTab : "on-hand";
  const priorityMeal = priorityMealFromSearch(searchParams);
  const [equipmentCategory, setEquipmentCategory] = useState<EquipmentCategory>("Appliances");
  const [savingAppliance, setSavingAppliance] = useState("");
  const [deviceID, setDeviceID] = useState("");
  const [deviceType, setDeviceType] = useState("range");
  const [deviceCount, setDeviceCount] = useState("1");
  const [deviceCapacity, setDeviceCapacity] = useState("");
  const [deviceFunctions, setDeviceFunctions] = useState<string[]>([]);
  const [savingDevices, setSavingDevices] = useState(false);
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
      setAppliances(savedProfile?.appliances ?? []);
      setCookware(savedProfile?.cookware ?? []);
      setTools(savedProfile?.tools ?? []);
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

  async function toggleAppliance(appliance: string) {
    if (!profile || savingAppliance) return;
    const previous = appliances;
    const next = previous.includes(appliance)
      ? previous.filter((value) => value !== appliance)
      : [...previous, appliance];
    setAppliances(next);
    setSavingAppliance(appliance);
    setError("");
    try {
      const result = await applyProfile({
        workspaceId: profile.workspaceId,
        expectedRevision: profile.revision,
        preset: profile.preset,
        excludedGroups: profile.excludedGroups,
        allergies: profile.allergies,
        appliances: next,
        cookware: profile.cookware,
        tools: profile.tools,
        costWeight: profile.costWeight,
        effortWeight: profile.effortWeight,
        varietyWeight: profile.varietyWeight,
      });
      setProfile(result.profile);
      setAppliances(result.profile.appliances);
    } catch (reason: unknown) {
      setAppliances(previous);
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.equipmentSaveError));
    } finally {
      setSavingAppliance("");
    }
  }

  async function toggleEquipment(category: "Cookware" | "Tools", id: string) {
    if (!profile || savingAppliance) return;
    const previous = category === "Cookware" ? cookware : tools;
    const next = previous.includes(id) ? previous.filter((value) => value !== id) : [...previous, id];
    const update = category === "Cookware" ? setCookware : setTools;
    update(next);
    setSavingAppliance(id);
    setError("");
    try {
      const result = await applyProfile({
        workspaceId: profile.workspaceId, expectedRevision: profile.revision, preset: profile.preset,
        excludedGroups: profile.excludedGroups, allergies: profile.allergies,
        appliances: profile.appliances, cookware: category === "Cookware" ? next : profile.cookware,
        tools: category === "Tools" ? next : profile.tools,
        costWeight: profile.costWeight, effortWeight: profile.effortWeight, varietyWeight: profile.varietyWeight,
      });
      setProfile(result.profile);
      setAppliances(result.profile.appliances);
      setCookware(result.profile.cookware);
      setTools(result.profile.tools);
    } catch (reason: unknown) {
      update(previous);
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.categorySaveError, { category: t(equipmentCategoryLabels[category]) }));
    } finally {
      setSavingAppliance("");
    }
  }

  function clearDeviceDraft() {
    setDeviceID(""); setDeviceType("range"); setDeviceCount("1"); setDeviceCapacity(""); setDeviceFunctions([]);
  }

  async function saveDevice(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!profile || savingDevices) return;
    setSavingDevices(true); setError("");
    const id = deviceID || `device-${crypto.randomUUID()}`;
    const devices = [...profile.kitchenDevices.filter((device) => device.id !== deviceID), { id, type: deviceType, count: Number(deviceCount), capacity: deviceCapacity.trim(), capabilities: deviceFunctions }];
    try {
      const result = await saveKitchenDevices(profile.workspaceId, devices);
      setProfile(result);
      clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.deviceSaveError));
    } finally { setSavingDevices(false); }
  }

  async function removeDevice(id: string) {
    if (!profile || savingDevices) return;
    setSavingDevices(true); setError("");
    try {
      const result = await saveKitchenDevices(profile.workspaceId, profile.kitchenDevices.filter((device) => device.id !== id));
      setProfile(result);
      if (deviceID === id) clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.kitchen.deviceRemoveError));
    } finally { setSavingDevices(false); }
  }

  function editDevice(device: Profile["kitchenDevices"][number]) {
    setDeviceID(device.id); setDeviceType(device.type); setDeviceCount(String(device.count));
    setDeviceCapacity(device.capacity); setDeviceFunctions([...device.capabilities]);
  }

  function equipmentTiles(choices: readonly { id: string; label: KitchenKey }[], selectedIds: string[], toggle: (id: string) => void, label?: string) {
    return <div className="kitchen-equipment-tiles" role={label ? "group" : undefined} aria-label={label}>{choices.map((choice) => {
      const selected = selectedIds.includes(choice.id);
      return <button key={choice.id} type="button" className={selected ? "is-selected" : ""} aria-pressed={selected} aria-label={t(selected ? strings.kitchen.removeEquipment : strings.kitchen.selectEquipment, { equipment: t(choice.label) })} disabled={!profile || Boolean(savingAppliance)} onClick={() => toggle(choice.id)}><span className="kitchen-equipment-icon" aria-hidden="true">{selected ? "✓" : "+"}</span><strong>{t(choice.label)}</strong><small>{t(savingAppliance === choice.id ? strings.kitchen.saving : selected ? strings.kitchen.selected : strings.kitchen.notSelected)}</small></button>;
    })}</div>;
  }

  async function addStockAssertion(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!workspaceId || savingStock) return;
    const baseline = events.find((entry) => entry.id === adjustingEventId);
    const itemId = stockItem.trim();
    if (await saveStock({
        kind: "stock",
        workspaceId, id: `assertion-${crypto.randomUUID()}`, lotId: baseline?.lotId || baseline?.id || `lot-${crypto.randomUUID()}`, itemId,
        baseEventId: baseline?.id ?? "", matchingEventIds: baseline ? [] : itemStockEventIds(latestByLot, itemId),
        amount: stockMode === "exact" || stockMode === "estimated" ? stockAmount.trim() : "unknown",
        amountMode: stockMode, expression: stockMode === "qualitative" ? stockExpression.trim() : "",
        storage: stockStorage, bestBeforeDate, useSoon,
        unit: stockMode === "exact" || stockMode === "estimated" ? stockUnit.trim() : "",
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
  const latestByLot = latestStockLots(events);
  const currentLots = [...latestByLot.values()];
  const useSoonItems = currentLots.filter((event) => {
    if (!event.itemId) return false;
    if (event.amountMode === "out" || event.kind === "purchase_reversal") return false;
    if (event.useSoon) return true;
    return dateDerivedUseSoon(event);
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
  const inventoryEvents = currentLots.filter((event) => (storageFilter === "all" || event.storage === storageFilter) && (!searchTerm || event.itemId.toLocaleLowerCase().includes(searchTerm)));
  function inventoryEventRow(event: InventoryEvent) {
    const eventLabel = knownEventLabels[event.kind];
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
        <strong>{event.itemId}</strong>
        <span>{t(strings.kitchen.inventoryEvent, {
          event: eventLabel ? t(eventLabel) : event.kind.replace(/_/g, " "),
          date: new Date(event.createdAt).toLocaleDateString(locale),
        })}</span>
        <span className="kitchen-stock-status" data-use-soon={useSoon}>{eventStatus(event, useSoon)}</span>
      </div>
      <div className="kitchen-stock-quantity">
        <strong>{summarizeStockAmount(event)}</strong>
        {event.bestBeforeDate && <span>{t(strings.kitchen.bestBeforeValue, { date: event.bestBeforeDate })}</span>}
      </div>
      {event.kind !== "purchase_reversal" && <details className="kitchen-stock-actions">
        <summary aria-label={t(strings.kitchen.itemActions, { item: event.itemId })}>{t(strings.kitchen.actions)} <ChevronDown aria-hidden="true" /></summary>
        <div className="kitchen-stock-actions-content">
          <button type="button" className="kitchen-stock-secondary" onClick={(click) => prepareAmountAdjustment(event, click.currentTarget)}>{t(strings.kitchen.adjustAmount)}</button>
          <div className="kitchen-stock-move">
            <label className="kitchen-stock-field">{t(strings.kitchen.moveTo)}<select aria-label={t(strings.kitchen.moveIngredient, { item: event.itemId })} value={storage} onChange={(change) => {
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
    summarize={summarizeStockDraft} validate={(draft) => validateStockDraft(draft, setEvents)} confirm={confirmStock} />;
  const selectedApplianceLabels = appliances.map((id) => {
    const option = applianceChoices.find((choice) => choice.id === id);
    return option ? t(option.label) : id.replace(/_/g, " ");
  });
  const formatList = new Intl.ListFormat(locale, { type: "unit" });
  return <section className="kitchen-page" aria-labelledby="kitchen-heading">
    <header className={tab === "preferences" ? "kitchen-heading kitchen-preferences-heading" : "kitchen-heading"}>
      <div>{tab === "equipment" && <p>{t(strings.kitchen.title)}</p>}<h1 id="kitchen-heading">{t(tab === "on-hand" ? strings.kitchen.title : tab === "equipment" ? strings.kitchen.methodsTitle : strings.kitchenPreferences.heading)}</h1><span>{tab === "equipment" && selectedApplianceLabels.length
        ? t(strings.kitchen.selectedAppliances, { items: formatList.format(selectedApplianceLabels) })
        : t(tab === "on-hand" ? strings.kitchen.stockLead : tab === "equipment" ? strings.kitchen.noAppliances : strings.kitchenPreferences.lead)}</span></div>
      {tab === "on-hand" ? state === "ready" && <button
        type="button" className={`kitchen-stock-trigger ${stockFormOpen ? "kitchen-stock-secondary" : "kitchen-stock-primary"}`} ref={addStockButton}
        aria-controls="kitchen-stock-editor" aria-expanded={stockFormOpen} disabled={savingStock}
        onClick={() => {
          if (stockFormOpen) {
            closeStockForm();
          } else {
            returnStockFocus.current = addStockButton.current;
            setStockFormOpen(true);
          }
        }}
      >{!stockFormOpen && <Plus aria-hidden="true" />}{t(stockFormOpen ? strings.kitchen.closeEditor : strings.kitchen.addIngredient)}</button> : tab === "equipment" && <Link to="/groceries">{t(strings.kitchen.openGroceries)}</Link>}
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
            <div className="kitchen-ingredients-heading">
              <div><h2 id="kitchen-ingredients-heading">{t(strings.kitchen.ingredients)}</h2>
                <p>{t(strings.kitchen.lastChecked, { date: latestCheck ? new Date(latestCheck).toLocaleString(locale) : t(strings.kitchen.noCheck) })}</p>
              </div>
              <a className="kitchen-batches-jump" href={currentPageFragment("kitchen-batches-heading")}>{t(strings.kitchen.batchJump, { count: batches.length })}</a>
            </div>
            <div id="kitchen-stock-editor" hidden={!stockFormOpen}>
              {stockFormOpen && <form className="kitchen-stock-form" aria-label={t(adjustingEventId ? strings.kitchen.adjustIngredient : strings.kitchen.addIngredient)} onSubmit={(event) => void addStockAssertion(event)}>
                <h3>{t(adjustingEventId ? strings.kitchen.adjustIngredient : strings.kitchen.recordIngredient)}</h3>
                <div className="kitchen-stock-fields">
                  <label className="kitchen-stock-field">{t(strings.kitchen.ingredient)}<input ref={ingredientInput} required readOnly={Boolean(adjustingEventId)} value={stockItem} onChange={(event) => setStockItem(event.target.value)} placeholder={t(strings.kitchen.ingredientExample)} /></label>
                  <label className="kitchen-stock-field">{t(strings.kitchen.storage)}<select value={stockStorage} onChange={(event) => { if (isStorage(event.target.value)) setStockStorage(event.target.value); }}>{storageChoices.map((option) => <option key={option} value={option}>{t(storageLabels[option])}</option>)}</select></label>
                  <label className="kitchen-stock-field">{t(strings.kitchen.amountMode)}<select ref={amountModeInput} value={stockMode} onChange={(event) => setStockMode(event.target.value as InventoryAmountMode)}>{Object.entries(amountModeLabels).map(([mode, label]) => <option key={mode} value={mode}>{t(label)}</option>)}</select></label>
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
              <div><h3>{t(strings.kitchen.useSoon)}</h3><Link to={`/meals/explore?ingredients=${encodeURIComponent([...new Set(useSoonItems.map((event) => event.itemId))].join(","))}&rules=${encodeURIComponent(profile?.activeRules.join(",") ?? "")}`}>{t(strings.kitchen.findMeals)}</Link></div>
              <p>{t(strings.kitchen.useSoonHelp)}</p>
              <ul>{[...new Set(useSoonItems.map((event) => event.itemId))].map((item) => <li key={item}>{t(strings.kitchen.useSoonOrigin, { item, source: stockFlagSource(useSoonItems.some((event) => event.itemId === item && event.useSoon)) })}</li>)}</ul>
            </section>}
            <div className="kitchen-stock-filters">
              <label className="kitchen-stock-field">{t(strings.kitchen.searchIngredients)}<span className="kitchen-stock-search"><Search aria-hidden="true" /><input type="search" value={inventorySearch} onChange={(event) => setInventorySearch(event.target.value)} placeholder={t(strings.kitchen.searchHint)} /></span></label>
              <div className="kitchen-storage-filters" aria-label={t(strings.kitchen.storageFilters)} role="group">{(["all", ...storageChoices] as const).map((filter) => <button key={filter} type="button" aria-pressed={storageFilter === filter} onClick={() => setStorageFilter(filter)}>{t(filter === "all" ? strings.kitchen.all : storageLabels[filter])}</button>)}</div>
            </div>
            {inventoryEvents.length ? <div className="kitchen-stock-groups" role="group" aria-label={t(strings.kitchen.stockGroups)}>{([...storageChoices, ""] as const).filter((storage) => inventoryEvents.some((event) => event.storage === storage)).map((storage) => <section key={storage || "unrecorded"}><h3>{t(storageLabels[storage])}</h3><ul>{inventoryEvents.filter((event) => event.storage === storage).map(inventoryEventRow)}</ul></section>)}</div> : <p className="kitchen-empty-copy">{t(strings.kitchen.stockEmpty)}</p>}
            <footer className="kitchen-stock-footer">
              <p>{t(strings.kitchen.lotHelp)}</p>
              <Link to="/groceries">{t(strings.kitchen.manageShopping)}</Link>
            </footer>
          </section>
          <aside className="kitchen-card kitchen-stock" aria-labelledby="kitchen-batches-heading">
            <div className="kitchen-card-heading"><h2 id="kitchen-batches-heading" tabIndex={-1}>{t(strings.kitchen.batches)}</h2><span>{t(strings.kitchen.batchCount, { count: batches.length })}</span></div>
            {batches.length ? <ul aria-label={t(strings.kitchen.preparedPortions)}>{batches.map((batch) => {
              const recipe = recipes.find((item) => item.id === batch.recipeId);
              const availableUnit = batch.unit === "servings" ? t(strings.kitchen.servingUnit, { count: Number(batch.availableAmount) }) : batch.unit;
              const yieldUnit = batch.unit === "servings" ? t(strings.kitchen.servingUnit, { count: Number(batch.yieldAmount) }) : batch.unit;
              return <li key={batch.id}><div><h3>{recipe?.name ?? t(strings.kitchen.savedRecipe)}</h3><p>{t(strings.kitchen.batchYield, { amount: batch.yieldAmount, unit: yieldUnit, revision: batch.recipeRevision.toString() })}</p></div><strong>{t(strings.kitchen.quantityWithUnit, { amount: batch.availableAmount, unit: availableUnit })}<span>{t(strings.kitchen.remaining)}</span></strong></li>;
            })}</ul> : <div className="kitchen-empty"><h3>{t(strings.kitchen.noBatches)}</h3><p>{t(strings.kitchen.batchesHelp)}</p><Link to="/meals">{t(strings.kitchen.browseMeals)}</Link></div>}
          </aside>
        </div>}

        {tab === "equipment" && <div className="kitchen-equipment-layout">
          <EquipmentScene selected={appliances.includes("stove")}
            disabled={!profile || Boolean(savingAppliance)} toggleCooktop={() => void toggleAppliance("stove")} />
          <article className="kitchen-card kitchen-equipment-panel">
            <div className="kitchen-card-heading"><div><p>{t(strings.kitchen.capabilitiesHeading)}</p><h2>{t(strings.kitchen.equipment)}</h2></div><Link to="/setup">{t(strings.kitchen.setup)}</Link></div>
            <div className="kitchen-category-tabs" aria-label={t(strings.kitchen.equipmentCategories)} role="tablist">
              {equipmentCategories.map((category) => <button key={category} id={`equipment-tab-${category}`} type="button" role="tab" tabIndex={equipmentCategory === category ? 0 : -1} aria-selected={equipmentCategory === category} aria-controls="equipment-category-panel" onKeyDown={(event) => moveTabFocus(event, equipmentCategories, equipmentCategory, setEquipmentCategory, "equipment-tab-")} onClick={() => setEquipmentCategory(category)}>{t(equipmentCategoryLabels[category])}</button>)}
            </div>
            <div id="equipment-category-panel" role="tabpanel" aria-labelledby={`equipment-tab-${equipmentCategory}`}>{equipmentCategory === "Appliances" ? <>
              <p className="kitchen-section-note">{t(strings.kitchen.applianceHelp)}</p>
              {equipmentTiles(applianceChoices, appliances, (id) => void toggleAppliance(id), t(strings.kitchen.applianceCapabilities))}
              {!profile && <p className="kitchen-section-note">{t(strings.kitchen.needProfile)}</p>}
            </> : <><p className="kitchen-section-note">{t(strings.kitchen.equipmentHelp)}</p>{equipmentCategory === "Cookware" ? equipmentTiles(cookwareChoices, cookware, (id) => void toggleEquipment("Cookware", id)) : equipmentTiles(toolChoices, tools, (id) => void toggleEquipment("Tools", id))}{!profile && <p className="kitchen-section-note">{t(strings.kitchen.needProfile)}</p>}</>}</div>
            <section className="kitchen-device-details" aria-labelledby="kitchen-devices-heading">
              <div className="kitchen-card-heading"><div><p>{t(strings.kitchen.physicalEquipment)}</p><h3 id="kitchen-devices-heading">{t(strings.kitchen.devices)}</h3></div></div>
              <p className="kitchen-section-note">{t(strings.kitchen.deviceHelp)}</p>
              {profile?.kitchenDevices.length ? <ul className="kitchen-device-list">{profile.kitchenDevices.map((device) => {
                const type = deviceTypeLabels[device.type];
                const functions = device.capabilities.map((id) => {
                  const capability = deviceCapabilities[device.type]?.find((option) => option.id === id);
                  return capability ? t(capability.label) : id;
                });
                return <li key={device.id}>
                  <div><strong>{type ? t(type) : device.type}</strong>
                    <span>{t(strings.kitchen.identity, { id: device.id })}</span>
                    <span>{t(strings.kitchen.deviceDetails, { count: device.count, capacity: device.capacity })}</span>
                    <span>{t(strings.kitchen.deviceFunctions, { functions: functions.length ? formatList.format(functions) : t(strings.kitchen.noFunctions) })}</span>
                  </div>
                  <div>
                    <button type="button" disabled={savingDevices} onClick={() => editDevice(device)}>{t(strings.kitchen.editDevice)}</button>
                    <button type="button" disabled={savingDevices} onClick={() => void removeDevice(device.id)}>{t(strings.kitchen.removeDevice)}</button>
                  </div>
                </li>;
              })}</ul> : <p className="kitchen-empty-copy">{t(strings.kitchen.noDevices)}</p>}
              {profile ? <form className="kitchen-device-form" aria-label={t(deviceID ? strings.kitchen.editDeviceForm : strings.kitchen.addDeviceForm)} onSubmit={(event) => void saveDevice(event)}>
                <label>{t(strings.kitchen.deviceType)}<select value={deviceType} onChange={(event) => { setDeviceType(event.target.value); setDeviceFunctions([]); }}>{Object.entries(deviceTypeLabels).map(([id, label]) => <option key={id} value={id}>{label ? t(label) : id}</option>)}</select></label>
                <label>{t(strings.kitchen.count)}<input type="number" min="1" required value={deviceCount} onChange={(event) => setDeviceCount(event.target.value)} /></label>
                <label>{t(strings.kitchen.capacity)}<input required value={deviceCapacity} onChange={(event) => setDeviceCapacity(event.target.value)} placeholder={t(strings.kitchen.capacityExample)} /></label>
                <fieldset><legend>{t(strings.kitchen.enabledFunctions)}</legend>{deviceCapabilities[deviceType]?.map((capability) => <label key={capability.id}><input type="checkbox" checked={deviceFunctions.includes(capability.id)} onChange={(event) => setDeviceFunctions((current) => event.target.checked ? [...current, capability.id] : current.filter((value) => value !== capability.id))} />{t(capability.label)}</label>)}</fieldset>
                <button type="submit" disabled={savingDevices}>{t(savingDevices ? strings.kitchen.saving : deviceID ? strings.kitchen.saveDevice : strings.kitchen.addDevice)}</button>
                {deviceID && <button type="button" onClick={clearDeviceDraft}>{t(strings.kitchen.cancelEdit)}</button>}
              </form> : <p className="kitchen-section-note">{t(strings.kitchen.deviceSetup)}</p>}
            </section>
            <p className="kitchen-note">{t(strings.kitchen.deviceNote)}</p>
          </article>
        </div>}

        {tab === "preferences" && <KitchenPreferences profile={profile} recipes={recipes} meal={priorityMeal} onSaved={(saved) => {
          setProfile(saved);
          setAppliances(saved.appliances);
          setCookware(saved.cookware);
          setTools(saved.tools);
        }} />}
      </div>
    </>}
  </section>;
}
