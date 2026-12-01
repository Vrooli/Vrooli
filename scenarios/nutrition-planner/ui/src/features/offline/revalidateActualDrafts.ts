import { listInventoryEvents, type InventoryEvent } from "../../api/inventory";
import { getCoverage, type MealIntake } from "../../api/nutrition";
import { getPlan } from "../../api/planning";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { localDateString } from "../../lib/dates";
import type { DraftReview } from "./ActualDraftReview";
import { normalizeQuantity, type PortionDraft, type PortionState, type StockDraft } from "./actualDrafts";

const fresh = { fresh: true };

async function checkWorkspace(workspaceId: string) {
  const selected = await ensureWorkspace(fresh);
  if (selected.id !== workspaceId) throw new Error(i18n.t(strings.actualDrafts.differentWorkspace));
}

export function latestStockLots(events: InventoryEvent[]) {
  const latestByLot = new Map<string, InventoryEvent>();
  for (const event of events) {
    if (!event.itemId) continue;
    const key = event.lotId || event.id;
    const current = latestByLot.get(key);
    if (!current || stockEvidenceFollows(event, current)) latestByLot.set(key, event);
  }
  return latestByLot;
}

function stockEvidenceFollows(event: InventoryEvent, current: InventoryEvent) {
  const reversal = event.kind === "purchase_reversal";
  if (reversal !== (current.kind === "purchase_reversal")) return reversal;
  // API timestamps are UTC RFC3339Nano. Remove the suffix so a whole second
  // sorts ahead of every fractional instant within that same second.
  const nextTime = event.createdAt.replace(/Z$/, "");
  const currentTime = current.createdAt.replace(/Z$/, "");
  return nextTime > currentTime || nextTime === currentTime && event.id >= current.id;
}

export function itemStockEventIds(currentLots: ReadonlyMap<string, InventoryEvent>, itemId: string) {
  const itemKey = itemId.toLowerCase();
  return [...currentLots.values()].filter((event) => event.itemId.toLowerCase() === itemKey).map((event) => event.id).sort();
}

export function summarizeStockAmount(event: Pick<InventoryEvent, "kind" | "expression" | "amount" | "unit" | "amountMode">) {
  if (event.amountMode === "qualitative") return event.expression || "Qualitative amount not recorded";
  if (event.kind === "purchase_reversal") return "Reversed";
  if (event.amountMode === "out") return "Out";
  if (event.amountMode === "unknown" || !event.amount || event.amount === "unknown") return "Amount not set";
  return `${event.amountMode === "estimated" ? "About " : ""}${event.amount}${event.unit ? ` ${event.unit}` : ""}`;
}

export function summarizeStockDraft(draft: StockDraft) {
  const amount = summarizeStockAmount({ ...draft, kind: "assertion" });
  return `${draft.itemId} · ${amount} · ${draft.storage}${draft.bestBeforeDate ? ` · Best before ${draft.bestBeforeDate}` : ""}${draft.useSoon ? " · Use soon" : ""}`;
}

export async function validateStockDraft(draft: StockDraft, receiveEvents: (events: InventoryEvent[]) => void): Promise<DraftReview> {
  await checkWorkspace(draft.workspaceId);
  const events = await listInventoryEvents(draft.workspaceId, fresh);
  receiveEvents(events);
  if (events.some((event) => event.id === draft.id)) return { state: "recorded", message: i18n.t(strings.actualDrafts.stockRecorded) };

  const currentLots = latestStockLots(events);
  const current = currentLots.get(draft.lotId);
  const matchingEventIds = itemStockEventIds(currentLots, draft.itemId);
  if (draft.baseEventId
    ? current?.id !== draft.baseEventId || current.itemId !== draft.itemId || current.kind === "purchase_reversal"
    : current || matchingEventIds.join("\n") !== draft.matchingEventIds.join("\n")) {
    return { state: "conflict", message: i18n.t(strings.actualDrafts.stockChanged) };
  }
  return {
    state: "ready",
    message: current
      ? i18n.t(strings.actualDrafts.stockCurrent, { amount: summarizeStockAmount(current), storage: current.storage || i18n.t(strings.actualDrafts.noStorage) })
      : `${i18n.t(strings.actualDrafts.stockNew, { item: draft.itemId })} ${i18n.t(matchingEventIds.length ? strings.actualDrafts.stockExisting : strings.actualDrafts.stockNone, { count: matchingEventIds.length })}`,
  };
}

export function recordedPortion(intake?: MealIntake): PortionState | null {
  return intake ? {
    recipeId: intake.recipeId, recipeRevision: String(intake.recipeRevision),
    quantity: normalizeQuantity(intake.quantity), remainingQuantity: normalizeQuantity(intake.remainingQuantity),
  } : null;
}

function samePortion(left: PortionState | null, right: PortionState | null) {
  if (!left || !right) return left === right;
  return left.recipeId === right.recipeId && left.recipeRevision === right.recipeRevision
    && normalizeQuantity(left.quantity) === normalizeQuantity(right.quantity) && normalizeQuantity(left.remainingQuantity) === normalizeQuantity(right.remainingQuantity);
}

export function summarizePortionDraft(draft: PortionDraft) {
  return i18n.t(draft.undo ? strings.actualDrafts.undoSummary : strings.actualDrafts.portionSummary, {
    name: draft.recipeName, date: draft.date, slot: draft.slotName, quantity: draft.quantity, remaining: draft.remainingQuantity,
  });
}

export async function validatePortionDraft(draft: PortionDraft): Promise<DraftReview> {
  await checkWorkspace(draft.workspaceId);
  const range = { workspaceId: draft.workspaceId, fromDate: draft.date, toDate: draft.date };
  const [plan, days] = await Promise.all([
    getPlan(range, fresh),
    getCoverage({ ...range, localDate: localDateString() }, fresh),
  ]);
  const meal = plan.draft.occurrences.find((item) => item.date === draft.date && (item.slotName ?? "meal") === draft.slotName);
  const day = days.find((item) => item.date === draft.date);
  if (!day) return { state: "conflict", message: i18n.t(strings.actualDrafts.intakeUnavailable) };
  const current = recordedPortion(day.mealIntakes.find((item) => item.slotName === draft.slotName));
  if (samePortion(current, draft.undo ? null : draft)) {
    return { state: "recorded", message: i18n.t(draft.undo ? strings.actualDrafts.undoRecorded : strings.actualDrafts.portionRecorded) };
  }
  if (!plan.hasPlan || String(plan.draft.currentRevision) !== draft.planRevision || meal?.recipeId !== draft.recipeId
    || String(meal.recipeRevision) !== draft.recipeRevision || normalizeQuantity(meal.quantity ?? "") !== normalizeQuantity(draft.plannedQuantity)
    || !samePortion(current, draft.previous)) {
    return { state: "conflict", message: i18n.t(strings.actualDrafts.portionChanged) };
  }
  return {
    state: "ready",
    message: current
      ? i18n.t(draft.undo ? strings.actualDrafts.undoCurrent : strings.actualDrafts.portionCurrent, { quantity: current.quantity, remaining: current.remainingQuantity })
      : i18n.t(strings.actualDrafts.portionNew, { planned: draft.plannedQuantity, quantity: draft.quantity, remaining: draft.remainingQuantity }),
  };
}
