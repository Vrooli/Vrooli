import type { TFunction } from "i18next";
import type { NutritionTarget } from "../../api/nutrition";
import { strings } from "../../consts/strings";

export function lowerTargetLabel(t: TFunction, target: Pick<NutritionTarget, "lower" | "provenance">, amount = target.lower) {
  if (target.provenance.toLowerCase().includes("adequate intake")) {
    return t(strings.nutritionPage.adequateIntake, { amount });
  }
  return t(strings.nutritionPage.minimum, { amount });
}

