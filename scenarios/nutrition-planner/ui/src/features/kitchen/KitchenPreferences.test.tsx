import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ProfileSchema, TemporaryPrioritiesSchema, type Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { beforeEach, expect, it, vi } from "vitest";
import { useState } from "react";

import type { TemporaryPriorityInput } from "../../api/profile";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { localDateString } from "../../lib/dates";
import type { PriorityMeal } from "../../lib/priorityScope";
import { KitchenPreferences } from "./KitchenPreferences";

const { applyProfile, getProfile, getPlan, getRecipeRevision, evaluateFoodRules, setTemporaryPriorities } = vi.hoisted(() => ({
  applyProfile: vi.fn(), getProfile: vi.fn(), getPlan: vi.fn(), getRecipeRevision: vi.fn(), evaluateFoodRules: vi.fn(), setTemporaryPriorities: vi.fn(),
}));
vi.mock("../../api/profile", () => ({ applyProfile, getProfile, setTemporaryPriorities }));
vi.mock("../../api/planning", () => ({ getPlan }));
vi.mock("../../api/recipes", () => ({ getRecipeRevision }));
vi.mock("../../api/eligibility", () => ({ evaluateFoodRules }));

const copy = strings.kitchenPreferences;
const base = create(ProfileSchema, {
  workspaceId: "w1", revision: 7n, preset: "vegan", activeRules: ["milk"], allergies: ["peanut"],
  excludedGroups: ["meat"], appliances: ["stove"], cookware: ["saucepan"], tools: ["spatula"],
  costWeight: .34, effortWeight: .33, varietyWeight: .33,
});
const tofu = create(RecipeSchema, { id: "tofu", name: "Tofu bowl", revision: 2n, groups: ["soy"] });

function PreferencesFixture({ initial = base, meal }: { initial?: Profile; meal?: PriorityMeal }) {
  const [profile, setProfile] = useState<Profile>(initial);
  return <KitchenPreferences profile={profile} recipes={[tofu]} meal={meal} onSaved={setProfile} />;
}

beforeEach(() => {
  vi.resetAllMocks();
  applyProfile.mockImplementation((delta) => Promise.resolve({ profile: { ...base, ...delta, revision: 8n } }));
  setTemporaryPriorities.mockImplementation(({ temporaryPriorities, expectedRevision }: { temporaryPriorities?: TemporaryPriorityInput; expectedRevision: bigint }) => Promise.resolve(create(ProfileSchema, {
    ...base, temporaryPriorities: temporaryPriorities && create(TemporaryPrioritiesSchema, temporaryPriorities), revision: expectedRevision + 1n,
  })));
});

function daysFromNow(amount: number): string {
  const date = new Date();
  date.setDate(date.getDate() + amount);
  return localDateString(date);
}

it("saves an inclusive temporary range and offers draft review for affected flexible meals", async () => {
  await i18n.changeLanguage("en");
  const t = i18n.getFixedT("en");
  const user = userEvent.setup();
  const fromDate = daysFromNow(1);
  const throughDate = daysFromNow(4);
  getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [
    { date: fromDate, slotName: "dinner", locked: true },
    { date: throughDate, slotName: "lunch", mode: "flexible" },
  ] } });
  renderWithProviders(<PreferencesFixture />);

  await user.click(screen.getByRole("radio", { name: t(copy.throughScope) }));
  fireEvent.change(screen.getByLabelText(t(copy.startsOn)), { target: { value: fromDate } });
  fireEvent.change(screen.getByLabelText(t(copy.throughDate)), { target: { value: throughDate } });
  expect(screen.getByText(/Ends after .* in your local time/)).toBeVisible();
  await user.click(screen.getByRole("button", { name: t(copy.easyMode) }));
  fireEvent.change(screen.getByRole("slider", { name: t(copy.lowCost) }), { target: { value: "30" } });
  await user.click(screen.getByRole("button", { name: /^Use through/ }));

  const review = await screen.findByRole("link", { name: t(copy.reviewAffectedDraft) });
  expect(review.getAttribute("href")).toContain(`&date=${throughDate}&range=day`);
  expect(setTemporaryPriorities).toHaveBeenCalledTimes(1);
  expect(setTemporaryPriorities).toHaveBeenCalledWith({
    workspaceId: "w1", expectedRevision: 7n,
    temporaryPriorities: { fromDate, throughDate, slotName: "", effortWeight: 1, costWeight: .3, varietyWeight: .4, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone },
  });
  expect(getPlan).toHaveBeenCalledTimes(1);
  expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate, toDate: throughDate }, { fresh: true });
  expect(applyProfile).not.toHaveBeenCalled();
  expect(screen.getByText(t(copy.customBalance))).toBeVisible();
  expect(screen.getByRole("button", { name: t(copy.easyMode) })).toHaveAttribute("aria-pressed", "false");
  expect(screen.getByRole("region", { name: t(copy.foodRules) })).toHaveTextContent("peanut");
  await user.click(screen.getByRole("radio", { name: t(copy.defaultScope) }));
  expect(screen.getByRole("slider", { name: t(copy.savingTime) })).toHaveValue("33");
});

it("saves the exact meal slot, suppresses unrelated review, and clears by revision", async () => {
  const user = userEvent.setup();
  const date = daysFromNow(0);
  getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date, slotName: "lunch", mode: "flexible" }] } });
  renderWithProviders(<PreferencesFixture meal={{ date, slotName: "family dinner" }} />);
  expect(screen.getByRole("radio", { name: copy.mealScope })).toBeChecked();
  expect(screen.getByText(copy.expiresAfterMeal)).toBeVisible();

  await user.click(screen.getByRole("button", { name: copy.moreVariety }));
  await user.click(screen.getByRole("button", { name: copy.useForMeal }));
  const clear = await screen.findByRole("button", { name: copy.clearTemporary });
  expect(setTemporaryPriorities).toHaveBeenLastCalledWith(expect.objectContaining({
    temporaryPriorities: { fromDate: date, throughDate: date, slotName: "family dinner", effortWeight: .45, costWeight: .35, varietyWeight: 1, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone },
  }));
  expect(screen.queryByRole("link", { name: copy.reviewAffectedDraft })).not.toBeInTheDocument();

  await user.click(clear);
  expect(await screen.findByText(copy.temporaryCleared)).toBeVisible();
  expect(setTemporaryPriorities).toHaveBeenLastCalledWith({ workspaceId: "w1", expectedRevision: 8n, temporaryPriorities: undefined });
  expect(screen.queryByRole("button", { name: copy.clearTemporary })).not.toBeInTheDocument();
  expect(applyProfile).not.toHaveBeenCalled();
});

it("shows that a stored single-day priority ended and opens on the normal defaults", () => {
  const fromDate = daysFromNow(-1);
  const initial = create(ProfileSchema, { ...base, temporaryPriorities: create(TemporaryPrioritiesSchema, {
    fromDate, slotName: "lunch", effortWeight: 1,
  }) });
  renderWithProviders(<PreferencesFixture initial={initial} />);
  expect(screen.getByText(copy.temporaryEnded)).toBeVisible();
  expect(screen.getByRole("radio", { name: copy.defaultScope })).toBeChecked();
  expect(screen.queryByRole("radio", { name: copy.mealScope })).not.toBeInTheDocument();
  expect(screen.getByRole("slider", { name: copy.savingTime })).toHaveValue("33");
});

it("saves a preferred baseline with the exact reviewed profile revision and full food rules", async () => {
  const user = userEvent.setup();
  renderWithProviders(<PreferencesFixture />);
  expect(screen.getByRole("button", { name: copy.balanced })).toHaveAttribute("aria-pressed", "true");
  await user.click(screen.getByRole("button", { name: copy.easyMode }));
  expect(screen.getByRole("slider", { name: copy.savingTime })).toHaveValue("100");
  expect(applyProfile).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: copy.savePriorities }));
  expect(await screen.findByRole("status")).toHaveTextContent(copy.prioritiesSaved);
  expect(applyProfile.mock.calls).toEqual([[{
    workspaceId: "w1", expectedRevision: 7n, preset: "vegan", allergies: ["peanut"], excludedGroups: ["meat"],
    appliances: ["stove"], cookware: ["saucepan"], tools: ["spatula"],
    costWeight: .25, effortWeight: 1, varietyWeight: .4,
  }]]);
  expect(screen.getByRole("button", { name: copy.savePriorities })).toBeDisabled();
});

it("checks the saved recipe revision, distinguishes unknown evidence, and saves a rule only after review", async () => {
  const user = userEvent.setup();
  const date = "2026-12-02";
  const plan = {
    occurrences: [
      { date, recipeId: "tofu", recipeRevision: 1, recipeName: "Original tofu bowl", slotName: "lunch" },
      { date, recipeId: "tofu", recipeRevision: 1, recipeName: "Original tofu bowl", slotName: "dinner" },
      { date, recipeId: "tofu", recipeRevision: 2, recipeName: "Tofu bowl", slotName: "snack" },
      { date, recipeId: "", slotName: "breakfast" },
    ],
  };
  const original = create(RecipeSchema, { id: "tofu", name: "Original tofu bowl", revision: 1n });
  getPlan.mockResolvedValue({ hasPlan: true, draft: plan });
  getRecipeRevision.mockResolvedValue(original);
  evaluateFoodRules.mockImplementation((_workspaceId, _rules, recipe) => Promise.resolve(
    recipe.revision === 1n ? [{ code: "allergen_present", rule: "soy" }] : [{ code: "allergen_evidence_unknown", rule: "soy" }]
  ));
  renderWithProviders(<PreferencesFixture />);
  await user.selectOptions(screen.getByRole("combobox", { name: copy.addRule }), "allergy:soy");
  expect(screen.queryByRole("button", { name: copy.saveRule })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: copy.reviewMeals }));
  const results = within(await screen.findByRole("list", { name: copy.ruleFindings }));
  expect(results.getAllByRole("link")).toHaveLength(3);
  expect(results.getByText(copy.ruleUnknown)).toBeVisible();
  expect(results.getAllByText(copy.ruleConflict)).toHaveLength(2);
  expect(results.getAllByRole("link")[0]).toHaveAttribute("href", "/week?start=2026-11-30&date=2026-12-02&range=day#week-meal-2026-12-02-lunch");
  expect(getRecipeRevision.mock.calls).toEqual([["w1", "tofu", 1n]]);
  expect(evaluateFoodRules).toHaveBeenCalledTimes(2);
  expect(evaluateFoodRules).toHaveBeenCalledWith("w1", { allergies: ["peanut", "soy"], activeRules: ["milk"], excludedGroups: ["meat"] }, original, 7n);
  expect(applyProfile).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: copy.saveRule }));
  expect(await screen.findByRole("status")).toHaveTextContent(copy.ruleSaved);
  expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: 7n, allergies: ["peanut", "soy"], effortWeight: .33 }));
  const rules = screen.getByRole("region", { name: copy.foodRules });
  expect(rules).toHaveTextContent(`${i18n.t(strings.kitchenFood.peanut)}, ${i18n.t(strings.kitchenFood.soy)}`);
});

it("halts a stale edit until the new profile is loaded", async () => {
  const user = userEvent.setup();
  applyProfile.mockRejectedValueOnce(new ConnectError("changed", Code.Aborted));
  getProfile.mockResolvedValue(create(ProfileSchema, { ...base, revision: 8n, allergies: ["peanut", "sesame"] }));
  renderWithProviders(<PreferencesFixture />);
  await user.click(screen.getByRole("button", { name: copy.easyMode }));
  await user.click(screen.getByRole("button", { name: copy.savePriorities }));

  expect(await screen.findByRole("alert")).toHaveTextContent(copy.profileChanged);
  expect(screen.getByRole("combobox", { name: copy.addRule })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: copy.reload }));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.getByRole("region", { name: copy.foodRules })).toHaveTextContent(`${i18n.t(strings.kitchenFood.peanut)}, ${i18n.t(strings.kitchenFood.sesame)}`);
  await user.click(screen.getByRole("button", { name: copy.easyMode }));
  await user.click(screen.getByRole("button", { name: copy.savePriorities }));
  expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 8n, allergies: ["peanut", "sesame"] }));
});

it("[REQ:KIT-008] requires an explicit neutral save or lets the user restore the balanced edit", async () => {
  const user = userEvent.setup();
  renderWithProviders(<PreferencesFixture />);
  for (const label of [copy.lowCost, copy.savingTime, copy.variety]) {
    fireEvent.change(screen.getByRole("slider", { name: label }), { target: { value: "0" } });
  }
  expect(screen.getByRole("status")).toHaveTextContent(i18n.t(copy.neutralRanking));
  expect(screen.getByRole("button", { name: copy.useNeutralRanking })).toBeEnabled();
  await user.click(screen.getByRole("button", { name: copy.restoreBalanced }));
  expect(screen.getByRole("slider", { name: copy.lowCost })).toHaveValue("34");
  expect(applyProfile).not.toHaveBeenCalled();
  for (const label of [copy.lowCost, copy.savingTime, copy.variety]) {
    fireEvent.change(screen.getByRole("slider", { name: label }), { target: { value: "0" } });
  }
  await user.click(screen.getByRole("button", { name: copy.useNeutralRanking }));
  expect(applyProfile).toHaveBeenCalledOnce();
  expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ costWeight: 0, effortWeight: 0, varietyWeight: 0, useNeutralRanking: true }));
  expect(screen.getByRole("button", { name: copy.useNeutralRanking })).toBeDisabled();
});

it("[REQ:KIT-008] keeps a proposed group rule pending if the plan check fails or is canceled", async () => {
  const user = userEvent.setup();
  getPlan.mockRejectedValueOnce(new Error("unavailable")).mockResolvedValueOnce({ hasPlan: false, draft: { occurrences: [] } });
  renderWithProviders(<PreferencesFixture />);
  await user.selectOptions(screen.getByRole("combobox", { name: copy.addRule }), "group:soy");
  await user.click(screen.getByRole("button", { name: copy.reviewMeals }));
  expect(await screen.findByRole("alert")).toHaveTextContent(copy.reviewError);
  expect(screen.queryByRole("button", { name: copy.saveRule })).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: copy.retryReview }));
  expect(await screen.findByText(copy.noPlannedMeals)).toBeVisible();
  await user.click(screen.getByRole("button", { name: copy.keepCurrentRules }));
  expect(screen.getByRole("combobox", { name: copy.addRule })).toHaveValue("");
  expect(screen.queryByRole("button", { name: copy.saveRule })).not.toBeInTheDocument();
  expect(applyProfile).not.toHaveBeenCalled();
});

it("saves two household servings under the current profile revision", async () => {
  const user = userEvent.setup();
  renderWithProviders(<PreferencesFixture />);
  const section = screen.getByRole("region", { name: i18n.t(copy.householdHeading) });
  const input = within(section).getByRole("spinbutton", { name: i18n.t(copy.householdServings) });
  const save = within(section).getByRole("button", { name: i18n.t(copy.saveHouseholdServings) });
  expect(input).toHaveValue(1);
  expect(save).toBeDisabled();
  fireEvent.change(input, { target: { value: "1.5" } });
  expect(save).toBeDisabled();
  fireEvent.change(input, { target: { value: "2" } });
  await user.click(save);
  expect(await screen.findByText(i18n.t(copy.householdServingsSaved))).toBeVisible();
  expect(applyProfile).toHaveBeenCalledTimes(1);
  expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedRevision: 7n, householdServings: 2 }));
  expect(getPlan).not.toHaveBeenCalled();
  expect(input).toHaveValue(2);
});
