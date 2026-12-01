import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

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
};

export const mealSlots = ["breakfast", "lunch", "dinner"] as const;
const defaults: SetupAnswers = {
  preset: "everything", allergies: "", excludedGroups: [], appliances: [], cookware: [], mealSlots: [],
  householdServings: "1", cost: .34, effort: .33, variety: .33,
};

type StoredSetupDraft = Partial<SetupAnswers> & { step?: number };
export type SetupDocument = Record<string, unknown> & {
  step?: number;
  setupCompleted?: boolean;
  setupDraft?: StoredSetupDraft;
  mealSlots?: unknown;
};

export function readSetup(profile?: Profile) {
  const parsed: unknown = profile?.draftJson ? JSON.parse(profile.draftJson) : {};
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("Invalid setup draft.");
  const saved = parsed as SetupDocument;
  const legacy = !saved.setupCompleted && !saved.setupDraft && typeof saved.step === "number" ? saved as StoredSetupDraft : undefined;
  const candidate = saved.setupDraft ?? legacy;
  const storedStep = candidate?.step;
  const step = typeof storedStep === "number" && Number.isInteger(storedStep) ? storedStep : 0;
  const answers = activeAnswers(profile, saved.mealSlots);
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
      appliances: stringList(editable?.appliances, answers.appliances).filter((item) => item !== "none"),
      cookware: stringList(editable?.cookware, answers.cookware),
      mealSlots: selectedSlots(candidate?.mealSlots ?? answers.mealSlots),
      householdServings: typeof editable?.householdServings === "string" ? editable.householdServings : answers.householdServings,
      cost: weight(editable?.cost, answers.cost),
      effort: weight(editable?.effort, answers.effort),
      variety: weight(editable?.variety, answers.variety),
    },
  };
}

export function activeAnswers(profile?: Profile, storedSlots?: unknown): SetupAnswers {
  if (!profile) return defaults;
  return {
    preset: profile.preset || defaults.preset,
    allergies: profile.allergies.join(", "),
    excludedGroups: profile.excludedGroups,
    appliances: profile.appliances,
    cookware: profile.cookware,
    mealSlots: selectedSlots(storedSlots),
    householdServings: String(profile.householdServings ?? 1),
    cost: profile.costWeight,
    effort: profile.effortWeight,
    variety: profile.varietyWeight,
  };
}

function selectedSlots(value: unknown): string[] {
  const selected: unknown[] = Array.isArray(value) ? value : [];
  return mealSlots.filter((slot) => selected.includes(slot));
}

function stringList(value: unknown, fallback: string[]): string[] {
  const items: unknown[] = Array.isArray(value) ? value : fallback;
  return items.filter((item): item is string => typeof item === "string");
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
