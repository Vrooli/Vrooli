import { localDateString } from "./dates";

export type PriorityMeal = { date: string; slotName: string };

export function mealPrioritiesPath({ date, slotName }: PriorityMeal): string {
  return "/kitchen?" + new URLSearchParams({ tab: "preferences", mealDate: date, mealSlot: slotName }).toString();
}

export function isLocalPlanningDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  return localDateString(new Date(`${value}T12:00:00`)) === value;
}

export function priorityMealFromSearch(params: URLSearchParams): PriorityMeal | undefined {
  const date = params.get("mealDate");
  const slotName = params.get("mealSlot");
  if (date && slotName?.trim() && isLocalPlanningDate(date) && date >= localDateString()) {
    return { date, slotName };
  }
}

export function planningDateInZone(timeZone: string, now = new Date()): string {
  if (!timeZone) return localDateString(now);
  try {
    const parts = new Intl.DateTimeFormat("en", { timeZone, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(now);
    const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((value) => value.type === type)?.value;
    return `${part("year") ?? ""}-${part("month") ?? ""}-${part("day") ?? ""}`;
  } catch {
    // A browser with older time-zone data can still show the schedule in local time.
    return localDateString(now);
  }
}

export function isFlexibleMeal(meal: { mode?: string; locked: boolean }): boolean {
  return !meal.locked && (!meal.mode || meal.mode === "flexible");
}
