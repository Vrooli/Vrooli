/**
 * Nutrition Planner's calendar-event vocabulary: the event kinds and the
 * provenance stored with an accepted event (docs/nutrition-event-contract.md).
 * The calendar client validates replies against it; the handoff parser builds
 * proposals from it.
 */

export const NUTRITION_KINDS = ["meal", "prep", "cook", "shopping", "fast"] as const;
export type NutritionKind = (typeof NUTRITION_KINDS)[number];

/** Typed provenance (`nutrition.v1`), immutable once the event exists. */
export type NutritionOrigin = {
  contract_version: 1;
  workspace_id: string;
  source_event_id: string;
  event_kind: NutritionKind;
  plan_revision: string;
  recipe_id?: string;
  recipe_revision?: string;
};

/** Older prep/cook links' provenance, still created and read as is. */
export type MealOrigin = {
  workspace_id: string;
  planned_date: string;
  slot: string;
  purpose: "prep" | "cook";
  plan_revision: string;
  recipe_id: string;
  recipe_revision: string;
  method_id?: string;
  timezone: string;
};
