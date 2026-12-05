import type { PlanDraft, PrepMeal, PrepSlot } from "../api/planning";

const plannedCookPrefix = (date: string, slot: string) => "planned." + date + "." + Array.from(new TextEncoder().encode(slot), (byte) => byte.toString(16).padStart(2, "0")).join("") + ".";

function localReturnPath(path: string) {
  const url = new URL(path, "http://nutrition-planner.local");
  url.searchParams.delete("workspace");
  return url.pathname + url.search + url.hash;
}

export function plannedCookSessionID(date: string, slot: string) {
  return plannedCookPrefix(date, slot) + crypto.randomUUID();
}

export function isPlannedCookSession(sessionId: string, date: string, slot: string) {
  return sessionId.startsWith(plannedCookPrefix(date, slot));
}

export function prepRecipePath(meal: PrepMeal, source: PrepSlot, returnPath: string, _workspace?: string) {
  const params = new URLSearchParams({ return: localReturnPath(returnPath) });
  if (!meal.batchYield || meal.methodId) {
    params.set("sourceDate", source.date);
    params.set("sourceSlot", source.slotName);
    if (meal.methodId) params.set("method", meal.methodId);
    const yieldAmount = meal.batchYield ?? meal.householdPortions ?? meal.portions;
    if (yieldAmount) params.set("yield", yieldAmount);
  }
  return `/recipes/${encodeURIComponent(meal.recipeId)}/revisions/${meal.revision}?${params}`;
}

export function leftoverReviewPath(meal: { date: string; slotName: string }, returnPath: string, _workspace?: string) {
  const params = new URLSearchParams({ serveDate: meal.date, serveSlot: meal.slotName, return: localReturnPath(returnPath) });
  return "/groceries?" + params.toString();
}

export function preparedResidualAmount(draft: PlanDraft, meal: PrepSlot) {
  const residual = draft.unresolved.find((entry) => entry.date === meal.date && entry.slotName === meal.slotName && entry.code === "prepared_portion_shortfall");
  return residual?.householdQuantity || residual?.quantity;
}
