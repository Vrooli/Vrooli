import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";

export type MealSlot = "Breakfast" | "Lunch" | "Dinner" | "Snack";

const slotKeys = new Map<string, (typeof strings.meals)["breakfast" | "lunch" | "dinner" | "snack"]>([
  ["breakfast", strings.meals.breakfast],
  ["lunch", strings.meals.lunch],
  ["dinner", strings.meals.dinner],
  ["snack", strings.meals.snack],
]);

export function mealSlotLabel(t: TFunction, slot: string, capitalized = false) {
  const key = slotKeys.get(slot.toLowerCase());
  const label = key ? t(key) : slot;
  return capitalized ? label.charAt(0).toLocaleUpperCase() + label.slice(1) : label;
}
