import type { ExploreRecipe } from "../../api/planning";

export const exploreFilterNames = ["quick", "stovetop", "favorites", "ingredients"] as const;
export type ExploreFilter = typeof exploreFilterNames[number];

function isStovetop(method: ExploreRecipe["methodAssessments"][number]) {
  return method.requiredAppliances?.some((id) => id === "stove" || id === "cooktop") ?? false;
}

export function methodMatches(method: ExploreRecipe["methodAssessments"][number], quick: boolean, stovetop: boolean, activeTimeLimit = 15) {
  return method.status === "eligible"
    && (!quick || (method.activeMinutes !== undefined && method.activeMinutes <= activeTimeLimit))
    && (!stovetop || isStovetop(method));
}

