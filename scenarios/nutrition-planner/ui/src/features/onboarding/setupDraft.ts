import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { canonicalEquipmentIds, equipmentCatalog } from "../kitchen/equipmentCatalog";

export type SetupAnswers = {
  preset: string;
  allergies: string;
  excludedGroups: string[];
  appliances: string[];
  cookware: string[];
  mealSlots: string[];
  householdServings: string;
  cost: number;
  effort: number;
  variety: number;
  ageYears: string;
  energySex: string;
  heightCm: string;
  weightKg: string;
  activityLevel: string;
};

export const mealSlots = ["breakfast", "lunch", "dinner", "snack"] as const;
const allAppliances = equipmentCatalog.appliances.map(({ id }) => id);
const defaults: SetupAnswers = {
  preset: "vegan", allergies: "", excludedGroups: [], appliances: allAppliances, cookware: [], mealSlots: ["breakfast", "lunch", "dinner"],
  householdServings: "1", cost: .34, effort: .33, variety: .33,
  // Start with the operator-provided baseline. Height remains required because
  // the NASEM energy estimate uses it and it has not been provided yet.
  ageYears: "30", energySex: "male", heightCm: "", weightKg: "81.6", activityLevel: "active",
};

export type SetupDocument = Record<string, unknown>;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function readSetup(profile?: Profile) {
  const parsed: unknown = profile?.draftJson ? JSON.parse(profile.draftJson) : {};
  if (!isRecord(parsed)) throw new Error("Invalid setup draft.");
  const saved: SetupDocument = parsed;
  const legacy = !saved.setupCompleted && !saved.setupDraft && typeof saved.step === "number" ? saved : undefined;
  const storedDraft = isRecord(saved.setupDraft) ? saved.setupDraft : undefined;
  const candidate = storedDraft ?? legacy;
  const personal = isRecord(saved.personalNutritionProfile) ? saved.personalNutritionProfile : undefined;
  const storedStep = candidate?.step;
  const step = typeof storedStep === "number" && Number.isInteger(storedStep) ? storedStep : 0;
  const answers = activeAnswers(profile, saved.mealSlots, candidate ?? personal);
  // Older final-step drafts can be stale relative to the applied restrictions.
  // Preserve the active settings and recover the last slot selection there.
  const editable = legacy && step === 3 ? undefined : candidate;
  const entered = typeof editable?.allergies === "string" ? editable.allergies : answers.allergies;
  return {
    saved,
    completed: saved.setupCompleted === true,
    editing: Boolean(candidate),
    step: Math.min(3, Math.max(0, legacy ? step + Number(step !== 0) : step)),
    answers: {
      preset: typeof editable?.preset === "string" ? editable.preset : answers.preset,
      allergies: legacy ? [...new Set([...enteredAllergies(answers.allergies), ...enteredAllergies(entered)])].join(", ") : entered,
      excludedGroups: stringList(editable?.excludedGroups, answers.excludedGroups),
      appliances: configuredAppliances(stringList(editable?.appliances, answers.appliances), answers.appliances),
      cookware: canonicalEquipmentIds(stringList(editable?.cookware, answers.cookware)),
      mealSlots: selectedSlots(candidate?.mealSlots ?? answers.mealSlots),
      householdServings: typeof editable?.householdServings === "string" ? editable.householdServings : answers.householdServings,
      cost: weight(editable?.cost, answers.cost),
      effort: weight(editable?.effort, answers.effort),
      variety: weight(editable?.variety, answers.variety),
      ageYears: stringValue(editable?.ageYears) || answers.ageYears,
      energySex: stringValue(editable?.energySex) || answers.energySex,
      heightCm: stringValue(editable?.heightCm) || answers.heightCm,
      weightKg: stringValue(editable?.weightKg) || answers.weightKg,
      activityLevel: stringValue(editable?.activityLevel) || answers.activityLevel,
    },
  };
}

export function activeAnswers(profile?: Profile, storedSlots?: unknown, personal?: Record<string, unknown>): SetupAnswers {
  if (!profile) return {
    ...defaults,
    ageYears: stringValue(personal?.ageYears) || defaults.ageYears,
    energySex: stringValue(personal?.energySex ?? personal?.sex) || defaults.energySex,
    heightCm: stringValue(personal?.heightCm) || defaults.heightCm,
    weightKg: stringValue(personal?.weightKg) || defaults.weightKg,
    activityLevel: stringValue(personal?.activityLevel) || defaults.activityLevel,
  };
  return {
    preset: profile.preset || defaults.preset,
    allergies: profile.allergies.join(", "),
    excludedGroups: profile.excludedGroups,
    appliances: configuredAppliances(profile.appliances, defaults.appliances),
    cookware: canonicalEquipmentIds(profile.cookware),
    mealSlots: selectedSlots(storedSlots),
    householdServings: String(profile.householdServings ?? 1),
    cost: profile.costWeight,
    effort: profile.effortWeight,
    variety: profile.varietyWeight,
    ageYears: stringValue(personal?.ageYears),
    energySex: stringValue(personal?.sex),
    heightCm: stringValue(personal?.heightCm),
    weightKg: stringValue(personal?.weightKg),
    activityLevel: stringValue(personal?.activityLevel),
  };
}

function stringValue(value: unknown) {
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}

function selectedSlots(value: unknown): string[] {
  const selected: unknown[] = Array.isArray(value) ? value : [];
  return mealSlots.filter((slot) => selected.includes(slot));
}

function stringList(value: unknown, fallback: string[]): string[] {
  const items: unknown[] = Array.isArray(value) ? value : fallback;
  return items.filter((item): item is string => typeof item === "string");
}

function configuredAppliances(value: readonly string[], fallback: readonly string[]) {
  const configured = canonicalEquipmentIds(value.filter((item) => item !== "none"));
  return configured.length ? configured : [...fallback];
}

function weight(value: unknown, fallback: number) {
  return typeof value === "number" && value >= 0 && value <= 1 ? value : fallback;
}

export function activeDocument(document: SetupDocument) {
  const next = { ...document };
  delete next.setupDraft;
  return next;
}

export function enteredAllergies(value: string) {
  return value.split(",").map((item) => item.trim()).filter(Boolean);
}
