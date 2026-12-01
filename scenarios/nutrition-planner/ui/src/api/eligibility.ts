import { createClient } from "@connectrpc/connect";
import { EligibilityService } from "@vrooli/proto-types/nutrition-planner/v1/eligibility/eligibility_pb";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { transport } from "./client";

const client = createClient(EligibilityService, transport);

export type FoodRules = Pick<Profile, "activeRules" | "allergies" | "excludedGroups">;

export async function evaluateFoodRules(workspaceId: string, rules: FoodRules, recipe: Recipe, profileRevision: bigint) {
  const result = await client.evaluate({
    workspaceId, profileRevision, recipeRevision: recipe.revision,
    allergies: rules.allergies,
    excludedGroups: [...new Set([...rules.activeRules, ...rules.excludedGroups])],
    recipeGroups: recipe.groups,
    allergenEvidence: recipe.allergenEvidence,
  });
  return result.reasons.filter(({ code }) => code === "excluded_group" || code === "allergen_evidence_unknown" || code === "allergen_present");
}
