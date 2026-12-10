import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import { Code } from "@connectrpc/connect";

import { fetchWithFreshReads, fetchWithOfflineReads } from "./offlineReads";
import {
  addManualShoppingItem, applyPlan, confirmShoppingPurchases, exploreRecipes, exportGroceriesPDF,
  generatePlan, getPlan, getPreparedCoverage, getShoppingPreview, previewMealMove, previewMealPortions,
  previewPlanUndo, previewPreparedRepair, previewShoppingPurchaseCorrection, previewSwap, recordFeedback,
  recoverShoppingPurchase, setManualShoppingItemRemoved, setShoppingAisles, setShoppingChecked,
  setShoppingHaveThis, setShoppingPickup, undoFeedback, undoPlanSwap, type MealMoveChoice, type PlanOccurrence,
} from "./planning";

vi.mock("./offlineReads", async (importOriginal) => {
  const original = await importOriginal<typeof import("./offlineReads")>();
  return {
    ...original,
    fetchWithFreshReads: vi.fn(original.fetchWithFreshReads),
    fetchWithOfflineReads: vi.fn(original.fetchWithOfflineReads),
  };
});

const workspaceId = "home";
const monday = "2026-09-21";
const tuesday = "2026-09-22";
const week = { workspaceId, fromDate: monday, toDate: "2026-09-27" };
const dinner = { date: monday, slotName: "dinner" };
const lunch = { date: tuesday, slotName: "lunch" };
const revision = 9007199254740993n;
const meal: PlanOccurrence = {
  ...dinner, recipeId: "tofu", recipeRevision: 4, recipeName: "Tofu bowl", quantity: "2",
  householdQuantity: "4", reason: "Pinned recipe", locked: false,
};
const wireDraft = { runId: "seed-0", seed: 0, occurrences: [meal], unresolved: [], inputReferences: ["profile:2"] };

function replies(...payloads: object[]): Mock<typeof fetch> {
  const request = vi.fn<typeof fetch>();
  for (const payload of payloads) request.mockResolvedValueOnce(Response.json(payload));
  vi.stubGlobal("fetch", request);
  return request;
}

async function sent(request: Mock<typeof fetch>) {
  return Promise.all(request.mock.calls.map(async ([url, init]) => [
    new URL(url instanceof Request ? url.url : url).pathname,
    init?.method,
    await readRequestBody(init),
  ]));
}

async function readRequestBody(init: RequestInit | undefined): Promise<unknown> {
  return new Response(init?.body).json();
}

function post(method: string, body: object) {
  return [expect.stringMatching(new RegExp(`/vrooli\\.nutrition_planner\\.v1\\.planning\\.PlanningService/${method}$`)), "POST", body];
}

beforeEach(() => vi.clearAllMocks());
afterEach(() => vi.unstubAllGlobals());

describe("plan generation and persistence", () => {
  it("projects saved and starter suggestions with method evidence, profile, and slot scope", async () => {
    const fit = { code: "method_viable", rule: "Oven", reference: "recipe.methods.oven", message: "Equipment available", methodId: "oven" };
    const blocked = { code: "excluded_group", rule: "meat", reference: "recipe.groups", message: "Excluded group" };
    const request = replies({
      planRevision: revision.toString(), profileRevision: "2", profileConfigured: true, savedRecipeCount: 3,
      householdServings: 2, blockingReasons: [blocked],
      candidates: [{
        recipeId: meal.recipeId, name: meal.recipeName, recipeRevision: "4", summary: "Weeknight option",
        fitReasons: [fit], favorite: true, ingredientNames: ["Tofu"], ingredientIds: ["tofu"],
        methodAssessments: [
          { methodId: "oven", methodName: "Oven", status: "eligible", reasons: [fit], activeMinutes: 0 },
          { methodId: "stove", methodName: "Cooktop", status: "ineligible", reasons: [{ code: "method_requirement_unavailable", message: "Missing cooktop" }] },
        ],
      }],
      starterCandidates: [{ recipeId: "starter", name: "Starter salad", recipeRevision: "1" }],
    });
    await expect(exploreRecipes(workspaceId, monday, "dinner")).resolves.toMatchObject({
      planRevision: revision, profileRevision: 2n, profileConfigured: true, householdServings: 2,
      savedRecipeCount: 3, blockingReasons: [blocked],
      candidates: [{
        recipeId: meal.recipeId, name: meal.recipeName, recipeRevision: 4n, summary: "Weeknight option",
        favorite: true, ingredientNames: ["Tofu"], ingredientIds: ["tofu"], fitReasons: [fit],
        methodAssessments: [
          { methodId: "oven", status: "eligible", activeMinutes: 0 },
          { methodId: "stove", status: "ineligible", reasons: [{ message: "Missing cooktop" }] },
        ],
      }],
      starterCandidates: [{ recipeId: "starter", recipeRevision: 1n }],
    });
    expect(await sent(request)).toEqual([post("ExploreRecipes", { workspaceId, recommendationDate: monday, recommendationSlotName: "dinner" })]);
  });

  it("generates with saved priorities, explicit budget, slots, and both lock representations", async () => {
    const request = replies({ currentRevision: revision.toString(), draftJson: JSON.stringify(wireDraft) });
    const requiredCheckoutBudget = { amount: "51.20", currency: "USD" };
    await expect(generatePlan({
      workspaceId, dates: [monday, tuesday], requiredCheckoutBudget,
      mealSlots: [dinner, { ...lunch, mode: "fixed", quantity: "2.5", lockedRecipeId: "soup" }],
      lockedRecipeIds: { [monday]: meal.recipeId },
    })).resolves.toEqual({ ...wireDraft, currentRevision: revision });
    expect(await sent(request)).toEqual([post("GeneratePlan", {
      workspaceId, dates: [monday, tuesday], useProfilePriorities: true, requiredCheckoutBudget,
      mealSlots: [{ ...dinner, mode: "flexible", quantity: "1" }, { ...lunch, mode: "fixed", quantity: "2.5", lockedRecipeId: "soup" }],
      lockedRecipeIds: { [monday]: meal.recipeId },
    })]);
  });

  it("rejects an unreadable generated or saved draft", async () => {
    replies({ draftJson: "bad" }, { draftJson: "bad" });
    await expect(generatePlan({ workspaceId, dates: [] })).rejects.toThrow("unreadable plan draft");
    await expect(getPlan(week)).rejects.toThrow("unreadable saved plan");
  });

  it("freshly reads a saved date range with its scoped undo receipt and normalizes legacy draft arrays", async () => {
    const request = replies({
      currentRevision: revision.toString(), hasPlan: true,
      draftJson: JSON.stringify({ ...wireDraft, unresolved: null, inputReferences: null }),
      latestSwapUndo: { id: "swap-receipt", appliedRevision: revision.toString(), scope: [dinner, lunch] },
    });
    await expect(getPlan(week, { fresh: true })).resolves.toMatchObject({
      hasPlan: true, draft: { ...wireDraft, currentRevision: revision, unresolved: [], inputReferences: [] },
      latestUndo: { id: "swap-receipt", appliedRevision: revision, scope: [dinner, lunch] },
    });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(fetchWithOfflineReads).not.toHaveBeenCalled();
    expect(await sent(request)).toEqual([post("GetPlan", week)]);
  });

  it("reads older saved search receipts without solverVersion and keeps versioned receipts", async () => {
    const fit = { date: monday, status: "required_conflict", searchLimited: true, targets: [] };
    const oldSearch = { ...fit, search: { outcome: "timed_out", choiceLimit: 20, beamWidth: 24, seconds: 2 } };
    const newSearch = { ...fit, search: { ...oldSearch.search, solverVersion: "beam-search-v1" } };
    const request = replies(
      { hasPlan: true, draftJson: JSON.stringify({ ...wireDraft, nutritionFit: [oldSearch] }) },
      { hasPlan: true, draftJson: JSON.stringify({ ...wireDraft, nutritionFit: [newSearch] }) },
    );
    await expect(getPlan(week)).resolves.toMatchObject({ draft: { nutritionFit: [oldSearch] } });
    await expect(getPlan(week)).resolves.toMatchObject({ draft: { nutritionFit: [newSearch] } });
    expect(await sent(request)).toHaveLength(2);
  });

  it("applies only durable plan fields and uses the accepted references and undo receipt", async () => {
    const inputReferences = ["profile:3", "recipe:tofu:4"];
    const request = replies({ revision: (revision + 1n).toString(), planJson: JSON.stringify({ inputReferences }), undoId: "saved-swap" });
    const draft = {
      ...wireDraft, currentRevision: revision, nutritionFit: [],
      prep: { days: [], activeMinutes: 12, elapsedMinutes: 15, separateActiveMinutes: 12, savingsMinutes: 0, unknownMeals: 0 },
      prepHandoff: {
        revision: "workspace-1.plan-1.profile-2", sequence: 4194306,
        validatedAt: "2026-09-20T12:00:00Z", validUntil: "2026-10-20T12:00:00Z",
        meals: [{ ...dinner, objectId: "prep-test", activeMinutes: 12 }],
      },
    };
    await expect(applyPlan({ workspaceId, expectedRevision: revision, draft })).resolves.toEqual({
      revision: revision + 1n, inputReferences, undoId: "saved-swap",
    });
    expect(await sent(request)).toEqual([post("ApplyPlan", { workspaceId, expectedRevision: revision.toString(), draftJson: JSON.stringify(wireDraft) })]);
  });

  it("retains an authoritative apply receipt when its optional projected plan is absent", async () => {
    replies({ revision: "7", undoId: "saved-swap" });
    await expect(applyPlan({ workspaceId, expectedRevision: 6n, draft: { ...wireDraft, currentRevision: 6n } })).resolves.toEqual({ revision: 7n, undoId: "saved-swap" });
  });

  it("encodes dependent swap choices and normalizes optional impact arrays", async () => {
    const change = { ...dinner, beforeName: meal.recipeName, afterName: "Soup" };
    const request = replies({ revision: revision.toString(), affectedDates: [monday, tuesday], previewJson: JSON.stringify({
      draft: { ...wireDraft, unresolved: null }, changes: [change], shoppingChanges: [{ key: "beans", after: { label: "Beans" } }],
    }) });
    await expect(previewSwap({
      workspaceId, expectedRevision: revision, ...dinner, replacementRecipeId: "soup", unlockSelected: true,
      dependentChoices: [{ ...lunch, leaveUnresolved: true }],
    })).resolves.toMatchObject({
      revision, affectedDates: [monday, tuesday],
      preview: { draft: { unresolved: [], currentRevision: revision }, changes: [change], relatedOccurrences: [],
        preparedBatchImpacts: [], shoppingChanges: [{ key: "beans", after: { label: "Beans" } }] },
    });
    expect(await sent(request)).toEqual([post("PreviewSwap", {
      workspaceId, expectedRevision: revision.toString(), ...dinner, replacementRecipeId: "soup",
      unlockSelected: true, dependentChoices: [{ ...lunch, leaveUnresolved: true }],
    })]);
  });

  it("reports an unreadable swap review", async () => {
    replies({ revision: "2", previewJson: "bad" });
    await expect(previewSwap({ workspaceId, expectedRevision: 2n, ...dinner, replacementRecipeId: "soup" })).rejects.toThrow("unreadable swap preview");
  });

  it("carries the exact undo review token into the separate apply request", async () => {
    const undoId = "swap-receipt";
    const reviewToken = "review.opaque-token";
    const change = { ...lunch, beforeName: "Soup", afterName: meal.recipeName, beforeResidual: "1", afterResidual: "0" };
    const request = replies(
      { reviewToken, previewJson: JSON.stringify({ changes: [change], shoppingChanges: null }) },
      { revision: (revision + 1n).toString() },
    );
    const reviewed = await previewPlanUndo({ workspaceId, undoId });
    expect(reviewed).toEqual({ reviewToken, preview: { changes: [change], shoppingChanges: [] } });
    expect(await sent(request)).toEqual([post("PreviewPlanUndo", { workspaceId, undoId })]);
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    await expect(undoPlanSwap({ workspaceId, undoId, reviewToken: reviewed.reviewToken })).resolves.toEqual({ revision: revision + 1n });
    expect(await sent(request)).toEqual([
      post("PreviewPlanUndo", { workspaceId, undoId }),
      post("UndoPlanSwap", { workspaceId, undoId, reviewToken }),
    ]);
  });

  it("rejects an unreadable undo preview even when a token is present", async () => {
    replies({ reviewToken: "opaque-token", previewJson: "bad" });
    await expect(previewPlanUndo({ workspaceId, undoId: "swap-receipt" })).rejects.toThrow("unreadable undo review");
  });
});

describe("meal and batch reviews", () => {
  const group = {
    source: dinner, recipeId: meal.recipeId, recipeName: meal.recipeName, recipeRevision: "4",
    unit: "portion", batchIds: ["batch-a"], planned: "4", actual: "3", available: "2", shortfall: "1",
    reservations: [{ meal: lunch, planned: "2", covered: "1", taken: "0", shortfall: "1", canRepair: true }],
  };

  it("reads batch coverage from the fresh transport with a pinned source and shortfall reservation", async () => {
    const request = replies({ revision: revision.toString(), groups: [group] });
    await expect(getPreparedCoverage(week, { fresh: true })).resolves.toMatchObject({ revision, groups: [{ ...group, recipeRevision: 4 }] });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(await sent(request)).toEqual([post("GetPreparedCoverage", week)]);
  });

  it("rejects coverage missing either side of the meal link", async () => {
    replies({ groups: [{ ...group, source: undefined }] }, { groups: [{ ...group, reservations: [{ planned: "1" }] }] });
    await expect(getPreparedCoverage(week)).rejects.toThrow("prepared batch without a source meal");
    await expect(getPreparedCoverage(week)).rejects.toThrow("prepared reservation without a meal");
  });

  it("carries the pinned replacement into a fresh repair review and normalizes projections", async () => {
    const after = { ...group, shortfall: "0", reservations: [{ ...group.reservations[0], shortfall: "0" }] };
    const request = replies({ revision: revision.toString(), previewJson: JSON.stringify({
      draft: { ...wireDraft, occurrences: null }, before: group, after, shoppingChanges: null,
    }) });
    await expect(previewPreparedRepair({
      workspaceId, expectedRevision: revision, source: dinner, meal: lunch, action: "replace",
      replacementRecipeId: "soup", replacementRecipeRevision: 8n,
    })).resolves.toMatchObject({
      revision, preview: { draft: { occurrences: [], currentRevision: revision }, before: { recipeRevision: 4, shortfall: "1" },
        after: { recipeRevision: 4, shortfall: "0" }, shoppingChanges: [] },
    });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(await sent(request)).toEqual([post("PreviewPreparedRepair", {
      workspaceId, expectedRevision: revision.toString(), source: dinner, meal: lunch, action: "replace",
      replacementRecipeId: "soup", replacementRecipeRevision: "8",
    })]);
  });

  it("accepts nutrition impact slices without optional supplement overlaps", async () => {
    const slice = { nutrients: [], unresolved: [], contributions: [] };
    replies({ revision: revision.toString(), previewJson: JSON.stringify({
      draft: wireDraft, before: group, shoppingChanges: [],
      nutritionChanges: [{ date: lunch.date, before: slice, after: slice, expectedBefore: slice, expectedAfter: slice }],
    }) });
    await expect(previewPreparedRepair({ workspaceId, expectedRevision: revision, source: dinner, meal: lunch, action: "unresolved" }))
      .resolves.toMatchObject({ preview: { nutritionChanges: [{ date: lunch.date, before: slice, after: slice }] } });
  });

  it("rejects a prepared repair that omits the required source", async () => {
    replies({ revision: "7", previewJson: JSON.stringify({ draft: wireDraft, before: { ...group, source: undefined } }) });
    await expect(previewPreparedRepair({ workspaceId, expectedRevision: 7n, source: dinner, meal: lunch, action: "reduce" })).rejects.toThrow(
      "unreadable prepared portion repair",
    );
  });

  it("previews an exact portion change without applying the returned draft", async () => {
    const after = { ...meal, quantity: "2.5", householdQuantity: "5" };
    const request = replies({ revision: revision.toString(), previewJson: JSON.stringify({
      draft: { ...wireDraft, occurrences: [after] }, before: meal, after, shoppingChanges: [],
    }) });
    await expect(previewMealPortions({
      workspaceId, expectedRevision: revision, meal: dinner, recipeId: meal.recipeId, recipeRevision: 4n, methodId: "stove", portions: "2.5",
    })).resolves.toMatchObject({ revision, before: meal, after, draft: { occurrences: [after], currentRevision: revision } });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(await sent(request)).toEqual([post("PreviewMealPortions", {
      workspaceId, expectedRevision: revision.toString(), meal: dinner, recipeId: meal.recipeId, recipeRevision: "4",
      methodId: "stove", portions: "2.5",
    })]);
  });

  const moveChoices: [MealMoveChoice, string][] = [
    ["move", "MEAL_MOVE_ACTION_MOVE"], ["swap", "MEAL_MOVE_ACTION_SWAP"], ["replace", "MEAL_MOVE_ACTION_REPLACE"],
  ];

  it.each(moveChoices)("maps the %s choice to its wire enum and normalizes a legacy shopping projection", async (action, wire) => {
    const request = replies({ revision: revision.toString(), previewJson: JSON.stringify({
      draft: { ...wireDraft, inputReferences: null }, changed: [dinner, lunch], shoppingChanges: null,
    }) });
    await expect(previewMealMove({
      workspaceId, expectedRevision: revision, source: dinner, destination: lunch, action,
    }, new AbortController().signal)).resolves.toMatchObject({
      revision, draft: { currentRevision: revision, inputReferences: [] }, changed: [dinner, lunch], shoppingChanges: [],
    });
    expect(await sent(request)).toEqual([post("PreviewMealMove", {
      workspaceId, expectedRevision: revision.toString(), source: dinner, destination: lunch, action: wire,
    })]);
  });

  it("propagates cancellation to an in-flight move preview", async () => {
    const request = replies();
    request.mockImplementationOnce((_url, init) => new Promise((_resolve, reject) => {
      init?.signal?.addEventListener("abort", () => reject(new DOMException("Canceled", "AbortError")), { once: true });
    }));
    const controller = new AbortController();
    const result = previewMealMove({
      workspaceId, expectedRevision: revision, source: dinner, destination: lunch, action: "swap",
    }, controller.signal);
    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    controller.abort();
    await expect(result).rejects.toMatchObject({ code: Code.Canceled });
    expect(request.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
  });
});

describe("shopping reads and receipt commands", () => {
  const lineKey = "ingredient:tofu";
  const purchase = { lineKey, itemId: "tofu", label: "Tofu", amount: "400", unit: "g", price: "3.25", omitted: false, pickupId: "pickup-a" };
  const reviewId = "trip-a";
  const receipt = { reviewId, createdAt: "2026-09-21T16:00:00Z", lines: [purchase], recoveryAvailable: true };
  const scope = { ...week, expectedRevision: revision };
  const wireScope = { ...week, expectedRevision: revision.toString() };

  it("looks up a purchase receipt live and projects unknown money, acquisition details, and prep links", async () => {
    const allocation = { ...dinner, quantity: "4" };
    const leftover = { ...lunch, quantity: "2" };
    const added = { lineKey, label: "Tofu", amount: "400", unit: "g" };
    const actualSpend = { knownAmount: "6.2 USD", pricedLines: 2, totalLines: 3 };
    const request = replies({
      revision: revision.toString(), aisleOrder: ["produce", "chilled"],
      lines: [{ key: lineKey, label: "Tofu", checkoutTotal: "3.25", pickupAmount: "400", pickupUnit: "g", remainingToPickUp: "200" }],
      manualHistory: [{ key: "manual:paper", manual: true, manualRemoved: true, label: "Paper towels" }],
      latestPurchaseReview: { ...receipt, reviewId: "trip-b" }, purchaseLookup: { receipt },
      actualSpend,
      addedQuantities: [added],
      demandChanges: [{ lineKey, label: "Tofu", kind: "increased", beforeNeed: "100", afterNeed: "500", changeAmount: "400", unit: "g" }],
      preparations: [{ recipeId: "tofu", recipeRevision: "4", recipeName: meal.recipeName, prepQuantity: "4", source: allocation, leftovers: [leftover] }, { recipeId: "no-source" }],
    });
    await expect(getShoppingPreview({ ...scope, purchaseReviewId: reviewId })).resolves.toMatchObject({
      revision, aisleOrder: ["produce", "chilled"],
      lines: [{ key: lineKey, portionCost: "unknown", checkoutTotal: "3.25", actualSpend: "unknown", pickupAmount: "400", pickupUnit: "g", remainingToPickUp: "200" }],
      manualHistory: [{ key: "manual:paper", manual: true, manualRemoved: true }],
      latestPurchaseReview: { reviewId: "trip-b" }, purchaseLookup: { receipt },
      actualSpend,
      addedQuantities: [added],
      demandChanges: [{ lineKey, label: "Tofu", kind: "increased", beforeNeed: "100", afterNeed: "500", changeAmount: "400", unit: "g" }],
      preparations: [{ recipeId: "tofu", recipeRevision: 4n, source: allocation, leftovers: [leftover] }],
    });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(fetchWithOfflineReads).not.toHaveBeenCalled();
    const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(await sent(request)).toEqual([post("GetShoppingPreview", { ...wireScope, purchaseReviewId: reviewId, timeZone })]);
  });

  it("keeps a missing exact receipt distinct from an ordinary unscoped shopping read", async () => {
    const request = replies({ purchaseLookup: {} }, {});
    await expect(getShoppingPreview({ workspaceId, expectedRevision: revision, purchaseReviewId: reviewId })).resolves.toMatchObject({
      purchaseLookup: { receipt: undefined },
    });
    await expect(getShoppingPreview({ workspaceId, expectedRevision: revision })).resolves.toMatchObject({ purchaseLookup: undefined });
    expect(fetchWithFreshReads).toHaveBeenCalledTimes(1);
    expect(fetchWithOfflineReads).toHaveBeenCalledTimes(1);
    expect(await sent(request)).toEqual([
      post("GetShoppingPreview", { workspaceId, expectedRevision: revision.toString(), purchaseReviewId: reviewId }),
      post("GetShoppingPreview", { workspaceId, expectedRevision: revision.toString() }),
    ]);
  });

  it("requests the selected paper size and decodes PDF bytes and the authoritative revision", async () => {
    const request = replies({ filename: "groceries.pdf", content: btoa("%PDF"), revision: revision.toString() });
    await expect(exportGroceriesPDF({ ...scope, pageSize: "LETTER" })).resolves.toMatchObject({
      filename: "groceries.pdf", content: Uint8Array.of(37, 80, 68, 70), revision,
    });
    expect(await sent(request)).toEqual([post("ExportGroceriesPDF", { ...wireScope, pageSize: "LETTER" })]);
  });

  it("uses one durable manual item key when adding, removing, and reassigning an item", async () => {
    const item = { lineKey: "manual:tea", label: "Tea", amount: "1", unit: "box", aisle: "pantry" };
    const request = replies({}, {}, {}, {});
    await addManualShoppingItem(workspaceId, item);
    await setManualShoppingItemRemoved(workspaceId, item.lineKey, true);
    await setShoppingAisles(workspaceId, { lineKey: item.lineKey, aisle: "drinks" });
    await setShoppingAisles(workspaceId, { aisleOrder: ["drinks", "pantry"] });
    expect(await sent(request)).toEqual([
      post("AddManualShoppingItem", { workspaceId, ...item }),
      post("SetManualShoppingItemRemoved", { workspaceId, lineKey: item.lineKey, removed: true }),
      post("SetShoppingAisles", { workspaceId, lineKey: item.lineKey, aisle: "drinks" }),
      post("SetShoppingAisles", { workspaceId, aisleOrder: ["drinks", "pantry"] }),
    ]);
  });

  it("keeps checklist, pickup revision, and already-owned assertions distinct", async () => {
    const confirmed = { id: "pickup-a", amount: "400", unit: "g", stockCompatible: true };
    const pickup = { workspaceId, lineKey, pickupId: "pickup-a", expectedPickupId: "previous-pickup", amount: "400", unit: "g", expectedPlanRevision: revision };
    const request = replies({ checked: true }, { pickup: confirmed }, {}, { haveThis: true });
    await expect(setShoppingChecked({ workspaceId, lineKey, checked: true, expectedPlanRevision: revision })).resolves.toBe(true);
    await expect(setShoppingPickup(pickup)).resolves.toMatchObject(confirmed);
    await expect(setShoppingPickup({ ...pickup, expectedPickupId: "pickup-a", amount: "0" })).resolves.toBeUndefined();
    await expect(setShoppingHaveThis({ workspaceId, lineKey, haveThis: true })).resolves.toBe(true);
    expect(await sent(request)).toEqual([
      post("SetShoppingChecked", { workspaceId, lineKey, checked: true, expectedPlanRevision: revision.toString() }),
      post("SetShoppingPickup", { ...pickup, expectedPlanRevision: revision.toString() }),
      post("SetShoppingPickup", { ...pickup, expectedPickupId: "pickup-a", amount: "0", expectedPlanRevision: revision.toString() }),
      post("SetShoppingHaveThis", { workspaceId, lineKey, haveThis: true }),
    ]);
  });

  it("replays confirmation with the original receipt and pickup identities", async () => {
    const request = replies({ confirmed: true }, { confirmed: true });
    const command = { workspaceId, reviewId, lines: [purchase] };
    await confirmShoppingPurchases(command);
    await confirmShoppingPurchases(command);
    const { omitted: _, ...wirePurchase } = purchase;
    expect(await sent(request)).toEqual([
      post("ConfirmShoppingPurchases", { workspaceId, reviewId, lines: [wirePurchase] }),
      post("ConfirmShoppingPurchases", { workspaceId, reviewId, lines: [wirePurchase] }),
    ]);
  });

  it("uses the reviewed stock revision for a corrected receipt and omits it for a simple undo", async () => {
    const { omitted: _, ...wirePurchase } = purchase;
    const correction = { ...purchase, amount: "300" };
    const stockImpact = { itemId: "tofu", label: "Tofu", unit: "g", stockBefore: "400", stockAfter: "300", recordedUse: "200", shortfall: "0" };
    const token = "stock-preview-opaque";
    const request = replies({ revision: token, stockImpacts: [stockImpact] }, { recovered: true }, { recovered: true });
    const reviewed = await previewShoppingPurchaseCorrection({ workspaceId, reviewId, lines: [correction] });
    expect(reviewed).toMatchObject({ revision: token, stockImpacts: [stockImpact] });
    const recovery = { workspaceId, reviewId, replacementReviewId: "trip-a-corrected", expectedPreviewRevision: reviewed.revision };
    await recoverShoppingPurchase({ ...recovery, lines: [correction] });
    await recoverShoppingPurchase({ workspaceId, reviewId: "trip-b" });
    const lines = [{ ...wirePurchase, amount: "300" }];
    expect(await sent(request)).toEqual([
      post("PreviewShoppingPurchaseCorrection", { workspaceId, reviewId, lines }),
      post("RecoverShoppingPurchase", { ...recovery, lines }),
      post("RecoverShoppingPurchase", { workspaceId, reviewId: "trip-b" }),
    ]);
  });
});

it("records measured meal feedback and undoes it at the same date", async () => {
  const request = replies({}, { undone: true });
  await recordFeedback({ workspaceId, expectedRevision: revision, date: monday, recipeId: meal.recipeId, portion: "1.5", minutes: 13 });
  await undoFeedback({ workspaceId, date: monday });
  expect(await sent(request)).toEqual([
    post("RecordFeedback", { workspaceId, expectedRevision: revision.toString(), date: monday, recipeId: meal.recipeId, portion: "1.5", minutes: 13 }),
    post("UndoFeedback", { workspaceId, date: monday }),
  ]);
});
