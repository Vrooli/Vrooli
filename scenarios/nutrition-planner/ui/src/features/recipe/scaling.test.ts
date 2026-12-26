import { describe, expect, it } from "vitest";
import type { PlanOccurrence } from "../../api/planning";
import { exceedsYield, plannedPortions, scaleAmount } from "./scaling";

function meal(overrides: Partial<PlanOccurrence> = {}): PlanOccurrence {
  return { date: "2026-12-01", recipeId: "recipe", recipeName: "Meal", reason: "Saved", locked: false, ...overrides };
}

describe("recipe portion scaling", () => {
  it("uses a planned household amount before the personal amount", () => {
    expect(plannedPortions()).toBeUndefined();
    expect(plannedPortions(meal({ quantity: "1", householdQuantity: "3" }))).toBe("3");
    expect(plannedPortions(meal({ quantity: "1", householdQuantity: "" }))).toBe("1");
  });

  it("keeps invalid and zero-yield amounts unsimplified and rounds recurring fractions safely", () => {
    expect(scaleAmount("1", "0", "2")).toBeUndefined();
    expect(scaleAmount("1/2", "2", "4")).toBeUndefined();
    expect(scaleAmount("1", "3", "1")).toBe("0.333333");
    expect(exceedsYield("2", "1.5")).toBe(true);
  });
});
