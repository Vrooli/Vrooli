import { afterEach, expect, it, vi } from "vitest";

import { getMealPreferences, mealFromSwapChanges, newMealPreferenceEventKey, recordMealPreference, updateMealPreferences } from "./preferences";

afterEach(() => vi.unstubAllGlobals());

it("records a swap reason and round-trips workspace preference settings over Connect", async () => {
  const workspaceId = "demo";
  const eventKey = newMealPreferenceEventKey();
  const feedback: Parameters<typeof recordMealPreference>[0] = { workspaceId, eventKey, source: "swap", signal: "bored", recipeId: "chickpea-bowl", mealDate: "2026-11-30", slotName: "dinner" };
  const meal = { recipeId: "chickpea-bowl", recipeName: "Chickpea bowl", learnedSignal: "bored", cooldownUntil: "2026-12-03" };
  const request = vi.fn<typeof fetch>()
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ cooldownDays: 14, meals: [meal] }))
    .mockResolvedValueOnce(Response.json({ cooldownDays: 7 }))
    .mockResolvedValueOnce(Response.json({ cooldownDays: 7, quickActiveMinutes: 25 }))
    .mockResolvedValueOnce(Response.json({ cooldownDays: 7 }));
  vi.stubGlobal("fetch", request);
  expect(eventKey).toMatch(/^[a-f0-9]{32}$/);

  await recordMealPreference(feedback);
  await expect(getMealPreferences(workspaceId)).resolves.toMatchObject({ cooldownDays: 14, meals: [{ ...meal, excluded: false }] });
  await expect(updateMealPreferences(workspaceId, { cooldownDays: 7 })).resolves.toMatchObject({ cooldownDays: 7 });
  await expect(updateMealPreferences(workspaceId, { quickActiveMinutes: 25 })).resolves.toMatchObject({ quickActiveMinutes: 25 });
  await expect(updateMealPreferences(workspaceId, { resetLearned: true })).resolves.toMatchObject({ cooldownDays: 7, meals: [] });
  const calls = await Promise.all(request.mock.calls.map(async ([url, init]) => [
    url, init?.method, await new Response(init?.body).json(),
  ]));
  expect(calls).toEqual([
    [expect.stringMatching(/\/vrooli\.nutrition_planner\.v1\.planning\.PlanningService\/RecordMealPreference$/), "POST", feedback],
    [expect.stringContaining(".PlanningService/GetMealPreferences"), "POST", { workspaceId }],
    [expect.stringContaining(".PlanningService/UpdateMealPreferences"), "POST", { workspaceId, cooldownDays: 7 }],
    [expect.stringContaining(".PlanningService/UpdateMealPreferences"), "POST", { workspaceId, quickActiveMinutes: 25 }],
    [expect.stringContaining(".PlanningService/UpdateMealPreferences"), "POST", { workspaceId, resetLearned: true }],
  ]);
});

it("attributes feedback to the requested slot's previous meal from the applied swap", () => {
  const date = "2026-11-30";
  const slotName = "dinner";
  const fallback = { recipeId: "fallback", recipeName: "Fallback", date, slotName };
  const changes = [
    { date, slotName: "lunch", beforeId: "soup", beforeName: "Soup", afterName: "Salad" },
    { date, slotName, beforeId: "pasta", beforeName: "Pasta", afterName: "Stew" },
  ];
  expect(mealFromSwapChanges(changes, date, slotName, fallback)).toEqual({ recipeId: "pasta", recipeName: "Pasta", date, slotName });
  expect(mealFromSwapChanges([{ date, slotName, beforeName: "", afterName: "Stew" }], date, slotName, fallback)).toEqual(fallback);
  expect(mealFromSwapChanges(changes, "2026-12-01", slotName)).toBeUndefined();
});
