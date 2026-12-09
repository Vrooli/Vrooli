import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";

// IDs and canonical units match the backend nutrient registry.
export const nutrientOptions = [
  ["protein", "g", strings.nutritionPage.names.protein],
  ["energy_kcal", "kcal", strings.nutritionPage.names.energy_kcal],
  ["carbohydrate", "g", strings.nutritionPage.names.carbohydrate],
  ["fat", "g", strings.nutritionPage.names.fat],
  ["fiber", "g", strings.nutritionPage.names.fiber],
  ["calcium", "mg", strings.nutritionPage.names.calcium],
  ["iron", "mg", strings.nutritionPage.names.iron],
  ["magnesium", "mg", strings.nutritionPage.names.magnesium],
  ["potassium", "mg", strings.nutritionPage.names.potassium],
  ["sodium", "mg", strings.nutritionPage.names.sodium],
  ["vitamin_a", "ug", strings.nutritionPage.names.vitamin_a],
  ["vitamin_c", "mg", strings.nutritionPage.names.vitamin_c],
  ["vitamin_d", "ug", strings.nutritionPage.names.vitamin_d],
  ["vitamin_e", "mg", strings.nutritionPage.names.vitamin_e],
  ["vitamin_k", "ug", strings.nutritionPage.names.vitamin_k],
  ["vitamin_b12", "ug", strings.nutritionPage.names.vitamin_b12],
  ["thiamin", "mg", strings.nutritionPage.names.thiamin],
  ["riboflavin", "mg", strings.nutritionPage.names.riboflavin],
  ["folate", "ug", strings.nutritionPage.names.folate],
  ["folate_equivalents", "ug", strings.nutritionPage.names.folate_equivalents],
  ["niacin", "mg", strings.nutritionPage.names.niacin],
  ["niacin_equivalents", "mg", strings.nutritionPage.names.niacin_equivalents],
  ["vitamin_b6", "mg", strings.nutritionPage.names.vitamin_b6],
  ["choline", "mg", strings.nutritionPage.names.choline],
  ["iodine", "ug", strings.nutritionPage.names.iodine],
  ["phosphorus", "mg", strings.nutritionPage.names.phosphorus],
  ["zinc", "mg", strings.nutritionPage.names.zinc],
  ["selenium", "ug", strings.nutritionPage.names.selenium],
  ["copper", "mg", strings.nutritionPage.names.copper],
  ["manganese", "mg", strings.nutritionPage.names.manganese],
  ["omega3_ala", "g", strings.nutritionPage.names.omega3_ala],
  ["omega3_epa", "g", strings.nutritionPage.names.omega3_epa],
  ["omega3_dha", "g", strings.nutritionPage.names.omega3_dha],
  ["omega6_la", "g", strings.nutritionPage.names.omega6_la],
] as const;

export type NutritionScope = "planned" | "recorded" | "expected";
export const massUnitExponents = { g: 0, mg: -3, ug: -6 } as const;
export type NutritionMassUnit = keyof typeof massUnitExponents;
export function isNutritionMassUnit(value: string): value is NutritionMassUnit {
  return Object.keys(massUnitExponents).some((unit) => unit === value);
}
export const nutritionMassUnits = Object.keys(massUnitExponents).filter(isNutritionMassUnit);

export const scopeLabels = {
  planned: strings.nutritionPage.planned,
  recorded: strings.nutritionPage.recorded,
  expected: strings.nutritionPage.expected,
} satisfies Record<NutritionScope, string>;

export const scopeDescriptions = {
  planned: strings.nutritionPage.plannedDescription,
  recorded: strings.nutritionPage.recordedDescription,
  expected: strings.nutritionPage.expectedDescription,
} satisfies Record<NutritionScope, string>;

export function isNutritionScope(value: string): value is NutritionScope {
  return Object.keys(scopeLabels).some((scope) => scope === value);
}

type NutrientName = (typeof nutrientOptions)[number][2];

const nutrientNames = new Map<string, NutrientName>(nutrientOptions.map(([id, , name]) => [id, name]));

export const unitName = (value: string) => (value === "ug" ? "µg" : value);

export function nutrientName(t: TFunction, id: string) {
  const name = nutrientNames.get(id);
  return name ? t(name) : id.replace(/_/g, " ");
}
