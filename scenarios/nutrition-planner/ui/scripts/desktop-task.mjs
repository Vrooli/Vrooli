// A Playwright journey for an isolated, empty OS account. Mutations happen
// through the real UI. The app's own API independently checks saved state.
// Keep the returned state in memory across fresh windows and API processes.
import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";

const planning = "planning.PlanningService/";
const button = (page, name) => page.getByRole("button", { name, exact: true });
const syntheticProfile = { ageYears: 46, sex: "female", heightCm: 163, weightKg: 64, activityLevel: "low_active" };

async function read(page, method, input = {}) {
  return page.evaluate(async ({ method, input }) => {
    const response = await fetch("/vrooli.nutrition_planner.v1." + method, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
      body: JSON.stringify(input),
    });
    if (!response.ok) throw new Error(method + " returned " + response.status);
    return response.json();
  }, { method, input });
}

async function planWeek(page, profile) {
  const age = page.getByRole("spinbutton", { name: "Age (years)" });
  if (profile === "synthetic") {
    await age.fill(String(syntheticProfile.ageYears));
    await page.getByRole("combobox", { name: "Sex used for the energy estimate", exact: true }).selectOption(syntheticProfile.sex);
    await page.getByRole("spinbutton", { name: "Weight (kg)" }).fill(String(syntheticProfile.weightKg));
    await page.getByRole("combobox", { name: "Typical activity level", exact: true }).selectOption(syntheticProfile.activityLevel);
  }
  // Earlier isolated packages prefill these fields. Keep those replays
  // reproducible while requiring truly blank inputs in the blank case.
  if (profile === "synthetic" || (!profile && await age.inputValue())) {
    await page.getByRole("spinbutton", { name: "Height (cm)" }).fill(profile ? String(syntheticProfile.heightCm) : "173");
  } else {
    assert.equal(await age.inputValue(), "");
  }
  await button(page, "Continue to your kitchen").click();
  await button(page, "Continue to your rhythm").click();
  for (const name of ["Breakfast", "Lunch"]) {
    await page.getByRole("checkbox", { name, exact: true }).uncheck();
  }
  await page.getByRole("checkbox", { name: "Dinner", exact: true }).check();
  await button(page, "Review your choices").click();
  await button(page, "Apply profile").click();
  await page.waitForURL((url) => url.pathname === "/week", { timeout: 20000 });
}

async function addGrocery(page, label) {
  await button(page, "Add item").click();
  for (const [name, value] of [["Item name", label], ["Quantity", "2"], ["Unit", "bottle"]]) {
    await page.getByRole("textbox", { name, exact: true }).fill(value);
  }
  await page.getByRole("combobox", { name: "Aisle", exact: true }).selectOption("household");
  await button(page, "Save item").click();
}

async function checkProfile(page, workspaceId, choice) {
  const { profile } = await read(page, "profile.ProfileService/GetProfile", { workspaceId });
  const { targets = [] } = await read(page, "nutrition.NutritionService/ListTargets", { workspaceId });
  const saved = JSON.parse(profile.draftJson);
  assert.equal(saved.setupCompleted, true);
  assert.deepEqual(saved.mealSlots, ["dinner"]);
  if (choice === "synthetic") {
    assert.deepEqual(saved.personalNutritionProfile, syntheticProfile);
    assert.equal(targets.length, 30);
    assert.equal(new Set(targets.map((t) => t.nutrientId)).size, 30);
    assert.ok(targets.every((t) => t.active && t.provenance && t.scope === "planned_day" && t.period === "local_day"));
  } else {
    assert.equal(saved.personalNutritionProfile, undefined);
    assert.equal(targets.length, 0);
  }
  return createHash("sha256").update(JSON.stringify([profile.revision, profile.draftJson, targets])).digest("hex");
}

export async function desktopTask(page, previous, { profile } = {}) {
  const marker = previous?.marker ?? randomBytes(6).toString("hex");
  const label = "Dish soap " + marker;
  if (!previous) await planWeek(page, profile);
  const { workspaces } = await read(page, "workspace.WorkspaceService/ListWorkspaces");
  assert.equal(workspaces.length, 1, "expected a private workspace");
  const dates = previous?.dates ?? await page.evaluate(() => {
    const day = new Date();
    day.setMinutes(day.getMinutes() - day.getTimezoneOffset());
    const fromDate = day.toISOString().slice(0, 10);
    day.setUTCDate(day.getUTCDate() + 6);
    return { fromDate, toDate: day.toISOString().slice(0, 10) };
  });
  const range = { workspaceId: workspaces[0].id, ...dates };
  const plan = await read(page, planning + "GetPlan", range);
  assert.ok(plan.hasPlan && Number(plan.currentRevision) > 0, "uncommitted plan");
  const { occurrences } = JSON.parse(plan.draftJson);
  assert.equal(occurrences.length, 7, "incomplete week");
  assert.equal(new Set(occurrences.map(({ date }) => date)).size, 7, "duplicate day");
  const recipes = new Set();
  for (const meal of occurrences) {
    assert.equal(meal.slotName, "dinner");
    assert.ok(meal.recipeId && meal.recipeName && Number(meal.recipeRevision) > 0, "missing pinned dinner");
    recipes.add(meal.recipeId);
  }
  if (previous && new URL(page.url()).pathname === "/groceries") {
    await page.getByRole("link", { name: "Today", exact: true }).click();
  }
  await page.getByText(occurrences[0].recipeName, { exact: true }).filter({ visible: true }).first().waitFor();
  await page.getByRole("link", { name: "Groceries", exact: true }).click();
  if (!previous) await addGrocery(page, label);
  await page.getByRole("heading", { name: label, exact: true }).waitFor();
  const { lines } = await read(page, planning + "GetShoppingPreview", { ...range, expectedRevision: plan.currentRevision });
  const manual = lines.filter((row) => row.manual);
  assert.equal(manual.length, 1);
  assert.ok(manual[0].key.startsWith("manual:") && manual[0].label === label && manual[0].aisle === "household");
  const derived = lines.filter((row) => row.sourceRecipeIds?.some((id) => recipes.has(id)));
  assert.ok(derived.length > 0, "saved meals have no ingredients");
  await page.getByRole("heading", { name: derived[0].label, exact: true }).first().waitFor();
  const state = [plan.currentRevision, plan.draftJson, lines];
  if (profile) state.push(await checkProfile(page, range.workspaceId, profile));
  const digest = createHash("sha256").update(JSON.stringify(state)).digest("hex");
  if (previous) assert.equal(digest, previous.digest, "plan revision, meals or grocery list changed");
  return { marker, dates, digest, dinners: occurrences.length, derived: derived.length, manual: manual.length };
}
