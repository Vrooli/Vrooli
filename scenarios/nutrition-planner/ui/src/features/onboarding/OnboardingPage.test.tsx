import { beforeEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { strings } from "../../consts/strings";
import { renderWithProviders, requireInstanceOf } from "../../test-utils";
import { i18n, setLocale } from "../../i18n";
import { OnboardingPage } from "./OnboardingPage";
import { equipmentCatalog } from "../kitchen/equipmentCatalog";

const getProfile = vi.hoisted(() => vi.fn());
const saveProfileDraft = vi.hoisted(() => vi.fn());
const applyProfile = vi.hoisted(() => vi.fn());
const previewProfile = vi.hoisted(() => vi.fn());
vi.mock("../../api/profile", () => ({ getProfile, saveProfileDraft, previewProfile, applyProfile }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

const ensureReferenceTargets = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
const buildFirstWeek = vi.hoisted(() => vi.fn().mockResolvedValue({ created: false, reason: "incomplete" }));
vi.mock("./referenceTargets", () => ({ ensureReferenceTargets }));
vi.mock("./firstWeek", () => ({ buildFirstWeek }));

const copy = strings.setupWizard;
const impactCopy = strings.setupPlanImpact;
Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: vi.fn() });

function completedDraft(setupDraft: Record<string, unknown>) {
  return create(ProfileSchema, {
    revision: 7n,
    preset: "everything",
    appliances: ["stove"],
    householdServings: 1,
    draftJson: JSON.stringify({
      step: 3, setupCompleted: true, setupDraft: { step: 3, ...setupDraft },
    }),
  });
}
const counts = { matchingMeals: 2n, needsReviewMeals: 1n, excludedMeals: 3n };

async function begin(user = userEvent.setup()) {
  renderWithProviders(<OnboardingPage />);
  const first = await screen.findByRole("button", { name: copy.nextKitchen });
  await waitFor(() => expect(first).toBeEnabled());
  return user;
}

async function reachRhythm(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: copy.nextKitchen }));
  await user.click(await screen.findByRole("button", { name: copy.nextRhythm }));
}

describe("OnboardingPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    let revision = 0n;
    getProfile.mockResolvedValue(undefined);
    saveProfileDraft.mockImplementation((_workspace, draftJson: string) =>
      Promise.resolve(create(ProfileSchema, { revision: ++revision, draftJson })),
    );
    previewProfile.mockResolvedValue(counts);
    applyProfile.mockImplementation(() => Promise.resolve({
      profile: create(ProfileSchema, { revision: ++revision }), ...counts,
    }));
  });

  it("keeps food and kitchen draft choices separate from active settings while navigating", async () => {
    const user = await begin();
    expect(screen.getByLabelText(copy.diets.vegan)).toBeChecked();
    await user.type(screen.getByLabelText(copy.allergyQuestion), "soy");
    const exclusions = screen.getByRole("group", { name: copy.excludedFoodGroups });
    await user.click(within(exclusions).getByRole("checkbox", { name: strings.kitchenFood.fish }));
    await user.click(screen.getByRole("button", { name: copy.nextKitchen }));
    expect(await screen.findByRole("heading", { name: copy.kitchen })).toBeInTheDocument();
    expect(saveProfileDraft).toHaveBeenLastCalledWith("w1", JSON.stringify({
      setupDraft: {
        preset: "vegan", allergies: "soy", excludedGroups: ["fish"], appliances: equipmentCatalog.appliances.map(({ id }) => id), cookware: [], mealSlots: ["breakfast", "lunch", "dinner"],
        householdServings: "1", cost: .34, effort: .33, variety: .33,
        ageYears: "", energySex: "", heightCm: "", weightKg: "", activityLevel: "", step: 1,
      },
    }), 0n);
    await user.click(screen.getByRole("button", { name: copy.back }));
    expect(await screen.findByLabelText(copy.diets.vegan)).toBeChecked();
    expect(screen.getByLabelText(copy.allergyQuestion)).toHaveValue("soy");
    expect(screen.getByRole("checkbox", { name: strings.kitchenFood.fish })).toBeChecked();
    expect(saveProfileDraft).toHaveBeenLastCalledWith("w1", expect.stringContaining('"step":0'), 1n);
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("toggles the cooktop from the equipment choices", async () => {
    const user = await begin();
    await user.click(screen.getByRole("button", { name: copy.nextKitchen }));
    const cooktop = await screen.findByRole("checkbox", { name: strings.kitchen.cooktop });
    expect(cooktop).toBeChecked();
    await user.click(cooktop);
    expect(cooktop).not.toBeChecked();
    await user.click(cooktop);
    expect(cooktop).toBeChecked();
  });

  it("saves unfinished food choices before leaving through Explore first", async () => {
    const user = await begin();
    await user.type(screen.getByLabelText(copy.allergyQuestion), "soy");
    await user.click(screen.getByRole("link", { name: copy.exploreFirst }));
    expect(saveProfileDraft).toHaveBeenCalledWith("w1", expect.stringContaining('"allergies":"soy"'), 0n);
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("reviews actual counts and activates new slots and household servings in one apply", async () => {
    const user = await begin();
    await user.type(screen.getByLabelText(copy.allergyQuestion), "soy");
    await user.click(screen.getByRole("checkbox", { name: strings.kitchenFood.fish }));
    await reachRhythm(user);
    await user.click(screen.getByLabelText(copy.mealLabels.dinner));
    const servings = screen.getByLabelText(strings.kitchenPreferences.householdServings);
    await user.clear(servings);
    await user.type(servings, "2");
    await user.click(screen.getByRole("button", { name: copy.reviewChoices }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(`${strings.setupReady.fits}:2`));
    expect(previewProfile).toHaveBeenCalledWith(expect.objectContaining({
      expectedRevision: 3n, appliances: equipmentCatalog.appliances.map(({ id }) => id), householdServings: 2, allergies: ["soy"], excludedGroups: ["fish"],
    }));
    const draftJSON = requireInstanceOf(saveProfileDraft.mock.lastCall?.[1], (value): value is string => typeof value === "string", "saved profile draft JSON");
    expect(draftJSON).toContain('"setupDraft"');
    expect(Object.prototype.hasOwnProperty.call(JSON.parse(draftJSON), "mealSlots")).toBe(false);
    expect(applyProfile).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: copy.apply }));
    await screen.findByRole("heading", { name: strings.setupReady.title });
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", expectedRevision: 3n, completeSetup: true, householdServings: 2, allergies: ["soy"], excludedGroups: ["fish"],
      setupDraftJson: JSON.stringify({
        step: 3, mealSlots: ["breakfast", "lunch"],
      }),
    }));
    expect(saveProfileDraft).toHaveBeenCalledTimes(3);
    expect(ensureReferenceTargets).not.toHaveBeenCalled();
    expect(buildFirstWeek).toHaveBeenCalledWith("w1", ["breakfast", "lunch"]);
  });

  it("plans without personal measurements but validates a started profile before applying it", async () => {
    const user = await begin();
    expect(screen.getByLabelText(copy.ageYears)).toHaveValue(null);
    expect(screen.getByLabelText(copy.weightKg)).toHaveValue(null);
    expect(screen.getByLabelText(copy.energySex)).toHaveValue("");
    expect(screen.getByLabelText(copy.activityLevel)).toHaveValue("");
    await user.type(screen.getByLabelText(copy.ageYears), "46");
    expect(screen.getByRole("button", { name: copy.nextKitchen })).toBeDisabled();
    await user.selectOptions(screen.getByLabelText(copy.energySex), "female");
    await user.type(screen.getByLabelText(copy.weightKg), "64");
    await user.selectOptions(screen.getByLabelText(copy.activityLevel), "low_active");
    expect(screen.getByRole("button", { name: copy.nextKitchen })).toBeEnabled();
    await reachRhythm(user);
    await user.click(screen.getByRole("button", { name: copy.reviewChoices }));
    const apply = await screen.findByRole("button", { name: copy.apply });
    await waitFor(() => expect(apply).toBeEnabled());
    await user.click(apply);
    const personalNutritionProfile = { ageYears: 46, sex: "female", weightKg: 64, activityLevel: "low_active" };
    expect(ensureReferenceTargets).toHaveBeenCalledTimes(1);
    expect(ensureReferenceTargets).toHaveBeenCalledWith("w1", personalNutritionProfile);
    expect(buildFirstWeek).toHaveBeenCalledTimes(1);
  });

  it("retains saved details when meals are edited and blocks an accidental clear", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      revision: 2n, draftJson: JSON.stringify({ personalNutritionProfile: {
        ageYears: 46, sex: "female", weightKg: 64, heightCm: 163, activityLevel: "low_active",
      } }),
    }));
    const user = await begin();
    expect(screen.getByLabelText(copy.heightCm)).toHaveValue(163);
    expect(screen.getByLabelText(copy.weightKg)).toHaveValue(64);
    await user.clear(screen.getByLabelText(copy.ageYears));
    await user.clear(screen.getByLabelText(copy.heightCm));
    await user.clear(screen.getByLabelText(copy.weightKg));
    await user.selectOptions(screen.getByLabelText(copy.energySex), "");
    await user.selectOptions(screen.getByLabelText(copy.activityLevel), "");
    expect(screen.getByRole("button", { name: copy.nextKitchen })).toBeDisabled();
  });

    // [REQ:WS-004]
it("resumes the rhythm draft independently from active preferences", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      revision: 7n,
      draftJson: JSON.stringify({ mealSlots: ["lunch"], setupDraft: { step: 2, mealSlots: ["breakfast", "dinner"] } }),
    }));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByLabelText(copy.mealLabels.breakfast)).toBeChecked();
    expect(screen.getByLabelText(copy.mealLabels.lunch)).not.toBeChecked();
    expect(screen.getByLabelText(copy.mealLabels.dinner)).toBeChecked();
  });

  it("restores custom active food groups when an older draft has no exclusions field", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      revision: 7n, allergies: ["soy"], excludedGroups: ["meat", "custom_group"],
      draftJson: JSON.stringify({ setupDraft: { step: 0, allergies: "soy, peanut" } }),
    }));
    renderWithProviders(<OnboardingPage />);
    const groups = await screen.findByRole("group", { name: copy.excludedFoodGroups });
    expect(within(groups).getByRole("checkbox", { name: strings.kitchenFood.meat })).toBeChecked();
    expect(within(groups).getByRole("checkbox", { name: /custom group/ })).toBeChecked();
    expect(screen.getByLabelText(copy.allergyQuestion)).toHaveValue("soy, peanut");
  });

  it("preserves the valid zero-match result and offers capture, Explore, and Today", async () => {
    const none = { matchingMeals: 0n, needsReviewMeals: 0n, excludedMeals: 0n };
    previewProfile.mockResolvedValue(none);
    applyProfile.mockResolvedValue({ profile: create(ProfileSchema), ...none });
    const user = await begin();
    await reachRhythm(user);
    await user.click(screen.getByRole("button", { name: copy.reviewChoices }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(`${strings.setupReady.fits}:0`));
    await user.click(screen.getByRole("button", { name: copy.apply }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(strings.setupReady.noMatches));
    expect(screen.getByRole("heading", { name: strings.setupReady.title })).toHaveFocus();
    expect(screen.getByRole("link", { name: strings.setupReady.addMeal })).toHaveAttribute("href", "/meals?workspace=w1#meal-name");
    expect(screen.getByRole("link", { name: strings.setupReady.examples })).toHaveAttribute("href", "/meals/explore?workspace=w1&samples=1");
    expect(screen.getByRole("link", { name: strings.setupReady.today })).toHaveAttribute("href", "/?workspace=w1");
  });

  it("keeps an unavailable preview distinct from zero matches and permits apply", async () => {
    previewProfile.mockRejectedValue(new ConnectError("network down", Code.Unavailable));
    const user = await begin();
    await reachRhythm(user);
    await user.click(screen.getByRole("button", { name: copy.reviewChoices }));
    expect(await screen.findByText(copy.previewUnavailable)).toBeVisible();
    expect(screen.getByRole("button", { name: copy.apply })).toBeEnabled();
  });


  it("shows pinned conflicts and locks, then offers separate Week review in the same workspace", async () => {
    await setLocale("en");
    const t = i18n.t;
    getProfile.mockResolvedValue(completedDraft({ allergies: "soy" }));
    previewProfile.mockResolvedValue({
      ...counts,
      savedPlanEligibility: {
        planRevision: 12n, unavailable: false, findings: [{
          date: "2026-12-02", slotName: "dinner", recipeId: "tofu", recipeName: "Pinned tofu bowl", recipeRevision: 3n,
          locked: true, status: "ineligible", previousStatus: "eligible",
          reasons: [{ code: "allergen_present", rule: "soy", message: "untranslated server prose" }],
        }, {
          date: "2026-12-03", slotName: "lunch", recipeId: "pasta", recipeName: "Pasta",
          recipeRevision: 2n, locked: false, status: "needs_information", previousStatus: "needs_information",
          reasons: [{ code: "allergen_evidence_unknown", rule: "soy", message: "untranslated server prose" }],
        }],
      },
    });
    renderWithProviders(<OnboardingPage />);
    const review = await screen.findByRole("region", { name: t(impactCopy.title) });
    expect(review).toHaveTextContent("Pinned tofu bowl");
    expect(review).toHaveTextContent(t(strings.recipe.revision, { revision: "3" }));
    expect(review).toHaveTextContent(t(impactCopy.locked));
    expect(review).toHaveTextContent(t(impactCopy.newlyAffected));
    expect(review).toHaveTextContent(t(impactCopy.allergenPresent, { rule: t(strings.kitchenFood.soy) }));
    expect(review).toHaveTextContent(t(impactCopy.allergenUnknown, { rule: t(strings.kitchenFood.soy) }));
    expect(review).toHaveTextContent(t(impactCopy.needsReview));
    expect(review).not.toHaveTextContent("untranslated server prose");
    expect(within(review).queryByRole("link", { name: t(impactCopy.reviewWeek) })).not.toBeInTheDocument();
    expect(applyProfile).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("button", { name: t(copy.apply) }));
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({
      expectedRevision: 7n, workspaceId: "w1", allergies: ["soy"], completeSetup: true,
    }));
    expect(await screen.findByRole("link", { name: t(impactCopy.reviewWeek) }))
      .toHaveAttribute("href", "/week?workspace=w1&start=2026-11-30&date=2026-12-02&range=day");
  });

  it.each(["missing", "unavailable", "request failed"] as const)(
    "holds a completed profile's hard changes when the saved-plan check is %s",
    async (failure) => {
      getProfile.mockResolvedValue(completedDraft({ preset: "vegan" }));
      if (failure === "request failed") {
        previewProfile.mockRejectedValueOnce(new ConnectError("plan reader unavailable", Code.Unavailable));
      } else {
        previewProfile.mockResolvedValueOnce({
          ...counts,
          savedPlanEligibility: failure === "unavailable" ? { unavailable: true, planRevision: 12n, findings: [] } : undefined,
        });
      }
      previewProfile.mockResolvedValueOnce({
        ...counts, savedPlanEligibility: { planRevision: 12n, unavailable: false, findings: [] },
      });
      renderWithProviders(<OnboardingPage />);
      expect(await screen.findByText(impactCopy.unavailable)).toBeVisible();
      const apply = screen.getByRole("button", { name: copy.apply });
      expect(apply).toBeDisabled();
      await userEvent.click(apply);
      expect(applyProfile).not.toHaveBeenCalled();

      await userEvent.click(screen.getByRole("button", { name: impactCopy.retry }));
      await waitFor(() => expect(apply).toBeEnabled());
      expect(previewProfile).toHaveBeenCalledTimes(2);
      await userEvent.click(apply);
      expect(applyProfile).toHaveBeenCalledTimes(1);
    },
  );

  it("allows a completed profile's rhythm-only edit even when the saved-plan check is unavailable", async () => {
    getProfile.mockResolvedValue(completedDraft({ householdServings: "2" }));
    previewProfile.mockRejectedValue(new ConnectError("network down", Code.Unavailable));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByText(copy.previewUnavailable)).toBeVisible();
    const apply = screen.getByRole("button", { name: copy.apply });
    expect(apply).toBeEnabled();
    await userEvent.click(apply);
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ householdServings: 2 }));
  });

  it("requires the saved-plan check for an explicit removal of an excluded group", async () => {
    getProfile.mockResolvedValue({
      ...completedDraft({ excludedGroups: [] }),
      allergies: ["soy"],
      excludedGroups: ["fish"],
    });
    previewProfile.mockResolvedValueOnce({ ...counts, savedPlanEligibility: { planRevision: 12n, unavailable: true, findings: [] } });
    previewProfile.mockResolvedValueOnce({ ...counts, savedPlanEligibility: { planRevision: 12n, unavailable: false, findings: [] } });
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByText(impactCopy.unavailable)).toBeVisible();
    const apply = screen.getByRole("button", { name: copy.apply });
    expect(apply).toBeDisabled();
    expect(previewProfile).toHaveBeenLastCalledWith(expect.objectContaining({ allergies: ["soy"], excludedGroups: [] }));
    expect(applyProfile).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("button", { name: impactCopy.retry }));
    await waitFor(() => expect(apply).toBeEnabled());
    await userEvent.click(apply);
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ allergies: ["soy"], excludedGroups: [] }));
  });

  it("requires reload after a stale hard-edit preview", async () => {
    getProfile.mockResolvedValue(completedDraft({ allergies: "soy" }));
    previewProfile.mockRejectedValue(new ConnectError("profile changed", Code.Aborted));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.kitchenPreferences.profileChanged);
    expect(screen.getByRole("button", { name: copy.apply })).toBeDisabled();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("reopens completed setup with its saved choices and an explicit edit action", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      preset: "vegan", draftJson: JSON.stringify({ step: 3, setupCompleted: true, mealSlots: ["breakfast"] }),
    }));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByRole("heading", { name: strings.setupReady.title })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: strings.setupReady.today })).toBeInTheDocument();
    expect(screen.getByText(copy.diets.vegan)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.apply })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: strings.setupReady.edit }));
    expect(screen.getByLabelText(copy.diets.vegan)).toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: copy.cancelEdit }));
    expect(await screen.findByRole("heading", { name: strings.setupReady.title })).toBeInTheDocument();
    expect(saveProfileDraft).not.toHaveBeenCalled();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("retains active allergy and priority edits when resuming a legacy last step", async () => {
    const user = userEvent.setup();
    getProfile.mockResolvedValue(create(ProfileSchema, {
      revision: 8n, preset: "vegan", allergies: ["peanut", "soy"], excludedGroups: ["meat"],
      appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"], effortWeight: .9, costWeight: .3, varietyWeight: .4,
      draftJson: JSON.stringify({ step: 3, allergies: "peanut", effort: .2, mealSlots: ["breakfast"] }),
    }));
    renderWithProviders(<OnboardingPage />);
    const apply = await screen.findByRole("button", { name: copy.apply });
    await waitFor(() => expect(apply).toBeEnabled());
    await user.click(apply);
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({
      expectedRevision: 8n, preset: "vegan", allergies: ["peanut", "soy"], excludedGroups: ["meat"],
      effortWeight: .9, appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"],
    }));
    expect(await screen.findByRole("heading", { name: strings.setupReady.choices })).toBeInTheDocument();
    expect(screen.getByText(strings.kitchenPreferences.allergies).parentElement).toHaveTextContent("peanut and soy");
  });

  it("requires reload when the draft revision changes concurrently", async () => {
    saveProfileDraft.mockRejectedValue(new ConnectError("profile changed", Code.Aborted));
    const user = await begin();
    await user.click(screen.getByRole("button", { name: copy.nextKitchen }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.kitchenPreferences.profileChanged);
    expect(screen.getByRole("button", { name: copy.nextKitchen })).toBeDisabled();
    expect(previewProfile).not.toHaveBeenCalled();
    expect(applyProfile).not.toHaveBeenCalled();
  });
});
