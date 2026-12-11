import { describe, expect, it } from "vitest";
import { reviewRoutine } from "./routineCapture";
import ar from "../../i18n/locales/ar.json";
import ja from "../../i18n/locales/ja.json";

describe("reviewRoutine", () => {
  it("preserves source, detects only stated meals, slots, foods and supplements, and leaves missing facts unknown", () => {
    const source = "Breakfast (daily): smoothie\nLunch (weekdays): tofu meal\nSnack (most afternoons): crunchy snacks\nSupplement: recurring, product and dose not recorded";
    const review = reviewRoutine(source);

    expect(review.sourceText).toBe(source);
    expect(review.meals.map(({ slot, recurrence, name, foods }) => ({ slot, recurrence, name, foods }))).toEqual([
      { slot: "Breakfast", recurrence: "daily", name: "smoothie", foods: ["smoothie"] },
      { slot: "Lunch", recurrence: "weekdays", name: "tofu meal", foods: ["tofu"] },
      { slot: "Snack", recurrence: "most afternoons", name: "crunchy snacks", foods: ["crunchy snacks"] },
    ]);
    expect(review.supplements).toEqual(["Supplement: recurring, product and dose not recorded"]);
    expect(review.questions).toHaveLength(4);
    expect(review.questions[0]).toEqual({ kind: "quantity", slot: "Breakfast" });
    expect(review.questions[3]).toEqual({ kind: "supplement" });
  });

  it("asks whether repeated meal names are duplicates", () => {
    const review = reviewRoutine("Breakfast: oats\nLunch: oats");
    expect(review.questions).toContainEqual({ kind: "duplicate" });
  });

  it.each([ja.meals.routineExample, ar.meals.routineExample])("reads the localized example without replacing the source text", (source) => {
    const review = reviewRoutine(source);
    expect(review.sourceText).toBe(source);
    expect(review.meals.map((meal) => meal.slot)).toEqual(["Breakfast", "Lunch", "Snack"]);
    expect(review.supplements).toHaveLength(1);
  });
});
