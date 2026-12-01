import type { PrepMeal, PrepSlot } from "../api/planning";

const plannedCookPrefix = (date: string, slot: string) => "planned." + date + "." + Array.from(new TextEncoder().encode(slot), (byte) => byte.toString(16).padStart(2, "0")).join("") + ".";

export function plannedCookSessionID(date: string, slot: string) {
  return plannedCookPrefix(date, slot) + crypto.randomUUID();
}

export function isPlannedCookSession(sessionId: string, date: string, slot: string) {
  return sessionId.startsWith(plannedCookPrefix(date, slot));
}

export function prepRecipePath(meal: PrepMeal, source: PrepSlot, returnPath: string) {
  const params = new URLSearchParams({ return: returnPath, sourceDate: source.date, sourceSlot: source.slotName });
  if (meal.methodId) params.set("method", meal.methodId);
  const yieldAmount = meal.batchYield ?? meal.householdPortions ?? meal.portions;
  if (yieldAmount) params.set("yield", yieldAmount);
  return "/recipes/" + encodeURIComponent(meal.recipeId) + "/revisions/" + meal.revision + "?" + params.toString();
}

export function leftoverReviewPath(meal: { date: string; slotName: string }, returnPath: string) {
  const params = new URLSearchParams({ serveDate: meal.date, serveSlot: meal.slotName, return: returnPath });
  return "/groceries?" + params.toString();
}
