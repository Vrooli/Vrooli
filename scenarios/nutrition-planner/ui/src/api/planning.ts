import { createClient } from "@connectrpc/connect";
import { MealMoveAction, PlanningService, type GetPlanResponse, type GetShoppingPreviewResponse, type ShoppingPurchaseReview as WirePurchaseReview } from "@vrooli/proto-types/nutrition-planner/v1/planning/planning_pb";
import { freshTransport, transport, type ReadOptions } from "./client";
import type { CuratedRecipeSource } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { CoverageSlice } from "./nutrition";

const client = createClient(PlanningService, transport);
const freshClient = createClient(PlanningService, freshTransport);
export type ExploreFitReason = { code: string; rule: string; reference: string; message: string; methodId: string };
export type ExploreMethodAssessment = { methodId: string; methodName: string; status: string; reasons: ExploreFitReason[]; requiredAppliances?: string[]; activeMinutes?: number; elapsedMinutes?: number };
export type ExploreRecipe = { recipeId: string; name: string; recipeRevision: bigint; fitReasons: ExploreFitReason[]; methodAssessments: ExploreMethodAssessment[]; summary: string; favorite?: boolean; ingredientNames?: string[]; ingredientIds?: string[]; curatedSource?: CuratedRecipeSource };

export async function exploreRecipes(workspaceId: string, recommendationDate?: string, recommendationSlotName?: string): Promise<{ planRevision: bigint; profileRevision: bigint; profileConfigured: boolean; householdServings?: number; candidates: ExploreRecipe[]; starterCandidates: ExploreRecipe[]; blockingReasons: ExploreFitReason[]; savedRecipeCount: number }> {
  const response = await client.exploreRecipes({ workspaceId, ...(recommendationDate && { recommendationDate }), ...(recommendationSlotName && { recommendationSlotName }) });
  const project = (item: typeof response.candidates[number]): ExploreRecipe => ({
    recipeId: item.recipeId, name: item.name, recipeRevision: item.recipeRevision, fitReasons: item.fitReasons,
    methodAssessments: item.methodAssessments, summary: item.summary, favorite: item.favorite,
    ingredientNames: item.ingredientNames, ingredientIds: item.ingredientIds, curatedSource: item.curatedSource,
  });
  return {
    planRevision: response.planRevision, profileRevision: response.profileRevision,
    profileConfigured: response.profileConfigured, householdServings: response.householdServings,
    savedRecipeCount: response.savedRecipeCount, blockingReasons: response.blockingReasons,
    candidates: response.candidates.map(project), starterCandidates: response.starterCandidates.map(project),
  };
}
export type PlanOccurrence = { date: string; slotName?: string; mode?: string; quantity?: string; householdQuantity?: string; recipeId: string; recipeRevision?: number; recipeName: string; leftoverSourceDate?: string; leftoverSourceSlot?: string; reason: string; locked: boolean; userSelected?: boolean };
export type PlanNutritionTargetFit = { nutrientId: string; unit: string; known: string; complete: boolean; unresolved: string[]; lower: string; upper: string; status: string; reason: string; provenance: string; enforcement: string };
export type PlanDayNutritionFit = {
  date: string;
  status: "within_bounds" | "outside_bounds" | "incomplete" | "required_conflict" | "historical";
  searchLimited: boolean;
  search?: { outcome: "timed_out" | "bounded" | "infeasible"; choiceLimit: number; beamWidth: number; seconds: number };
  targets: PlanNutritionTargetFit[];
};
export type CheckoutBudget = { amount: string; currency: string };
export type CheckoutBudgetReview = CheckoutBudget & {
  fromDate: string;
  toDate: string;
  status: "within_budget" | "over_budget" | "incomplete";
  knownAmount?: string;
  unknownItems?: string[];
  unknownSlots?: number;
};
export type PlanDraft = { occurrences: PlanOccurrence[]; unresolved: { date: string; slotName?: string; code: string; message: string; candidateIds?: string[]; quantity?: string; householdQuantity?: string }[]; inputReferences: string[]; runId: string; seed: number; currentRevision: bigint; prep?: PrepWorkload; nutritionFit?: PlanDayNutritionFit[]; evaluation?: { complete: boolean; evidenceGaps?: string[] }; checkoutBudget?: CheckoutBudgetReview };

type DraftArrayKey = "occurrences" | "unresolved" | "inputReferences";
type WireDraft = Omit<PlanDraft, DraftArrayKey | "currentRevision"> & {
  [Key in DraftArrayKey]?: PlanDraft[Key] | null;
};

function decodeDraft(draft: WireDraft, currentRevision: bigint): PlanDraft {
  return {
    ...draft,
    currentRevision,
    occurrences: draft.occurrences ?? [],
    unresolved: draft.unresolved ?? [],
    inputReferences: draft.inputReferences ?? [],
  };
}

export type PrepSlot = { date: string; slotName: string };
export type PreparedReservation = {
  meal: PrepSlot;
  planned: string;
  covered: string;
  taken: string;
  shortfall: string;
  locked: boolean;
  canRepair: boolean;
  state?: string;
};
export type PreparedCoverageGroup = {
  source: PrepSlot;
  recipeId: string;
  recipeName: string;
  recipeRevision: number;
  unit: string;
  batchIds: string[];
  planned: string;
  actual: string;
  available: string;
  shortfall: string;
  reservations: PreparedReservation[];
};
type WirePreparedGroup = Omit<PreparedCoverageGroup, "source" | "recipeRevision" | "reservations"> & {
  source?: PrepSlot;
  recipeRevision: bigint | string;
  reservations: (Omit<PreparedReservation, "meal"> & { meal?: PrepSlot })[];
};

export function decodePreparedGroup(group: WirePreparedGroup): PreparedCoverageGroup {
  if (!group.source) throw new Error("The API returned a prepared batch without a source meal.");
  const reservations = group.reservations.map((row) => {
    if (!row.meal) throw new Error("The API returned a prepared reservation without a meal.");
    return { ...row, meal: row.meal };
  });
  return { ...group, source: group.source, recipeRevision: Number(group.recipeRevision), reservations };
}

export async function getPreparedCoverage(input: { workspaceId: string; fromDate: string; toDate: string }, options?: ReadOptions) {
  const response = await (options?.fresh ? freshClient : client).getPreparedCoverage(input);
  return { revision: response.revision, groups: response.groups.map(decodePreparedGroup) };
}

export type SwapShoppingChange = { key: string; before?: ShoppingLine; after?: ShoppingLine };
export type PreparedRepairPreview = {
  draft: PlanDraft;
  before: PreparedCoverageGroup;
  after?: PreparedCoverageGroup;
  shoppingChanges: SwapShoppingChange[];
  prepChanges?: DayPrepImpact[];
  nutritionChanges?: DayNutritionImpact[];
};
type PreparedRepairInput = {
  workspaceId: string;
  expectedRevision: bigint;
  source: PrepSlot;
  meal: PrepSlot;
  action: "reduce" | "replace" | "unresolved";
  replacementRecipeId?: string;
  replacementRecipeRevision?: bigint;
};

export async function previewPreparedRepair(input: PreparedRepairInput): Promise<{ revision: bigint; preview: PreparedRepairPreview }> {
  const response = await freshClient.previewPreparedRepair(input);
  try {
    type WirePreview = Omit<PreparedRepairPreview, "draft" | "before" | "after" | "shoppingChanges"> & {
      draft: WireDraft;
      before: WirePreparedGroup;
      after?: WirePreparedGroup;
      shoppingChanges?: SwapShoppingChange[] | null;
    };
    const parsed = JSON.parse(response.previewJson) as WirePreview;
    const preview = {
      ...parsed,
      draft: decodeDraft(parsed.draft, response.revision),
      before: decodePreparedGroup(parsed.before),
      after: parsed.after && decodePreparedGroup(parsed.after),
      shoppingChanges: parsed.shoppingChanges ?? [],
    };
    return { revision: response.revision, preview };
  } catch {
    throw new Error("The API returned an unreadable prepared portion repair.");
  }
}

export type PrepTask = { slotName: string; label: string; startMinute: number; activeMinutes: number; passiveMinutes: number };
export type PrepMeal = { slotName: string; recipeName: string; recipeId: string; revision: number; portions?: string; householdPortions?: string; batchYield?: string; servingUnit?: string; methodId?: string; methodName?: string; preparationMode?: string; leftoverFrom?: PrepSlot; laterUses?: PrepSlot[]; reuseOptions?: PrepSlot[]; unknown?: string };
export type PrepDay = { date: string; activeMinutes: number; elapsedMinutes: number; separateActiveMinutes: number; meals: PrepMeal[]; tasks?: PrepTask[] };
export type PrepWorkload = { days: PrepDay[]; activeMinutes: number; elapsedMinutes: number; separateActiveMinutes: number; savingsMinutes: number; unknownMeals: number };
export type PrepTiming = { activeMinutes: number; elapsedMinutes: number; unknownMeals: number };
export type DayPrepImpact = { date: string; before: PrepTiming; after: PrepTiming };
export type LeftoverChange = { meal: PrepSlot; formerSource: PrepSlot; freshCooking: boolean; disposition?: "replacement" | "unresolved"; quantity?: string; locked?: boolean; repairable?: boolean };
export type DependentSwapChoice = PrepSlot & { replacementRecipeId?: string; replacementRecipeRevision?: bigint; leaveUnresolved?: boolean };

export async function generatePlan(input: { workspaceId: string; dates: string[]; mealSlots?: { date: string; slotName: string; mode?: string; quantity?: string; lockedRecipeId?: string }[]; lockedRecipeIds?: Record<string, string>; requiredCheckoutBudget?: CheckoutBudget }): Promise<PlanDraft> {
  const response = await client.generatePlan({
    workspaceId: input.workspaceId, dates: input.dates,
    mealSlots: (input.mealSlots ?? []).map((slot) => ({ date: slot.date, slotName: slot.slotName, mode: slot.mode ?? "flexible", quantity: slot.quantity ?? "1", lockedRecipeId: slot.lockedRecipeId ?? "" })),
    lockedRecipeIds: input.lockedRecipeIds ?? {}, seed: 0n, useProfilePriorities: true,
    ...(input.requiredCheckoutBudget && { requiredCheckoutBudget: input.requiredCheckoutBudget }),
  });
  try { return decodeDraft(JSON.parse(response.draftJson) as WireDraft, response.currentRevision); } catch { throw new Error("The API returned an unreadable plan draft."); }
}

export type SavedMealEligibility = NonNullable<GetPlanResponse["savedMealEligibility"]>;
export type PlanUndo = NonNullable<GetPlanResponse["latestSwapUndo"]>;

export async function getPlan(input: { workspaceId: string; fromDate: string; toDate: string }, options?: ReadOptions): Promise<{ draft: PlanDraft; hasPlan: boolean; savedMealEligibility?: SavedMealEligibility; latestUndo?: PlanUndo }> {
  const response = await (options?.fresh ? freshClient : client).getPlan(input);
  try {
    const draft = decodeDraft(JSON.parse(response.draftJson) as WireDraft, response.currentRevision);
    return { draft, hasPlan: response.hasPlan, savedMealEligibility: response.savedMealEligibility, ...(response.latestSwapUndo && { latestUndo: response.latestSwapUndo }) };
  } catch {
    throw new Error("The API returned an unreadable saved plan.");
  }
}

export async function applyPlan(input: { workspaceId: string; expectedRevision: bigint; draft: PlanDraft }): Promise<{ revision: bigint; inputReferences?: string[]; undoId?: string }> {
  const { currentRevision: _, prep: _prep, nutritionFit: _nutritionFit, ...draft } = input.draft;
  const response = await client.applyPlan({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, draftJson: JSON.stringify(draft) });
  const result = { revision: response.revision, ...(response.undoId && { undoId: response.undoId }) };
  try {
    const accepted = JSON.parse(response.planJson) as Omit<PlanDraft, "currentRevision">;
    return { ...result, inputReferences: accepted.inputReferences };
  } catch {
    return result;
  }
}

export type SwapMealChange = { date: string; slotName: string; beforeId?: string; beforeName: string; afterName: string; beforeUnresolved?: boolean; afterUnresolved?: boolean };
export type MealPortionsReview = {
  revision: bigint;
  draft: PlanDraft;
  before: PlanOccurrence;
  after: PlanOccurrence;
  shoppingChanges: SwapShoppingChange[];
  nutritionChanges?: DayNutritionImpact[];
  prepChanges?: DayPrepImpact[];
};

export async function previewMealPortions(input: {
  workspaceId: string; expectedRevision: bigint; meal: PrepSlot; recipeId: string;
  recipeRevision: bigint; methodId: string; portions: string;
}): Promise<MealPortionsReview> {
  const response = await freshClient.previewMealPortions(input);
  try {
    const preview = JSON.parse(response.previewJson) as Omit<MealPortionsReview, "revision" | "draft"> & { draft: WireDraft };
    return { ...preview, revision: response.revision, draft: decodeDraft(preview.draft, response.revision) };
  } catch {
    throw new Error("The API returned an unreadable portion review.");
  }
}

const mealMoveActions = { move: MealMoveAction.MOVE, swap: MealMoveAction.SWAP, replace: MealMoveAction.REPLACE };
export type MealMoveChoice = keyof typeof mealMoveActions;
export type MealMoveReview = {
  revision: bigint;
  draft: PlanDraft;
  changed: PrepSlot[];
  shoppingChanges: SwapShoppingChange[];
  nutritionChanges?: DayNutritionImpact[];
  prepChanges?: DayPrepImpact[];
};

export async function previewMealMove(input: {
  workspaceId: string; expectedRevision: bigint; source: PrepSlot; destination: PrepSlot; action: MealMoveChoice;
}, signal: AbortSignal): Promise<MealMoveReview> {
  const response = await freshClient.previewMealMove({ ...input, action: mealMoveActions[input.action] }, { signal });
  try {
    type WireReview = Omit<MealMoveReview, "revision" | "draft" | "shoppingChanges"> & {
      draft: WireDraft;
      shoppingChanges?: SwapShoppingChange[] | null;
    };
    const preview = JSON.parse(response.previewJson) as WireReview;
    return {
      ...preview, revision: response.revision, draft: decodeDraft(preview.draft, response.revision),
      shoppingChanges: preview.shoppingChanges ?? [],
    };
  } catch {
    throw new Error("The API returned an unreadable meal move review.");
  }
}

export type RelatedOccurrence = { date: string; slotName: string; recipeRevision: number; recipeName: string; locked: boolean };
export type DayNutritionImpact = { date: string; before: CoverageSlice; after: CoverageSlice; expectedBefore?: CoverageSlice; expectedAfter?: CoverageSlice };
export type PreparedBatchImpact = { batchId: string; recipeId: string; recipeName: string; recipeRevision: number; available: string; unit: string };
export async function previewSwap(input: { workspaceId: string; expectedRevision: bigint; date: string; slotName: string; replacementRecipeId: string; replaceMatchingFuture?: boolean; unlockSelected?: boolean; dependentChoices?: DependentSwapChoice[] }): Promise<{ revision: bigint; preview: { draft: PlanDraft; changes: SwapMealChange[]; relatedOccurrences: RelatedOccurrence[]; preparedBatchImpacts: PreparedBatchImpact[]; leftoverChanges?: LeftoverChange[]; nutritionChanges?: DayNutritionImpact[]; prepChanges?: DayPrepImpact[]; shoppingChanges: { key: string; before?: ShoppingLine; after?: ShoppingLine }[] }; affectedDates: string[] }> {
  const response = await client.previewSwap({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, date: input.date, slotName: input.slotName, replacementRecipeId: input.replacementRecipeId, replaceMatchingFuture: input.replaceMatchingFuture ?? false, unlockSelected: input.unlockSelected ?? false, ...(input.dependentChoices?.length && { dependentChoices: input.dependentChoices }) });
  try { const parsed = JSON.parse(response.previewJson) as { draft: WireDraft; changes: SwapMealChange[]; relatedOccurrences?: RelatedOccurrence[]; preparedBatchImpacts?: PreparedBatchImpact[]; leftoverChanges?: LeftoverChange[]; nutritionChanges?: DayNutritionImpact[]; prepChanges?: DayPrepImpact[]; shoppingChanges?: { key: string; before?: ShoppingLine; after?: ShoppingLine }[] }; return { revision: response.revision, preview: { draft: decodeDraft(parsed.draft, response.revision), changes: parsed.changes, relatedOccurrences: parsed.relatedOccurrences ?? [], preparedBatchImpacts: parsed.preparedBatchImpacts ?? [], leftoverChanges: parsed.leftoverChanges, nutritionChanges: parsed.nutritionChanges, prepChanges: parsed.prepChanges, shoppingChanges: parsed.shoppingChanges ?? [] }, affectedDates: response.affectedDates }; } catch { throw new Error("The API returned an unreadable swap preview."); }
}

type UndoMealChange = SwapMealChange & {
  beforePortions?: string;
  afterPortions?: string;
  beforeResidual?: string;
  afterResidual?: string;
};
export type PlanUndoPreview = { changes: UndoMealChange[]; shoppingChanges: SwapShoppingChange[] };

export async function previewPlanUndo(input: { workspaceId: string; undoId: string }): Promise<{ reviewToken: string; preview: PlanUndoPreview }> {
  const response = await freshClient.previewPlanUndo(input);
  try {
    const result = JSON.parse(response.previewJson) as { changes?: PlanUndoPreview["changes"] | null; shoppingChanges?: PlanUndoPreview["shoppingChanges"] | null };
    return { reviewToken: response.reviewToken, preview: { changes: result.changes ?? [], shoppingChanges: result.shoppingChanges ?? [] } };
  } catch {
    throw new Error("The API returned an unreadable undo review.");
  }
}

export async function undoPlanSwap(input: { workspaceId: string; undoId: string; reviewToken: string }): Promise<{ revision: bigint }> {
  const response = await client.undoPlanSwap(input);
  return { revision: response.revision };
}

export type ShoppingPickup = { id: string; amount: string; unit: string; stockCompatible: boolean };
export type ShoppingAddedQuantity = { lineKey: string; label: string; amount: string; unit: string };
export type ShoppingMealAllocation = PrepSlot & { quantity: string };
export type ShoppingPreparation = { recipeId: string; recipeRevision: bigint; recipeName: string; prepQuantity: string; source: ShoppingMealAllocation; leftovers: ShoppingMealAllocation[] };
export type ShoppingLine = { key: string; label: string; need: string; stock: string; availableStock?: string; missing: string; packageCount: string; price: string; portionCost?: string; checkoutTotal?: string; actualSpend?: string; sourceRecipeIds: string[]; checked: boolean; haveThis: boolean; actualQuantity: string; actualUnit: string; actualPrice: string; purchaseOmitted: boolean; manual?: boolean; aisle?: string; manualFulfilled?: string; manualRemoved?: boolean; pickup?: ShoppingPickup; pickupAmount?: string; pickupUnit?: string; remainingToPickUp?: string };

export type ShoppingPurchaseActual = { lineKey: string; itemId: string; amount: string; unit: string; price: string; omitted: boolean; label?: string; pickupId?: string; purchaseOnly?: boolean };
export type ShoppingPurchaseReview = { reviewId: string; createdAt: string; lines: ShoppingPurchaseActual[]; recoveryAvailable: boolean; recoveredAt?: string; replacementReviewId?: string };
export type ShoppingPurchaseRecovery = { workspaceId: string; reviewId: string; replacementReviewId?: string; lines?: ShoppingPurchaseActual[]; expectedPreviewRevision?: string };
export type ShoppingPurchaseCorrection = { workspaceId: string; reviewId: string; lines: ShoppingPurchaseActual[] };
export type ShoppingPurchaseCorrectionPreview = {
  revision: string;
  stockImpacts: { itemId: string; label: string; unit: string; stockBefore: string; stockAfter: string; recordedUse: string; shortfall: string }[];
};

export type ShoppingActualSpend = Pick<NonNullable<GetShoppingPreviewResponse["actualSpend"]>, "knownAmount" | "pricedLines" | "totalLines">;
type ShoppingPreview = { revision: bigint; lines: ShoppingLine[]; actualSpend?: ShoppingActualSpend; latestPurchaseReview?: ShoppingPurchaseReview; purchaseLookup?: { receipt?: ShoppingPurchaseReview }; aisleOrder: string[]; manualHistory: ShoppingLine[]; addedQuantities?: ShoppingAddedQuantity[]; preparations?: ShoppingPreparation[] };

// Previously generated or retained response objects may lack the newer arrays.
function decodeShoppingProjection({ addedQuantities, preparations }: Partial<Pick<GetShoppingPreviewResponse, "addedQuantities" | "preparations">>) {
  return {
    addedQuantities: (addedQuantities ?? []).map(({ lineKey, label, amount, unit }) => ({ lineKey, label, amount, unit })),
    preparations: (preparations ?? []).flatMap(({ recipeId, recipeRevision, recipeName, prepQuantity, source, leftovers }) =>
      source ? [{ recipeId, recipeRevision, recipeName, prepQuantity, source, leftovers }] : []),
  };
}

export type GroceryPaperSize = "A4" | "LETTER";

export function exportGroceriesPDF(input: { workspaceId: string; expectedRevision: bigint; fromDate?: string; toDate?: string; pageSize: GroceryPaperSize }) {
  return client.exportGroceriesPDF(input);
}

export async function getShoppingPreview(input: { workspaceId: string; expectedRevision: bigint; fromDate?: string; toDate?: string; purchaseReviewId?: string }, options?: ReadOptions): Promise<ShoppingPreview> {
  const response = await (input.purchaseReviewId || options?.fresh ? freshClient : client).getShoppingPreview({
    ...input, fromDate: input.fromDate ?? "", toDate: input.toDate ?? "",
    ...(input.fromDate && { timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone }),
  });
  const mapLine = ({ key, label, need, stock, availableStock, missing, packageCount, price, portionCost, checkoutTotal, actualSpend, sourceRecipeIds, checked, haveThis,
    actualQuantity, actualUnit, actualPrice, purchaseOmitted, manual, aisle, manualFulfilled, manualRemoved, pickup, pickupAmount, pickupUnit, remainingToPickUp }: ShoppingLine): ShoppingLine =>
    ({ key, label, need, stock, availableStock, missing, packageCount, price, portionCost: portionCost || "unknown", checkoutTotal: checkoutTotal || "unknown",
      actualSpend: actualSpend || "unknown", sourceRecipeIds, checked, haveThis, actualQuantity, actualUnit, actualPrice, purchaseOmitted,
      manual, aisle, manualFulfilled, manualRemoved, pickup, pickupAmount, pickupUnit, remainingToPickUp });
  const mapReceipt = (receipt: WirePurchaseReview): ShoppingPurchaseReview => ({
    reviewId: receipt.reviewId, createdAt: receipt.createdAt, recoveryAvailable: receipt.recoveryAvailable,
    recoveredAt: receipt.recoveredAt, replacementReviewId: receipt.replacementReviewId,
    lines: receipt.lines.map(({ lineKey, itemId, amount, unit, price, omitted, label, pickupId, purchaseOnly }) => ({ lineKey, itemId, amount, unit, price, omitted, label, pickupId, purchaseOnly })),
  });
  return { revision: response.revision, lines: response.lines.map(mapLine), aisleOrder: response.aisleOrder, manualHistory: response.manualHistory.map(mapLine),
    ...decodeShoppingProjection(response),
    actualSpend: response.actualSpend,
    latestPurchaseReview: response.latestPurchaseReview && mapReceipt(response.latestPurchaseReview),
    purchaseLookup: response.purchaseLookup && { receipt: response.purchaseLookup.receipt && mapReceipt(response.purchaseLookup.receipt) },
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

export async function setShoppingChecked(input: { workspaceId: string; lineKey: string; checked: boolean; expectedPlanRevision?: bigint }): Promise<boolean> {
  const response = await client.setShoppingChecked(input);
  return response.checked;
}

export type ShoppingPickupInput = { workspaceId: string; lineKey: string; pickupId: string; expectedPickupId: string; amount: string; unit: string; expectedPlanRevision?: bigint };

export async function setShoppingPickup(input: ShoppingPickupInput): Promise<ShoppingPickup | undefined> {
  return (await client.setShoppingPickup(input)).pickup;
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

export async function previewShoppingPurchaseCorrection(input: ShoppingPurchaseCorrection): Promise<ShoppingPurchaseCorrectionPreview> {
  return client.previewShoppingPurchaseCorrection(input);
}

export async function recordFeedback(input: { workspaceId: string; expectedRevision: bigint; date: string; recipeId: string; portion?: string; minutes?: number }): Promise<void> {
  await client.recordFeedback({ workspaceId: input.workspaceId, expectedRevision: input.expectedRevision, date: input.date, recipeId: input.recipeId, portion: input.portion ?? "", minutes: input.minutes ?? 0 });
}

export async function undoFeedback(input: { workspaceId: string; date: string }): Promise<void> {
  await client.undoFeedback(input);
}
