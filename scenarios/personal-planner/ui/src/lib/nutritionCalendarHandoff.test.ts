import { describe, expect, it } from "vitest";
import { parseNutritionCalendarHandoff } from "./nutritionCalendarHandoff";

function paramsFor(kind: string): URLSearchParams {
  const params = new URLSearchParams({
    nutrition_event_kind: kind,
    nutrition_title: `Synthetic ${kind}`,
    nutrition_notes: "Owner review required",
    nutrition_start_at: "2026-11-01T01:30:00-04:00",
    nutrition_end_at: "2026-11-01T01:50:00-04:00",
    nutrition_timezone: "America/New_York",
    nutrition_workspace_id: "home",
    nutrition_source_event_id: `${kind}:2026-11-01:dinner`,
    nutrition_plan_revision: "12",
  });
  if (["meal", "prep", "cook"].includes(kind)) {
    params.set("nutrition_recipe_id", "tofu");
    params.set("nutrition_recipe_revision", "4");
  }
  return params;
}

describe("parseNutritionCalendarHandoff", () => {
  it.each(["meal", "prep", "cook", "shopping", "fast"] as const)("preserves typed %s source identity", (kind) => {
    const { handoff, error } = parseNutritionCalendarHandoff(paramsFor(kind));
    expect(error).toBe("");
    expect(handoff).toMatchObject({
      eventKind: kind,
      localDate: "2026-11-01",
      timezone: "America/New_York",
      origin: {
        contract_version: 1,
        workspace_id: "home",
        source_event_id: `${kind}:2026-11-01:dinner`,
        event_kind: kind,
        plan_revision: "12",
      },
    });
    if (["meal", "prep", "cook"].includes(kind)) {
      expect(handoff?.origin).toMatchObject({ recipe_id: "tofu", recipe_revision: "4" });
    } else {
      expect(handoff?.origin).not.toHaveProperty("recipe_id");
      expect(handoff?.origin).not.toHaveProperty("recipe_revision");
    }
  });

  it("rejects unsupported kinds, unordered intervals, and recipe identity on fasting events", () => {
    const unsupported = parseNutritionCalendarHandoff(paramsFor("personal"));
    expect(unsupported.handoff).toBeNull();
    expect(unsupported.error).toContain("unsupported event kind");

    const unordered = paramsFor("meal");
    unordered.set("nutrition_end_at", "2026-11-01T01:20:00-04:00");
    expect(parseNutritionCalendarHandoff(unordered).error).toContain("ordered timed interval");

    const fastWithRecipe = paramsFor("fast");
    fastWithRecipe.set("nutrition_recipe_id", "tofu");
    fastWithRecipe.set("nutrition_recipe_revision", "4");
    expect(parseNutritionCalendarHandoff(fastWithRecipe).error).toContain("shopping and fasting events cannot include a recipe");
  });
});
