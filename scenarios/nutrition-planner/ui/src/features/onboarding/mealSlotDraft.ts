const availableMealSlots = ["breakfast", "lunch", "dinner", "snack"] as const;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isAvailableMealSlot(value: string): value is (typeof availableMealSlots)[number] {
  return availableMealSlots.some((slot) => slot === value);
}

export function mealSlotsFromOnboardingDraft(draftJson?: string): string[] {
  if (!draftJson) return [];
  try {
    const draft: unknown = JSON.parse(draftJson);
    return isRecord(draft) && Array.isArray(draft.mealSlots)
      ? draft.mealSlots.filter((slot): slot is string => typeof slot === "string" && isAvailableMealSlot(slot))
      : [];
  } catch {
    return [];
  }
}

export function firstWeekSlots(dates: string[], selectedSlots: string[]) {
  const slots = selectedSlots.length ? selectedSlots : ["dinner"];
  return dates.flatMap((date) => slots.map((slotName) => ({ date, slotName, mode: "flexible", quantity: "1" })));
}
