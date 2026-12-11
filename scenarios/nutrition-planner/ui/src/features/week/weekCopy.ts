import type { ExploreFitReason, PlanDraft, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { getCurrentLocale, i18n } from "../../i18n";
import { formatDate } from "../../i18n/format";
import type { ScheduledNutrient } from "../../lib/supplementNutrition";
import { nutrientName } from "../nutrition/nutrients";

const copy = strings.week;
type WeekKey = Extract<typeof copy[keyof typeof copy], string>;
export type WeekChange = { date: string; slotName: string; label: string };
type UnresolvedMeal = PlanDraft["unresolved"][number];

const mealSlotLabels = new Map<string, WeekKey>([
  ["breakfast", copy.breakfast], ["lunch", copy.lunch], ["dinner", copy.dinner], ["snack", copy.snack], ["meal", copy.meal],
]);

const standardMealOrder = ["breakfast", "lunch", "dinner"];
export function slotOrder(slot: string) {
  const index = standardMealOrder.indexOf(slot.toLowerCase());
  return index === -1 ? standardMealOrder.length : index;
}

export function mealSlotLabel(slot: string) {
  const key = mealSlotLabels.get(slot);
  return key ? i18n.t(key) : slot;
}

export function userControlledSlotLabel(meal: Pick<PlanDraft["occurrences"][number], "mode" | "recipeId">) {
  if (meal.recipeId) return undefined;
  if (meal.mode === "open") return copy.openSlotHeading;
  if (meal.mode === "social") return copy.socialMealHeading;
  return undefined;
}

const translationForUnresolved = new Map<string, WeekKey>([
  ["no_eligible_meal", copy.noEligible],
  ["no_meal_slot_match", copy.noSlotMatch],
  ["locked_recipe_ineligible", copy.lockedIneligible],
  ["selected_recipe_ineligible", copy.selectedIneligible],
]);

export function unresolvedMessage(item: UnresolvedMeal) {
  const quantity = item.householdQuantity || item.quantity;
  if (item.code === "prepared_portion_shortfall" && quantity) {
    return i18n.t(strings.preparedShortfall.unresolvedCount, { amount: quantity });
  }
  if (item.code === "dependent_leftover_unresolved" && quantity) {
    const portions = i18n.t(quantity === "1" ? copy.portionOne : copy.portionOther, { amount: quantity });
    return i18n.t(copy.unresolvedLeftoverPortions, { portions });
  }
  const key = translationForUnresolved.get(item.code);
  return getCurrentLocale() === "en" || !key ? item.message : i18n.t(key);
}

export function fitReasonMessage(reason: ExploreFitReason, slot: string) {
  if (getCurrentLocale() === "en") return reason.message;
  if (reason.code === "meal_slot_match") return i18n.t(copy.slotMatch, { slot: mealSlotLabel(slot) });
  if (reason.code === "meal_slot_mismatch") return i18n.t(copy.slotMismatch);
  if (reason.code === "meal_slot_unclassified") return i18n.t(copy.slotUnclassified);
  return reason.message;
}

export function operationError(reason: unknown, fallback: WeekKey | typeof strings.mealMove.previewFailed | typeof strings.mealMove.applyFailed) {
  return reason instanceof Error && getCurrentLocale() === "en" ? reason.message : i18n.t(fallback);
}

export function reviewDate(date: string) {
  return date && getCurrentLocale() !== "en" ? formatShortDate(date) : date;
}

const evidenceGaps = new Map<string, WeekKey>([
  ["Current comparable portion prices are missing for some meals.", copy.priceEvidenceGap],
  ["Active prep estimates are missing for some meals.", copy.prepEvidenceGap],
]);

export function evidenceGap(message: string) {
  const key = evidenceGaps.get(message);
  return key ? i18n.t(key) : message;
}

const supplementReasons = new Map<string, WeekKey>([
  ["catalog revision is not linked; nutrient amount remains unknown", copy.unlinkedSupplement],
  ["pinned catalog revision is unavailable; nutrient amount remains unknown", copy.unavailableSupplement],
  ["catalog revision has no nutrient assertions; contributions remain unknown", copy.emptySupplement],
  ["catalog contribution is incomplete", copy.incompleteSupplement],
  ["dose cannot be scaled exactly from the catalog basis", copy.supplementScalingFailed],
]);
const supplementEvidenceLabels = new Map<string, WeekKey>([
  ["label", copy.evidenceLabel], ["measured", copy.evidenceMeasured], ["calculated", copy.evidenceCalculated],
  ["estimated", copy.evidenceEstimated], ["imported", copy.evidenceImported],
]);

export function supplementContribution(contribution: ScheduledNutrient) {
  if (contribution.unresolvedReason) {
    const key = supplementReasons.get(contribution.unresolvedReason);
    if (key) return i18n.t(key);
    const unitMismatch = /^dose unit (.+) does not match nutrient basis (.+)$/.exec(contribution.unresolvedReason);
    return unitMismatch ? i18n.t(copy.supplementUnitMismatch, { doseUnit: unitMismatch[1], basis: unitMismatch[2] }) : contribution.unresolvedReason;
  }
  const key = supplementEvidenceLabels.get(contribution.evidence);
  const nutrient = contribution.nutrientId && getCurrentLocale() !== "en"
    ? nutrientName(i18n.t.bind(i18n), contribution.nutrientId)
    : contribution.nutrientId;
  return i18n.t(copy.expectedContribution, {
    nutrient: nutrient ? `${nutrient}: ` : "",
    amount: contribution.amount, unit: contribution.unit, evidence: key ? i18n.t(key) : contribution.evidence,
  });
}

export function shoppingFacts(line: ShoppingLine) {
  const amount = (value: string) => value === "unknown" ? i18n.t(copy.unknown) : value;
  return {
    label: line.label,
    need: amount(line.need),
    stock: amount(line.stock),
    missing: amount(line.missing),
    packages: amount(line.packageCount),
    price: amount(line.price),
  };
}

export function formatWeekday(date: string) {
  return formatDate(new Date(`${date}T12:00:00Z`), { weekday: "short", timeZone: "UTC" });
}
export function formatDay(date: string) { return formatDate(new Date(`${date}T12:00:00Z`), { day: "numeric", timeZone: "UTC" }); }
export function formatLongDate(date: string) { return formatDate(new Date(`${date}T12:00:00Z`), { weekday: "long", month: "long", day: "numeric", timeZone: "UTC" }); }
export function formatDateHeading(date: string) { return formatDate(new Date(`${date}T12:00:00Z`), { weekday: "long", month: "short", day: "numeric", timeZone: "UTC" }); }
export function formatShortDate(date: string) { return formatDate(new Date(`${date}T12:00:00Z`), { month: "short", day: "numeric", timeZone: "UTC" }); }

export function describeWeekChanges(before: PlanDraft | undefined, after: PlanDraft | undefined, dateLabel = reviewDate): WeekChange[] {
  if (!before || !after) return [];
  const keyOf = (item: Pick<PlanDraft["occurrences"][number], "date" | "slotName">) => `${item.date}|${item.slotName ?? "meal"}`;
  const previous = new Map(before.occurrences.map((item) => [keyOf(item), item]));
  const current = new Map(after.occurrences.map((item) => [keyOf(item), item]));
  const unresolvedDependents = new Map(after.unresolved.filter(({ code }) => code === "dependent_leftover_unresolved").map((item) => [keyOf(item), item]));
  const output: WeekChange[] = [];
  const occurrenceLabel = (item: PlanDraft["occurrences"][number]) =>
    item.recipeName || i18n.t(item.mode === "social" ? copy.changeSocialMeal : copy.changeOpenSlot);
  for (const [key, item] of current) {
    const { date } = item;
    const slotName = item.slotName ?? "meal";
    const slot = `${dateLabel(date)} · ${mealSlotLabel(slotName)}`;
    const prior = previous.get(key);
    if (!prior) output.push({ date, slotName, label: i18n.t(copy.changeAdded, { slot, recipe: occurrenceLabel(item) }) });
    if (item.recipeId && (item.householdQuantity || prior?.householdQuantity) && (prior?.householdQuantity ?? prior?.quantity) !== (item.householdQuantity ?? item.quantity)) {
      output.push({ date, slotName, label: i18n.t(strings.household.review, { slot, amount: item.householdQuantity ?? item.quantity }) });
    }
    if (!prior) continue;
    if (prior.leftoverSourceDate !== item.leftoverSourceDate || prior.leftoverSourceSlot !== item.leftoverSourceSlot) {
      const label = item.leftoverSourceDate
        ? i18n.t(copy.changeLeftover, { slot, date: dateLabel(item.leftoverSourceDate), sourceSlot: mealSlotLabel(item.leftoverSourceSlot ?? "meal") })
        : item.recipeId === prior.recipeId && item.recipeName && i18n.t(copy.changeCookFresh, { slot, recipe: item.recipeName });
      if (label) output.push({ date, slotName, label });
    }
    const mealChanged = prior.recipeId !== item.recipeId || prior.recipeRevision !== item.recipeRevision || prior.mode !== item.mode || prior.quantity !== item.quantity;
    if (mealChanged || prior.locked !== item.locked) {
      const lock = prior.locked === item.locked ? "" : i18n.t(item.locked ? copy.changeLocked : copy.changeUnlocked);
      const afterName = occurrenceLabel(item);
      const label = mealChanged
        ? i18n.t(copy.changeMeal, { slot, before: occurrenceLabel(prior), after: afterName, lock })
        : i18n.t(copy.changeLockOnly, { slot, recipe: afterName, lock });
      output.push({ date, slotName, label });
    }
  }
  for (const [key, item] of previous) {
    if (current.has(key)) continue;
    const slotName = item.slotName ?? "meal";
    const slot = `${dateLabel(item.date)} · ${mealSlotLabel(slotName)}`;
    const gap = unresolvedDependents.get(key);
    const quantity = gap?.householdQuantity || gap?.quantity;
    const label = quantity
      ? i18n.t(copy.changeLeaveUnresolved, { slot, portions: i18n.t(quantity === "1" ? copy.portionOne : copy.portionOther, { amount: quantity }) })
      : i18n.t(copy.changeRemoved, { slot, recipe: occurrenceLabel(item) });
    output.push({ date: item.date, slotName, label });
  }
  return output;
}

