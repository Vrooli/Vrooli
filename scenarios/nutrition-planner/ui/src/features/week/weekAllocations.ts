import type { PlanDraft, PlanOccurrence, PrepSlot } from "../../api/planning";

type Allocation = PrepSlot & { portions?: string };
export type WeekBatchAllocation = {
  yield: string;
  ownPortions?: string;
  laterMeals: Allocation[];
};

export function sameMealSlot(a: { date: string; slotName?: string }, b: PrepSlot) {
  return a.date === b.date && (a.slotName ?? "meal") === b.slotName;
}

export function weekMealId({ date, slotName }: PrepSlot) {
  return `week-meal-${date}-${encodeURIComponent(slotName)}`;
}

export function weekDayPath(meal: PrepSlot, firstDate: string, lastDate: string, workspace: string, view: "meals" | "time-cost") {
  const start = meal.date < firstDate || meal.date > lastDate ? meal.date : firstDate;
  const params = new URLSearchParams({ start, date: meal.date, range: "day", view });
  if (workspace) params.set("workspace", workspace);
  return `/week?${params.toString()}#${weekMealId(meal)}`;
}

export function weekBatchAllocations(draft: PlanDraft) {
  const occurrencesBySlot = new Map<string, PlanOccurrence>();
  for (const meal of draft.occurrences) {
    occurrencesBySlot.set(weekMealId({ date: meal.date, slotName: meal.slotName ?? "meal" }), meal);
  }
  const batches = new Map<string, WeekBatchAllocation>();
  for (const day of draft.prep?.days ?? []) {
    for (const meal of day.meals) {
      if (!meal.batchYield || !meal.laterUses?.length) continue;
      const key = weekMealId({ date: day.date, slotName: meal.slotName });
      const source = occurrencesBySlot.get(key);
      if (!source || source.recipeId !== meal.recipeId || (source.recipeRevision && source.recipeRevision !== meal.revision)) continue;
      batches.set(key, {
        yield: meal.batchYield,
        ownPortions: meal.householdPortions || meal.portions,
        laterMeals: meal.laterUses.map((target) => {
          const occurrence = occurrencesBySlot.get(weekMealId(target));
          // The workload includes links outside the requested range, where the
          // plan response does not include the consumer's quantity.
          const portions = occurrence?.leftoverSourceDate === day.date && occurrence.leftoverSourceSlot === meal.slotName
            ? occurrence.householdQuantity || occurrence.quantity : undefined;
          return { ...target, portions };
        }),
      });
    }
  }
  return batches;
}
