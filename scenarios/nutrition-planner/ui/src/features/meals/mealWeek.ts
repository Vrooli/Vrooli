import { useEffect, useState } from "react";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { getPlan } from "../../api/planning";
import { nextSevenDates } from "../../lib/dates";

export const mealTimes = ["breakfast", "lunch", "snack", "dinner"] as const;
type MealTime = typeof mealTimes[number];

export function mealTime(value: string) {
  return mealTimes.find((time) => time === value.trim().toLowerCase());
}

type Schedule = { times: Set<MealTime>; dates: Set<string>; count: number };

export function recipeTimes(recipe: Recipe, schedule?: Schedule) {
  const times = new Set(schedule?.times);
  for (const group of [...recipe.mealSlots, ...recipe.groups]) {
    const time = mealTime(group);
    if (time) times.add(time);
  }
  return times;
}

export function useMealWeek(workspaceId: string) {
  const [days] = useState(() => nextSevenDates());
  const [schedule, setSchedule] = useState<Map<string, Schedule>>();
  useEffect(() => {
    if (!workspaceId) return;
    let active = true;
    void getPlan({ workspaceId, fromDate: days[0], toDate: days[6] }).then(({ draft }) => {
      if (!active) return;
      const meals = new Map<string, Schedule>();
      for (const { recipeId, date, slotName } of draft.occurrences) {
        if (!recipeId || !days.includes(date)) continue;
        const entry = meals.get(recipeId) ?? { times: new Set<MealTime>(), dates: new Set<string>(), count: 0 };
        const time = mealTime(slotName || "");
        if (time) entry.times.add(time);
        entry.dates.add(date);
        entry.count++;
        meals.set(recipeId, entry);
      }
      setSchedule(meals);
    }).catch(() => {
      // Omit schedule-based claims when the plan is unavailable.
    });
    return () => { active = false; };
  }, [workspaceId, days]);
  return { schedule, days };
}
