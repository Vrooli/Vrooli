import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { equipmentCatalog } from "../kitchen/equipmentCatalog";

type EligibilityReason = { code: string; rule: string };

const copy = strings.setupPlanImpact;
const reasonKeys = {
  excluded_group: copy.excludedGroup,
  allergen_present: copy.allergenPresent,
  allergen_evidence_unknown: copy.allergenUnknown,
  appliance_free_method_not_supported: copy.applianceNeeded,
  method_requirement_unavailable: copy.capabilityUnavailable,
  method_missing: copy.methodMissing,
  preparation_mode_missing: copy.methodIncomplete,
  preparation_mode_unknown: copy.methodIncomplete,
  method_requirements_missing: copy.methodIncomplete,
  method_requirement_invalid: copy.methodIncomplete,
  recipe_revision_unpinned: copy.unpinnedRecipe,
  recipe_revision_unavailable: copy.unavailableRecipe,
};

const equipmentRuleLabels = Object.fromEntries(Object.values(equipmentCatalog).flatMap((choices) => choices.map(({ id, label }) => [id, label])));
const ruleLabels = {
  ...strings.kitchenFood,
  ...equipmentRuleLabels,
  stock_pot: strings.kitchen.stockpot,
  sheet_pan: strings.kitchen.bakingSheet,
};

export function savedPlanReasonText(t: TFunction, reason: EligibilityReason) {
  const key = Object.entries(reasonKeys).find(([code]) => code === reason.code)?.[1];
  const label = Object.entries(ruleLabels).find(([id]) => id === reason.rule.replace(/-/g, "_"))?.[1];
  return t(key ?? copy.evidenceNeeded, { rule: label ? t(label) : reason.rule.replace(/[_-]/g, " ") });
}

export function savedPlanFindingStatusKey(status: string) {
  return status === "ineligible" ? copy.conflict : copy.needsReview;
}
