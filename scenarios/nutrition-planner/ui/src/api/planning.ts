import { createClient } from "@connectrpc/connect";
import { PlanningService } from "@vrooli/proto-types/nutrition-planner/v1/planning/planning_pb";
import { freshTransport, transport, type ReadOptions } from "./client";
import type { CoverageSlice } from "./nutrition";

const client = createClient(PlanningService, transport);
const freshClient = createClient(PlanningService, freshTransport);
export type ExploreFitReason = { code: string; rule: string; reference: string; message: string; methodId: string };
export type ExploreMethodAssessment = { methodId: string; methodName: string; status: string; reasons: ExploreFitReason[] };
export type ExploreRecipe = { recipeId: string; name: string; recipeRevision: bigint; fitReasons: ExploreFitReason[]; methodAssessments: ExploreMethodAssessment[]; summary: string };
export async function exploreRecipes(workspaceId: string, recommendationDate?: string, recommendationSlotName?: string): Promise<{ planRevision: bigint; profileRevision: bigint; profileConfigured: boolean; householdServings?: number; candidates: ExploreRecipe[]; blockingReasons: ExploreFitReason[]; savedRecipeCount: number }> {
  const response = await client.exploreRecipes({ workspaceId, ...(recommendationDate && { recommendationDate }), ...(recommendationSlotName && { recommendationSlotName }) });
  const mapReason = (reason: ExploreFitReason) => ({ code: reason.code, rule: reason.rule, reference: reason.reference, message: reason.message, methodId: reason.methodId });
  return { planRevision: response.planRevision, profileRevision: response.profileRevision, profileConfigured: response.profileConfigured, candidates: response.candidates.map((item) => ({ recipeId: item.recipeId, name: item.name, recipeRevision: item.recipeRevision, fitReasons: item.fitReasons.map(mapReason), methodAssessments: item.methodAssessments.map((method) => ({ methodId: method.methodId, methodName: method.methodName, status: method.status, reasons: method.reasons.map(mapReason) })), summary: item.summary })), blockingReasons: response.blockingReasons.map(mapReason), savedRecipeCount: response.savedRecipeCount, householdServings: response.householdServings };
}
export type PlanOccurrence = { date: string; slotName?: string; mode?: string; quantity?: string; householdQuantity?: string; recipeId: string; recipeRevision?: number; recipeName: string; leftoverSourceDate?: string; leftoverSourceSlot?: string; reason: string; locked: boolean; userSelected?: boolean };
export type PlanNutritionTargetFit = { nutrientId: string; unit: string; known: string; complete: boolean; unresolved: string[]; lower: string; upper: string; status: string; reason: string; provenance: string; enforcement: string };
export type PlanDayNutritionFit = { date: string; status: "within_bounds" | "outside_bounds" | "incomplete" | "required_conflict" | "historical"; searchLimited: boolean; targets: PlanNutritionTargetFit[] };
export type PlanDraft = { occurrences: PlanOccurrence[]; unresolved: { date: string; slotName?: string; code: string; message: string; candidateIds?: string[] }[]; inputReferences: string[]; runId: string; seed: number; currentRevision: bigint; prep?: PrepWorkload; nutritionFit?: PlanDayNutritionFit[]; evaluation?: { complete: boolean; evidenceGaps?: string[] } };

export type PrepSlot = { date: string; slotName: string };
export type PrepTask = { slotName: string; label: string; startMinute: number; activeMinutes: number; passiveMinutes: number };
export type PrepMeal = { slotName: string; recipeName: string; recipeId: string; revision: number; portions?: string; householdPortions?: string; batchYield?: string; servingUnit?: string; methodId?: string; methodName?: string; preparationMode?: string; leftoverFrom?: PrepSlot; laterUses?: PrepSlot[]; reuseOptions?: PrepSlot[]; unknown?: string };
export type PrepDay = { date: string; activeMinutes: number; elapsedMinutes: number; separateActiveMinutes: number; meals: PrepMeal[]; tasks?: PrepTask[] };
export type PrepWorkload = { days: PrepDay[]; activeMinutes: number; elapsedMinutes: number; separateActiveMinutes: number; savingsMinutes: number; unknownMeals: number };
export type PrepTiming = { activeMinutes: number; elapsedMinutes: number; unknownMeals: number };
export type DayPrepImpact = { date: string; before: PrepTiming; after: PrepTiming };
export type LeftoverChange = { meal: PrepSlot; formerSource: PrepSlot; freshCooking: boolean };

export async function generatePlan(input: { workspaceId: string; dates: string[]; mealSlots?: { date: string; slotName: string; mode?: string; quantity?: string; lockedRecipeId?: string }[]; lockedRecipeIds?: Record<string, string> }): Promise<PlanDraft> {
  const response = await client.generatePlan({
    workspaceId: input.workspaceId, dates: input.dates,
    mealSlots: (input.mealSlots ?? []).map((slot) => ({ date: slot.date, slotName: slot.slotName, mode: slot.mode ?? "flexible", quantity: slot.quantity ?? "1", lockedRecipeId: slot.lockedRecipeId ?? "" })),
    lockedRecipeIds: input.lockedRecipeIds ?? {}, seed: 0n, useProfilePriorities: true,
  });
  try { return { ...JSON.parse(response.draftJson) as Omit<PlanDraft, "currentRevision">, currentRevision: response.currentRevision }; } catch { throw new Error("The API returned an unreadable plan draft."); }
}

export async function getPlan(input: { workspaceId: string; fromDate: string; toDate: string }, options?: ReadOptions): Promise<{ draft: PlanDraft; hasPlan: boolean }> {
  const response = await (options?.fresh ? freshClient : client).getPlan(input);
  try {
    const draft = JSON.parse(response.draftJson) as Omit<PlanDraft, "currentRevision">;
    return { draft: { ...draft, currentRevision: response.currentRevision }, hasPlan: response.hasPlan };
  } catch {
    throw new Error("The API returned an unreadable saved plan.");
  }
}

export async function applyPlan(input: { workspaceId: string; expectedRevision: bigint; draft: PlanDraft }): Promise<{ revision: bigint; inputReferences?: string[] }> {
  const { currentRevision: _, prep: _prep, nutritionFit: _nutritionFit, ...draft } = input.draft;
  const response = await client.applyPlan({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, draftJson: JSON.stringify(draft) });
  try {
    const accepted = JSON.parse(response.planJson) as Omit<PlanDraft, "currentRevision">;
    return { revision: response.revision, inputReferences: accepted.inputReferences };
  } catch {
    return { revision: response.revision };
  }
}

export type SwapMealChange = { date: string; slotName: string; beforeId?: string; beforeName: string; afterName: string };
export type RelatedOccurrence = { date: string; slotName: string; recipeRevision: number; recipeName: string; locked: boolean };
export type DayNutritionImpact = { date: string; before: CoverageSlice; after: CoverageSlice; expectedBefore?: CoverageSlice; expectedAfter?: CoverageSlice };
export type PreparedBatchImpact = { batchId: string; recipeId: string; recipeName: string; recipeRevision: number; available: string; unit: string };
export async function previewSwap(input: { workspaceId: string; expectedRevision: bigint; date: string; slotName: string; replacementRecipeId: string; replaceMatchingFuture?: boolean }): Promise<{ revision: bigint; preview: { draft: PlanDraft; changes: SwapMealChange[]; relatedOccurrences: RelatedOccurrence[]; preparedBatchImpacts: PreparedBatchImpact[]; leftoverChanges?: LeftoverChange[]; nutritionChanges?: DayNutritionImpact[]; prepChanges?: DayPrepImpact[]; shoppingChanges: { key: string; before?: ShoppingLine; after?: ShoppingLine }[] }; affectedDates: string[] }> {
  const response = await client.previewSwap({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, date: input.date, slotName: input.slotName, replacementRecipeId: input.replacementRecipeId, replaceMatchingFuture: input.replaceMatchingFuture ?? false });
  try { const parsed = JSON.parse(response.previewJson) as { draft: Omit<PlanDraft, "currentRevision">; changes: SwapMealChange[]; relatedOccurrences?: RelatedOccurrence[]; preparedBatchImpacts?: PreparedBatchImpact[]; leftoverChanges?: LeftoverChange[]; nutritionChanges?: DayNutritionImpact[]; prepChanges?: DayPrepImpact[]; shoppingChanges?: { key: string; before?: ShoppingLine; after?: ShoppingLine }[] }; return { revision: response.revision, preview: { draft: { ...parsed.draft, currentRevision: response.revision }, changes: parsed.changes, relatedOccurrences: parsed.relatedOccurrences ?? [], preparedBatchImpacts: parsed.preparedBatchImpacts ?? [], leftoverChanges: parsed.leftoverChanges, nutritionChanges: parsed.nutritionChanges, prepChanges: parsed.prepChanges, shoppingChanges: parsed.shoppingChanges ?? [] }, affectedDates: response.affectedDates }; } catch { throw new Error("The API returned an unreadable swap preview."); }
}

export type ShoppingLine = { key: string; label: string; need: string; stock: string; missing: string; packageCount: string; price: string; portionCost?: string; checkoutTotal?: string; actualSpend?: string; sourceRecipeIds: string[]; checked: boolean; haveThis: boolean; actualQuantity: string; actualUnit: string; actualPrice: string; purchaseOmitted: boolean; manual?: boolean; aisle?: string; manualFulfilled?: string; manualRemoved?: boolean };

export type ShoppingPurchaseActual = { lineKey: string; itemId: string; amount: string; unit: string; price: string; omitted: boolean; label?: string };
export type ShoppingPurchaseReview = { reviewId: string; createdAt: string; lines: ShoppingPurchaseActual[]; recoveryAvailable: boolean };
export type ShoppingPurchaseRecovery = { workspaceId: string; reviewId: string; replacementReviewId?: string; lines?: ShoppingPurchaseActual[] };

type ShoppingPreview = { revision: bigint; lines: ShoppingLine[]; latestPurchaseReview?: ShoppingPurchaseReview; aisleOrder: string[]; manualHistory: ShoppingLine[] };

export type GroceryPaperSize = "A4" | "LETTER";

export function exportGroceriesPDF(input: { workspaceId: string; expectedRevision: bigint; fromDate?: string; toDate?: string; pageSize: GroceryPaperSize }) {
  return client.exportGroceriesPDF(input);
}

export async function getShoppingPreview(input: { workspaceId: string; expectedRevision: bigint; fromDate?: string; toDate?: string }, options?: ReadOptions): Promise<ShoppingPreview> {
  const response = await (options?.fresh ? freshClient : client).getShoppingPreview({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, fromDate: input.fromDate ?? "", toDate: input.toDate ?? "" });
  const mapLine = ({ key, label, need, stock, missing, packageCount, price, portionCost, checkoutTotal, actualSpend, sourceRecipeIds, checked, haveThis,
    actualQuantity, actualUnit, actualPrice, purchaseOmitted, manual, aisle, manualFulfilled, manualRemoved }: ShoppingLine): ShoppingLine =>
    ({ key, label, need, stock, missing, packageCount, price, portionCost: portionCost || "unknown", checkoutTotal: checkoutTotal || "unknown",
      actualSpend: actualSpend || "unknown", sourceRecipeIds, checked, haveThis, actualQuantity, actualUnit, actualPrice, purchaseOmitted,
      manual, aisle, manualFulfilled, manualRemoved });
  return { revision: response.revision, lines: response.lines.map(mapLine), aisleOrder: response.aisleOrder, manualHistory: response.manualHistory.map(mapLine),
    latestPurchaseReview: response.latestPurchaseReview && {
      reviewId: response.latestPurchaseReview.reviewId,
      createdAt: response.latestPurchaseReview.createdAt,
      recoveryAvailable: response.latestPurchaseReview.recoveryAvailable,
      lines: response.latestPurchaseReview.lines.map(({ lineKey, itemId, amount, unit, price, omitted, label }) => ({ lineKey, itemId, amount, unit, price, omitted, label })),
    },
  };
}

export type ManualShoppingInput = { lineKey: string; label: string; amount: string; unit: string; aisle: string };

export async function addManualShoppingItem(workspaceId: string, item: ManualShoppingInput): Promise<void> {
  await client.addManualShoppingItem({ workspaceId, ...item });
}

export async function setManualShoppingItemRemoved(workspaceId: string, lineKey: string, removed: boolean): Promise<void> {
  await client.setManualShoppingItemRemoved({ workspaceId, lineKey, removed });
}

export async function setShoppingAisles(workspaceId: string, update: { aisleOrder: string[] } | { lineKey: string; aisle: string }): Promise<void> {
  await client.setShoppingAisles({ workspaceId, ...update });
}

export async function setShoppingChecked(input: { workspaceId: string; lineKey: string; checked: boolean }): Promise<boolean> {
  const response = await client.setShoppingChecked(input);
  return response.checked;
}

export async function setShoppingHaveThis(input: { workspaceId: string; lineKey: string; haveThis: boolean }): Promise<boolean> {
  const response = await client.setShoppingHaveThis(input);
  return response.haveThis;
}

export async function confirmShoppingPurchases(input: { workspaceId: string; reviewId: string; lines: ShoppingPurchaseActual[] }): Promise<void> {
  await client.confirmShoppingPurchases(input);
}

export async function recoverShoppingPurchase(input: ShoppingPurchaseRecovery): Promise<void> {
  await client.recoverShoppingPurchase({ ...input, replacementReviewId: input.replacementReviewId ?? "", lines: input.lines ?? [] });
}

export async function recordFeedback(input: { workspaceId: string; expectedRevision: bigint; date: string; recipeId: string; portion?: string; minutes?: number }): Promise<void> {
  await client.recordFeedback({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, date: input.date, recipeId: input.recipeId, portion: input.portion ?? "", minutes: input.minutes ?? 0 });
}

export async function undoFeedback(input: { workspaceId: string; date: string }): Promise<void> {
  await client.undoFeedback(input);
}
