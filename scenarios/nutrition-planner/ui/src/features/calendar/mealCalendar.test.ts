import { describe, expect, it } from "vitest";
import { mealCalendarTargetFromConfig, nutritionEventURL } from "./mealCalendar";
import { shoppingCalendarURL } from "../../lib/shoppingCalendarLink";
import { requireValue } from "../../test-utils";

describe("meal calendar links", () => {
  it("accepts only a string calendar destination from runtime configuration", () => {
    expect(mealCalendarTargetFromConfig({ url: "https://planner.example.test" })).toBe("https://planner.example.test");
    expect(mealCalendarTargetFromConfig({ url: 12 })).toBe("");
    expect(mealCalendarTargetFromConfig({})).toBe("");
    expect(mealCalendarTargetFromConfig(null)).toBe("");
    expect(mealCalendarTargetFromConfig(["https://planner.example.test"])).toBe("");
  });

  it("rejects unsafe planner destinations", () => {
    const event = {
      workspaceId: "home", sourceEventId: "meal:2026-11-01:dinner", planRevision: 1n, eventKind: "meal" as const, title: "Dinner",
      startAt: "2026-11-01T18:00:00Z", endAt: "2026-11-01T18:30:00Z", timezone: "UTC",
    };
    expect(nutritionEventURL("javascript:alert(1)", event)).toBeUndefined();
    expect(nutritionEventURL("https://user:pass@planner.example.test", event)).toBeUndefined();
  });

  it.each([
    { kind: "meal", recipe: true },
    { kind: "prep", recipe: true },
    { kind: "cook", recipe: true },
    { kind: "shopping", recipe: false },
    { kind: "fast", recipe: false },
  ] as const)("builds the typed $kind provenance URL", ({ kind, recipe }) => {
    const href = nutritionEventURL("https://planner.example.test", {
      workspaceId: "home", sourceEventId: `${kind}:2026-11-01:dinner`, planRevision: 12n,
      eventKind: kind, title: `Synthetic ${kind}`, notes: "Owner review required",
      startAt: "2026-11-01T01:30:00-04:00", endAt: "2026-11-01T01:50:00-04:00",
      timezone: "America/New_York", ...(recipe ? { recipeId: "tofu", recipeRevision: 4 } : {}),
    });
    const params = new URL(requireValue(href, "typed Nutrition event URL")).searchParams;
    expect(params.get("nutrition_event_kind")).toBe(kind);
    expect(params.get("nutrition_workspace_id")).toBe("home");
    expect(params.get("nutrition_source_event_id")).toBe(`${kind}:2026-11-01:dinner`);
    expect(params.get("nutrition_plan_revision")).toBe("12");
    expect(params.has("nutrition_recipe_id")).toBe(recipe);
    expect(params.has("nutrition_recipe_revision")).toBe(recipe);
  });

  it("builds a shopping proposal with the selected plan revision and local time zone", () => {
    const href = shoppingCalendarURL("https://planner.example.test", {
      workspaceId: "home", planRevision: 12n, title: "Shop for the week", now: new Date(2026, 10, 1, 8),
    });
    const params = new URL(requireValue(href, "shopping proposal URL")).searchParams;
    expect(params.get("nutrition_event_kind")).toBe("shopping");
    expect(params.get("nutrition_source_event_id")).toBe("home:shopping:current:r12");
    expect(params.get("nutrition_plan_revision")).toBe("12");
    expect(params.get("nutrition_timezone")).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
    expect(params.has("nutrition_recipe_id")).toBe(false);
  });
});
