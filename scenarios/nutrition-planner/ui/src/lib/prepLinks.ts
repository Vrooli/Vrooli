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

export function plannedCookSessionSource(sessionId: string) {
  const match = /^planned\.(\d{4}-\d{2}-\d{2})\.([0-9a-f]+)\./i.exec(sessionId);
  if (!match || !match[1] || !match[2] || match[2].length % 2 !== 0) return undefined;
  const date = new Date(`${match[1]}T00:00:00Z`);
  if (Number.isNaN(date.getTime()) || date.toISOString().slice(0, 10) !== match[1]) return undefined;
  try {
    const bytes = Uint8Array.from(match[2].match(/.{2}/g) ?? [], (byte) => Number.parseInt(byte, 16));
    const slot = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    return slot ? { date: match[1], slot } : undefined;
  } catch {
    return undefined;
  }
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

export function plannedRecipePath(recipeId: string, revision: bigint, source: PrepSlot, returnPath: string) {
  const params = new URLSearchParams({
    sourceDate: source.date,
    sourceSlot: source.slotName,
    return: localReturnPath(returnPath),
  });
  return `/recipes/${encodeURIComponent(recipeId)}/revisions/${revision}?${params}`;
}

export function leftoverReviewPath(meal: { date: string; slotName: string }, returnPath: string, _workspace?: string) {
  const params = new URLSearchParams({ serveDate: meal.date, serveSlot: meal.slotName, return: localReturnPath(returnPath) });
  return "/groceries?" + params.toString();
}

export function preparedResidualAmount(draft: PlanDraft, meal: PrepSlot) {
  const residual = draft.unresolved.find((entry) => entry.date === meal.date && entry.slotName === meal.slotName && entry.code === "prepared_portion_shortfall");
  return residual?.householdQuantity || residual?.quantity;
}
