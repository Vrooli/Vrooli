import { describe, expect, it } from "vitest";
import { firstWeekSlots, mealSlotsFromOnboardingDraft } from "./mealSlotDraft";

describe("mealSlotsFromOnboardingDraft", () => {
  it("keeps supported slots from a saved onboarding draft", () => {
    expect(mealSlotsFromOnboardingDraft(JSON.stringify({ mealSlots: ["breakfast", "dinner"] })))
      .toEqual(["breakfast", "dinner"]);
    expect(firstWeekSlots(["2026-12-01"], mealSlotsFromOnboardingDraft(JSON.stringify({ mealSlots: ["dinner"] }))))
      .toEqual([{ date: "2026-12-01", slotName: "dinner", mode: "flexible", quantity: "1" }]);
  });

  it.each([
    undefined,
    "",
    "not-json",
    "null",
    "[]",
    JSON.stringify({ mealSlots: "dinner" }),
    JSON.stringify({ mealSlots: ["breakfast", null, "brunch", 4, "lunch"] }),
  ])("returns only safe slots for malformed or unexpected draft data: %s", (draft) => {
    const result = mealSlotsFromOnboardingDraft(draft);
    if (draft === JSON.stringify({ mealSlots: ["breakfast", null, "brunch", 4, "lunch"] })) {
      expect(result).toEqual(["breakfast", "lunch"]);
    } else {
      expect(result).toEqual([]);
    }
  });
});
