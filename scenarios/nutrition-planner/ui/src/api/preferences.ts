import { createClient } from "@connectrpc/connect";
import { PlanningService } from "@vrooli/proto-types/nutrition-planner/v1/planning/planning_pb";

import type { SwapMealChange } from "./planning";
import { transport } from "./client";

const client = createClient(PlanningService, transport);

export type PreferenceMeal = { recipeId: string; recipeName: string; date: string; slotName?: string };
export type FeedbackReason = "bored" | "too_much_work" | "missing_ingredients" | "different_craving" | "social_meal" | "still_hungry" | "other";
export type MealChoice = "keep_in_rotation" | "less_often" | "exclude" | "allow";

type SignalInput = {
  workspaceId: string;
  eventKey: string;
  recipeId: string;
  mealDate?: string;
  slotName?: string;
} & ({ source: "swap" | "deviation"; signal: FeedbackReason } | { source: "meal_choice"; signal: MealChoice });

export function recordMealPreference(input: SignalInput) {
  return client.recordMealPreference(input);
}

export function getMealPreferences(workspaceId: string) {
  return client.getMealPreferences({ workspaceId });
}

export function updateMealPreferences(workspaceId: string, input: { cooldownDays?: number; resetLearned?: boolean; quickActiveMinutes?: number; crossSlotFrequency?: number; slotPairs?: { suggestedSlot: string; targetSlot: string; frequency: number }[] }) {
  return client.updateMealPreferences({ workspaceId, ...input });
}

export function newMealPreferenceEventKey() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export function mealFromSwapChanges(changes: readonly SwapMealChange[], date: string, slotName: string, fallback?: PreferenceMeal): PreferenceMeal | undefined {
  const changed = changes.find((change) => change.date === date && change.slotName === slotName);
  if (changed?.beforeId) {
    return { recipeId: changed.beforeId, recipeName: changed.beforeName, date, slotName };
  }
  return fallback;
}
