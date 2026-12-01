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
import { useTranslation } from "../../i18n";
import { priorityMealFromSearch } from "../../lib/priorityScope";
import { ActualDraftReview } from "../offline/ActualDraftReview";
import { connectionFailed, isOnline, useActualDrafts, type StockDraft } from "../offline/actualDrafts";
import { itemStockEventIds, latestStockLots, summarizeStockAmount, summarizeStockDraft, validateStockDraft } from "../offline/revalidateActualDrafts";
import { EquipmentScene } from "./EquipmentScene";
import { KitchenPreferences } from "./KitchenPreferences";
import "./kitchen-on-hand.css";

type KitchenState = "loading" | "ready" | "error";
type KitchenTab = "on-hand" | "equipment" | "preferences";
type EquipmentCategory = "Appliances" | "Cookware" | "Tools";
type StorageFilter = "all" | "fridge" | "freezer" | "pantry";
const storageLabels: Record<Exclude<StorageFilter, "all"> | "", string> = { fridge: "Fridge", freezer: "Freezer", pantry: "Pantry", "": "Storage not recorded" };

const applianceChoices = [
  { id: "stove", label: "Cooktop" },
  { id: "oven", label: "Oven" },
  { id: "microwave", label: "Microwave" },
  { id: "air_fryer", label: "Air fryer" },
  { id: "rice_cooker", label: "Rice cooker" },
  { id: "slow_cooker", label: "Slow cooker" },
  { id: "blender", label: "Blender" },
] as const;
const cookwareChoices = [
  { id: "frying_pan", label: "Frying pan" }, { id: "saucepan", label: "Saucepan" },
  { id: "stockpot", label: "Stockpot" }, { id: "baking_sheet", label: "Baking sheet" },
] as const;
const toolChoices = [
  { id: "chef_knife", label: "Chef’s knife" }, { id: "cutting_board", label: "Cutting board" },
  { id: "mixing_bowl", label: "Mixing bowl" }, { id: "spatula", label: "Spatula" },
] as const;
const tabs: { id: KitchenTab; label: string }[] = [
  { id: "on-hand", label: "On hand" },
  { id: "equipment", label: "Equipment" },
  { id: "preferences", label: "Preferences" },
];
const equipmentCategories: EquipmentCategory[] = ["Appliances", "Cookware", "Tools"];
const deviceCapabilities: Record<string, Array<{ id: string; label: string }>> = {
  range: [{ id: "cooktop", label: "Cooktop" }, { id: "oven", label: "Oven" }],
  multicooker: [{ id: "pressure_cook", label: "Pressure cook" }, { id: "slow_cook", label: "Slow cook" }, { id: "saute", label: "Sauté" }, { id: "rice_cook", label: "Rice cook" }],
  microwave: [{ id: "microwave_heat", label: "Microwave heat" }],
  other: [{ id: "custom", label: "Custom function" }],
};

function moveTabFocus<T extends string>(event: KeyboardEvent<HTMLButtonElement>, items: readonly T[], selected: T, select: (item: T) => void, prefix: string) {
  const current = items.indexOf(selected);
  let next = current;
  if (event.key === "ArrowRight" || event.key === "ArrowDown") next = (current + 1) % items.length;
  else if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = (current + items.length - 1) % items.length;
  else if (event.key === "Home") next = 0;
  else if (event.key === "End") next = items.length - 1;
  else return;
  event.preventDefault();
  select(items[next]!);
  document.getElementById(`${prefix}${items[next]}`)?.focus();
}

export function KitchenPage() {
  const { t } = useTranslation();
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
  const [stockStorage, setStockStorage] = useState<Exclude<StorageFilter, "all">>("pantry");
  const [bestBeforeDate, setBestBeforeDate] = useState("");
  const [useSoon, setUseSoon] = useState(false);
  const [adjustingEventId, setAdjustingEventId] = useState("");
  const [movingStorage, setMovingStorage] = useState<Record<string, Exclude<StorageFilter, "all">>>({});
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
      setError(reason instanceof Error ? reason.message : "Unable to load Kitchen inventory.");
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
      setError(reason instanceof Error ? reason.message : "Equipment selection could not be saved.");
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
      setError(reason instanceof Error ? reason.message : `${category} selection could not be saved.`);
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
    const devices = [...(profile.kitchenDevices ?? []).filter((device) => device.id !== deviceID), { id, type: deviceType, count: Number(deviceCount), capacity: deviceCapacity.trim(), capabilities: deviceFunctions }];
    try {
      const result = await saveKitchenDevices(profile.workspaceId, devices);
      setProfile(result);
      clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : "Physical device could not be saved.");
    } finally { setSavingDevices(false); }
  }

  async function removeDevice(id: string) {
    if (!profile || savingDevices) return;
    setSavingDevices(true); setError("");
    try {
      const result = await saveKitchenDevices(profile.workspaceId, (profile.kitchenDevices ?? []).filter((device) => device.id !== id));
      setProfile(result);
      if (deviceID === id) clearDeviceDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : "Physical device could not be removed.");
    } finally { setSavingDevices(false); }
  }

  function editDevice(device: Profile["kitchenDevices"][number]) {
    setDeviceID(device.id); setDeviceType(device.type); setDeviceCount(String(device.count));
    setDeviceCapacity(device.capacity); setDeviceFunctions([...device.capabilities]);
  }

  function equipmentTiles(choices: readonly { id: string; label: string }[], selectedIds: string[], toggle: (id: string) => void) {
    return <div className="kitchen-equipment-tiles">{choices.map((choice) => {
      const selected = selectedIds.includes(choice.id);
      return <button key={choice.id} type="button" className={selected ? "is-selected" : ""} aria-pressed={selected} aria-label={`${selected ? "Remove" : "Select"} ${choice.label}`} disabled={!profile || Boolean(savingAppliance)} onClick={() => toggle(choice.id)}><span className="kitchen-equipment-icon" aria-hidden="true">{selected ? "✓" : "+"}</span><strong>{choice.label}</strong><small>{savingAppliance === choice.id ? "Saving…" : selected ? "Selected" : "Not selected"}</small></button>;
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
      setError(reason instanceof Error ? reason.message : "Stock evidence could not be saved.");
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
    setStockStorage(event.storage === "fridge" || event.storage === "freezer" ? event.storage : "pantry");
    setBestBeforeDate(event.bestBeforeDate);
    setUseSoon(event.useSoon);
    setAdjustingEventId(event.id);
    setStockFormOpen(true);
  }

  const localNow = new Date();
  const today = `${localNow.getFullYear()}-${String(localNow.getMonth() + 1).padStart(2, "0")}-${String(localNow.getDate()).padStart(2, "0")}`;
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
  function eventStatus(event: InventoryEvent) {
    if (event.kind === "purchase_reversal") return "Reversed";
    if (event.amountMode === "out") return "Out";
    if (event.useSoon || dateDerivedUseSoon(event)) return event.useSoon ? "Use soon · set by you" : "Use soon · based on recorded date";
    if (event.amountMode === "unknown") return "Unknown";
    return "Available";
  }
  const latestCheck = events.filter((event) => event.kind === "assertion").reduce((latest, event) => event.createdAt > latest ? event.createdAt : latest, "");
  const searchTerm = inventorySearch.trim().toLocaleLowerCase();
  const inventoryEvents = currentLots.filter((event) => (storageFilter === "all" || event.storage === storageFilter) && (!searchTerm || event.itemId.toLocaleLowerCase().includes(searchTerm)));
  function inventoryEventRow(event: InventoryEvent) {
    const status = eventStatus(event);
    const storage = movingStorage[event.id] ?? (event.storage === "fridge" || event.storage === "freezer" ? event.storage : "pantry");
    return <li key={event.lotId || event.id} className="kitchen-stock-row">
      <div className="kitchen-stock-name">
        <strong>{event.itemId}</strong>
        <span>{event.kind.replace(/_/g, " ")} · {new Date(event.createdAt).toLocaleDateString()}</span>
        <span className="kitchen-stock-status" data-use-soon={status.startsWith("Use soon")}>{status}</span>
      </div>
      <div className="kitchen-stock-quantity">
        <strong>{summarizeStockAmount(event)}</strong>
        {event.bestBeforeDate && <span>Best before {event.bestBeforeDate}</span>}
      </div>
      {event.kind !== "purchase_reversal" && <details className="kitchen-stock-actions">
        <summary aria-label={`Actions for ${event.itemId}`}>Actions <ChevronDown aria-hidden="true" /></summary>
        <div className="kitchen-stock-actions-content">
          <button type="button" className="kitchen-stock-secondary" onClick={(click) => prepareAmountAdjustment(event, click.currentTarget)}>Adjust amount</button>
          <div className="kitchen-stock-move">
            <label className="kitchen-stock-field">Move to<select aria-label={`Move ${event.itemId} to storage`} value={storage} onChange={(change) => setMovingStorage((current) => ({ ...current, [event.id]: change.target.value as Exclude<StorageFilter, "all"> }))}><option value="fridge">Fridge</option><option value="freezer">Freezer</option><option value="pantry">Pantry</option></select></label>
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || storage === event.storage} onClick={() => void recordEvidenceRevision(event, { storage })}>Save storage change</button>
          </div>
          <div className="kitchen-stock-action-buttons">
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || event.amountMode === "out"} onClick={() => void recordEvidenceRevision(event, { amountMode: "out", amount: "unknown", unit: "", useSoon: false })}>Mark out</button>
            <button type="button" className="kitchen-stock-secondary" disabled={savingStock || event.useSoon} onClick={() => void recordEvidenceRevision(event, { useSoon: true })}>Flag use soon</button>
          </div>
          <details><summary>View evidence</summary><p>Recorded {new Date(event.createdAt).toLocaleString()} · {storageLabels[event.storage as Exclude<StorageFilter, "all"> | ""] ?? "Storage not recorded"} · {event.amountMode}{event.expression ? `: ${event.expression}` : ""}.</p></details>
        </div>
      </details>}
    </li>;
  }

  const stockReview = <ActualDraftReview title={t(strings.actualDrafts.stockTitle)} {...stockDrafts}
    summarize={summarizeStockDraft} validate={(draft) => validateStockDraft(draft, setEvents)} confirm={confirmStock} />;
  const selectedApplianceLabels = appliances.map((id) => applianceChoices.find((choice) => choice.id === id)?.label ?? id.replace(/_/g, " "));
  return <section className="kitchen-page" aria-labelledby="kitchen-heading">
    <header className={tab === "preferences" ? "kitchen-heading kitchen-preferences-heading" : "kitchen-heading"}>
      <div>{tab === "equipment" && <p>Your kitchen</p>}<h1 id="kitchen-heading">{tab === "on-hand" ? "Your kitchen" : tab === "equipment" ? "Your kitchen, your methods" : t(strings.kitchenPreferences.heading)}</h1><span>{tab === "on-hand" ? "On hand · recorded stock evidence" : tab === "equipment" ? selectedApplianceLabels.length ? `Selected: ${selectedApplianceLabels.join(", ")}` : "No appliance capabilities selected" : t(strings.kitchenPreferences.lead)}</span></div>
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
      >{!stockFormOpen && <Plus aria-hidden="true" />}{stockFormOpen ? "Close editor" : "Add ingredient"}</button> : tab === "equipment" && <Link to="/groceries">Open groceries</Link>}
    </header>
    {state === "loading" && <p role="status" className="kitchen-state">Loading your saved kitchen…</p>}
    {state === "error" && <p role="alert" className="kitchen-state">{error}</p>}
    {state !== "ready" && stockReview}
    {state === "ready" && <>
      <nav className="kitchen-tabs" aria-label="Kitchen sections" role="tablist">
        {tabs.map((item) => <button key={item.id} id={`kitchen-tab-${item.id}`} type="button" role="tab" tabIndex={tab === item.id ? 0 : -1} aria-selected={tab === item.id} aria-controls="kitchen-panel" onKeyDown={(event) => moveTabFocus(event, tabs.map((entry) => entry.id), tab, setTab, "kitchen-tab-")} onClick={() => setTab(item.id)}>{item.label}</button>)}
      </nav>
      {error && !(tab === "on-hand" && stockFormOpen) && <p role="alert" className="kitchen-inline-error">{error}</p>}
      <div id="kitchen-panel" role="tabpanel" aria-labelledby={`kitchen-tab-${tab}`} className="kitchen-panel">
        {tab === "on-hand" && <div className="kitchen-on-hand">
          <section className="kitchen-ingredients" aria-labelledby="kitchen-ingredients-heading">
            <div className="kitchen-ingredients-heading">
              <div><h2 id="kitchen-ingredients-heading">Ingredients</h2>
                <p>Last checked: {latestCheck ? new Date(latestCheck).toLocaleString() : "No check recorded"}</p>
              </div>
              <a className="kitchen-batches-jump" href={currentPageFragment("kitchen-batches-heading")}>Batches ({batches.length})</a>
            </div>
            <div id="kitchen-stock-editor" hidden={!stockFormOpen}>
              {stockFormOpen && <form className="kitchen-stock-form" aria-label={adjustingEventId ? "Adjust ingredient amount" : "Add ingredient"} onSubmit={(event) => void addStockAssertion(event)}>
                <h3>{adjustingEventId ? "Adjust ingredient amount" : "Record an ingredient"}</h3>
                <div className="kitchen-stock-fields">
                  <label className="kitchen-stock-field">Ingredient<input ref={ingredientInput} required readOnly={Boolean(adjustingEventId)} value={stockItem} onChange={(event) => setStockItem(event.target.value)} placeholder="e.g. rice" /></label>
                  <label className="kitchen-stock-field">Storage<select value={stockStorage} onChange={(event) => setStockStorage(event.target.value as Exclude<StorageFilter, "all">)}><option value="fridge">Fridge</option><option value="freezer">Freezer</option><option value="pantry">Pantry</option></select></label>
                  <label className="kitchen-stock-field">Amount mode<select ref={amountModeInput} value={stockMode} onChange={(event) => setStockMode(event.target.value as InventoryAmountMode)}><option value="exact">Exact</option><option value="estimated">Estimated</option><option value="qualitative">Qualitative</option><option value="out">Out</option><option value="unknown">Unknown</option></select></label>
                  {(stockMode === "exact" || stockMode === "estimated") && <div className="kitchen-stock-number">
                    <label className="kitchen-stock-field">Amount<input required inputMode="decimal" value={stockAmount} onChange={(event) => setStockAmount(event.target.value)} placeholder="0" /></label>
                    <label className="kitchen-stock-field">Unit<input required value={stockUnit} onChange={(event) => setStockUnit(event.target.value)} placeholder="e.g. g" /></label>
                  </div>}
                  {stockMode === "qualitative" && <label className="kitchen-stock-field">Original expression<input required value={stockExpression} onChange={(event) => setStockExpression(event.target.value)} placeholder="e.g. half a bag" /></label>}
                  <label className="kitchen-stock-field">Best-before date<input type="date" value={bestBeforeDate} onChange={(event) => setBestBeforeDate(event.target.value)} /></label>
                  <label className="kitchen-stock-check"><input type="checkbox" checked={useSoon} onChange={(event) => setUseSoon(event.target.checked)} />Use soon (set by you)</label>
                </div>
                {error && <p role="alert" className="kitchen-inline-error">{error}</p>}
                <div className="kitchen-stock-action-buttons">
                  <button type="submit" className="kitchen-stock-primary" disabled={savingStock || !workspaceId}>{savingStock ? "Saving…" : !stockDrafts.online ? t(strings.actualDrafts.saveStock) : adjustingEventId ? "Save amount update" : "Add ingredient"}</button>
                  <button type="button" className="kitchen-stock-secondary" disabled={savingStock} onClick={closeStockForm}>Cancel</button>
                </div>
              </form>}
            </div>
            {stockReview}
            {useSoonItems.length > 0 && <section className="kitchen-use-soon" aria-label="Use soon">
              <div><h3>Use soon</h3><Link to={`/meals/explore?ingredients=${encodeURIComponent([...new Set(useSoonItems.map((event) => event.itemId))].join(","))}&rules=${encodeURIComponent(profile?.activeRules.join(",") ?? "")}`}>Find meals</Link></div>
              <p>Includes items you flag and best-before dates in the next 3 days.</p>
              <ul>{[...new Set(useSoonItems.map((event) => event.itemId))].map((item) => <li key={item}>{item} · {useSoonItems.some((event) => event.itemId === item && event.useSoon) ? "set by you" : "based on recorded date"}</li>)}</ul>
            </section>}
            <div className="kitchen-stock-filters">
              <label className="kitchen-stock-field">Search ingredients<span className="kitchen-stock-search"><Search aria-hidden="true" /><input type="search" value={inventorySearch} onChange={(event) => setInventorySearch(event.target.value)} placeholder="Search your stock" /></span></label>
              <div className="kitchen-storage-filters" aria-label="Storage filters" role="group">{(["all", "fridge", "freezer", "pantry"] as const).map((filter) => <button key={filter} type="button" aria-pressed={storageFilter === filter} onClick={() => setStorageFilter(filter)}>{filter === "all" ? "All" : storageLabels[filter]}</button>)}</div>
            </div>
            {inventoryEvents.length ? <div className="kitchen-stock-groups" aria-label="Inventory grouped by storage">{(["fridge", "freezer", "pantry", ""] as const).filter((storage) => inventoryEvents.some((event) => event.storage === storage)).map((storage) => <section key={storage || "unrecorded"}><h3>{storageLabels[storage]}</h3><ul>{inventoryEvents.filter((event) => event.storage === storage).map(inventoryEventRow)}</ul></section>)}</div> : <p className="kitchen-empty-copy">No ingredient evidence matches this search and storage filter. Add an ingredient or change the filter.</p>}
            <footer className="kitchen-stock-footer">
              <p>Each amount is recorded for one lot. Check the date before relying on it.</p>
              <Link to="/groceries">Manage shopping and receipts</Link>
            </footer>
          </section>
          <aside className="kitchen-card kitchen-stock" aria-labelledby="kitchen-batches-heading">
            <div className="kitchen-card-heading"><h2 id="kitchen-batches-heading" tabIndex={-1}>Prepared batches</h2><span>{batches.length} {batches.length === 1 ? "batch" : "batches"}</span></div>
            {batches.length ? <ul aria-label="Prepared portions">{batches.map((batch) => {
              const recipe = recipes.find((item) => item.id === batch.recipeId);
              const availableUnit = batch.unit === "servings" && batch.availableAmount === "1" ? "serving" : batch.unit;
              const yieldUnit = batch.unit === "servings" && batch.yieldAmount === "1" ? "serving" : batch.unit;
              return <li key={batch.id}><div><h3>{recipe?.name ?? "Saved recipe"}</h3><p>Measured yield {batch.yieldAmount} {yieldUnit} · Recipe revision {batch.recipeRevision.toString()}</p></div><strong>{batch.availableAmount} {availableUnit}<span>remaining</span></strong></li>;
            })}</ul> : <div className="kitchen-empty"><h3>No prepared portions yet</h3><p>Confirmed cooking yields appear here.</p><Link to="/meals">Browse your meals</Link></div>}
          </aside>
        </div>}

        {tab === "equipment" && <div className="kitchen-equipment-layout">
          <EquipmentScene selected={appliances.includes("stove")}
            disabled={!profile || Boolean(savingAppliance)} toggleCooktop={() => void toggleAppliance("stove")} />
          <article className="kitchen-card kitchen-equipment-panel">
            <div className="kitchen-card-heading"><div><p>Capabilities, not decoration</p><h2>Equipment</h2></div><Link to="/setup">Setup</Link></div>
            <nav className="kitchen-category-tabs" aria-label="Equipment categories" role="tablist">
              {equipmentCategories.map((category) => <button key={category} id={`equipment-tab-${category}`} type="button" role="tab" tabIndex={equipmentCategory === category ? 0 : -1} aria-selected={equipmentCategory === category} aria-controls="equipment-category-panel" onKeyDown={(event) => moveTabFocus(event, equipmentCategories, equipmentCategory, setEquipmentCategory, "equipment-tab-")} onClick={() => setEquipmentCategory(category)}>{category}</button>)}
            </nav>
            <div id="equipment-category-panel" role="tabpanel" aria-labelledby={`equipment-tab-${equipmentCategory}`}>{equipmentCategory === "Appliances" ? <>
              <p className="kitchen-section-note">Only saved choices are treated as available. Selecting a tile saves this capability to your existing profile.</p>
              <div className="kitchen-equipment-tiles" aria-label="Appliance capabilities">{applianceChoices.map((choice) => {
                const selected = appliances.includes(choice.id);
                return <button key={choice.id} type="button" className={selected ? "is-selected" : ""} aria-pressed={selected} aria-label={`${selected ? "Remove" : "Select"} ${choice.label}`} disabled={!profile || Boolean(savingAppliance)} onClick={() => void toggleAppliance(choice.id)}><span className="kitchen-equipment-icon" aria-hidden="true">{selected ? "✓" : "+"}</span><strong>{choice.label}</strong><small>{savingAppliance === choice.id ? "Saving…" : selected ? "Selected" : "Not selected"}</small></button>;
              })}</div>
              {!profile && <p className="kitchen-section-note">No saved profile exists yet. Choose equipment in setup before changing capabilities.</p>}
            </> : <><p className="kitchen-section-note">Choose the items you have. Selections save to this workspace profile.</p>{equipmentCategory === "Cookware" ? equipmentTiles(cookwareChoices, cookware, (id) => void toggleEquipment("Cookware", id)) : equipmentTiles(toolChoices, tools, (id) => void toggleEquipment("Tools", id))}{!profile && <p className="kitchen-section-note">No saved profile exists yet. Choose equipment in setup before changing capabilities.</p>}</>}</div>
            <section className="kitchen-device-details" aria-labelledby="kitchen-devices-heading">
              <div className="kitchen-card-heading"><div><p>Physical equipment</p><h3 id="kitchen-devices-heading">Devices</h3></div></div>
              <p className="kitchen-section-note">Record each appliance once, then select only the functions enabled on that device. Device records do not change capability category selections.</p>
              {profile?.kitchenDevices?.length ? <ul className="kitchen-device-list">{profile.kitchenDevices.map((device) => <li key={device.id}>
                <div><strong>{device.type === "multicooker" ? "Multicooker" : device.type === "range" ? "Range" : device.type}</strong><span>Identity: {device.id}</span><span>Count: {device.count} · Capacity: {device.capacity}</span><span>Enabled: {device.capabilities.length ? device.capabilities.map((id) => deviceCapabilities[device.type]?.find((option) => option.id === id)?.label ?? id).join(", ") : "No functions recorded"}</span></div>
                <div><button type="button" disabled={savingDevices} onClick={() => editDevice(device)}>Edit</button><button type="button" disabled={savingDevices} onClick={() => void removeDevice(device.id)}>Remove</button></div>
              </li>)}</ul> : <p className="kitchen-empty-copy">No physical devices recorded. Your capability selections remain separate.</p>}
              {profile ? <form className="kitchen-device-form" aria-label={deviceID ? "Edit physical device" : "Add physical device"} onSubmit={(event) => void saveDevice(event)}>
                <label>Device type<select value={deviceType} onChange={(event) => { setDeviceType(event.target.value); setDeviceFunctions([]); }}><option value="range">Range</option><option value="multicooker">Multicooker</option><option value="microwave">Microwave</option><option value="other">Other</option></select></label>
                <label>Count<input type="number" min="1" required value={deviceCount} onChange={(event) => setDeviceCount(event.target.value)} /></label>
                <label>Capacity<input required value={deviceCapacity} onChange={(event) => setDeviceCapacity(event.target.value)} placeholder="e.g. 6 qt or 5 burners" /></label>
                <fieldset><legend>Enabled functions</legend>{deviceCapabilities[deviceType]?.map((capability) => <label key={capability.id}><input type="checkbox" checked={deviceFunctions.includes(capability.id)} onChange={(event) => setDeviceFunctions((current) => event.target.checked ? [...current, capability.id] : current.filter((value) => value !== capability.id))} />{capability.label}</label>)}</fieldset>
                <button type="submit" disabled={savingDevices}>{savingDevices ? "Saving…" : deviceID ? "Save device" : "Add device"}</button>
                {deviceID && <button type="button" onClick={clearDeviceDraft}>Cancel edit</button>}
              </form> : <p className="kitchen-section-note">Complete setup before recording physical devices.</p>}
            </section>
            <p className="kitchen-note">Physical devices and preparation capabilities are distinct. A selected cooktop does not imply an oven.</p>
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
