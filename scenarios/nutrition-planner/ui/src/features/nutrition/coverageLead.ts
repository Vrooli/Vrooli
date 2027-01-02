import type { CoverageSlice } from "../../api/nutrition";

export type CoveredNutrient = CoverageSlice["nutrients"][number];

const leadOrder = ["energy_kcal", "protein", "carbohydrate", "fat", "fiber"];

/** Choose the highest-priority numeric nutrient for the compact phone glance. */
export function leadingKnownNutrient(coverage: Pick<CoverageSlice, "nutrients">): CoveredNutrient | undefined {
  const ordered = [
    ...coverage.nutrients.filter((item) => leadOrder.includes(item.nutrientId)),
    ...coverage.nutrients.filter((item) => !leadOrder.includes(item.nutrientId)),
  ];
  return ordered.find((item) => item.known !== "unknown");
}
