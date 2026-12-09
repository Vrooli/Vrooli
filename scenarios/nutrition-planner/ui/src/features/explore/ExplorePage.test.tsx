import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { renderWithProviders, requireHTMLElement } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { ExplorePage } from "./ExplorePage";

const exploreRecipes = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const applyPlan = vi.hoisted(() => vi.fn());
const previewSwap = vi.hoisted(() => vi.fn());
const ensureWorkspace = vi.hoisted(() => vi.fn());
const setRecipeFavorite = vi.hoisted(() => vi.fn());
const forkRecipeDraft = vi.hoisted(() => vi.fn());
const getStarterRecipe = vi.hoisted(() => vi.fn());
const saveStarterRecipe = vi.hoisted(() => vi.fn());
const getMealPreferences = vi.hoisted(() => vi.fn());
const updateMealPreferences = vi.hoisted(() => vi.fn());
vi.mock("../../api/recipes", () => ({ setRecipeFavorite, forkRecipeDraft, getStarterRecipe, saveStarterRecipe }));
vi.mock("../../api/preferences", async (load) => ({
  ...await load<typeof import("../../api/preferences")>(),
  getMealPreferences,
  updateMealPreferences,
}));
vi.mock("../../api/planning", () => ({ exploreRecipes, getPlan, applyPlan, previewSwap }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace }));

const discovery = { starterCandidates: [], blockingReasons: [], savedRecipeCount: 1, householdServings: 1, planRevision: 4n, profileRevision: 2n, profileConfigured: true, candidates: [{ recipeId: "r1", name: "Lentil soup", recipeRevision: 3n, fitReasons: [{ code: "method_viable", rule: "Assemble", reference: "recipe.methods.assemble", message: "Meets your saved food rules and kitchen requirements.", methodId: "assemble" }], methodAssessments: [{ methodId: "assemble", methodName: "Assemble", status: "eligible", reasons: [] }], summary: "Warm and simple." }] };

describe("ExplorePage", () => {
  beforeEach(async () => {
    await setLocale("en");
    cleanup();
    vi.clearAllMocks();
    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
    ensureWorkspace.mockResolvedValue({ id: "w1" });
    exploreRecipes.mockResolvedValue(discovery);
    getPlan.mockResolvedValue({ hasPlan: false, draft: { occurrences: [], unresolved: [], inputReferences: ["workspace:w1", "profile:2"], runId: "existing", seed: 0, currentRevision: 4n } });
    applyPlan.mockResolvedValue({ revision: 5n });
    getMealPreferences.mockResolvedValue({ quickActiveMinutes: 15 });
    updateMealPreferences.mockImplementation((_workspaceId: string, input: { quickActiveMinutes?: number }) => Promise.resolve({ quickActiveMinutes: input.quickActiveMinutes ?? 15 }));
  });

  it("[REQ:EXPL-003] shows only server-evaluated candidates and retains slot context in recipe links", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    expect(await screen.findByRole("heading", { name: "Lentil soup" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: i18n.t(strings.explore.forYourWeek) })).toBeVisible();
    expect(screen.getByText(i18n.t(strings.explore.ideasForSlot, { slot: "Thursday dinner" }))).toBeVisible();
    expect(screen.getByRole("img", { name: i18n.t(strings.explore.noPhoto) })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.explore.contextTitle, { slot: "Thursday dinner" }))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }), description: "Lentil soup" })).toBeEnabled();
    const evidence = screen.getByText(i18n.t(strings.explore.fitAndPreparation));
    expect(evidence.closest("details")).not.toHaveAttribute("open");
    await user.click(evidence);
    expect(evidence.closest("details")).toHaveAttribute("open");
    expect(screen.getByText(/Meets your saved food rules and kitchen requirements/)).toBeVisible();
    expect(screen.getByRole("region", { name: i18n.t(strings.explore.recipeMethods, { recipe: "Lentil soup" }) })).toHaveTextContent("Assemble: Viable");
    expect(screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) })).toHaveAttribute("href", expect.stringContaining("return=%2Fmeals%2Fexplore%3Fdate%3D2026-10-08%26slot%3Ddinner"));
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-003] leaves slot context without changing the planned occurrence", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    expect(await screen.findByText(i18n.t(strings.explore.contextTitle, { slot: "Thursday dinner" }))).toBeVisible();

    await user.click(screen.getByRole("link", { name: i18n.t(strings.explore.leaveSlot) }));

    await waitFor(() => expect(exploreRecipes).toHaveBeenLastCalledWith("w1", undefined, undefined));
    expect(screen.queryByText(i18n.t(strings.explore.contextTitle, { slot: "Thursday dinner" }))).not.toBeInTheDocument();
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("shows the selected collection actions on compact screens and keeps the disclosure user-toggleable", async () => {
    const fallback = window.matchMedia.bind(window);
    const viewport = vi.spyOn(window, "matchMedia").mockImplementation((query) => {
      const result = fallback(query);
      if (query === "(max-width: 767px)") Object.defineProperty(result, "matches", { value: true });
      return result;
    });
    try {
      const user = userEvent.setup();
      renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
      await screen.findByRole("heading", { name: "Lentil soup" });

      const disclosure = screen.getByText(i18n.t(strings.explore.keepInCollection));
      const actions = disclosure.closest("details");
      expect(actions).toHaveAttribute("open");
      expect(within(actions as HTMLElement).getByRole("button", { name: i18n.t(strings.explore.chooseSlot) })).toBeVisible();
      expect(within(actions as HTMLElement).getByRole("button", { name: i18n.t(strings.explore.adaptAction) })).toBeVisible();

      await user.click(disclosure);
      expect(actions).not.toHaveAttribute("open");
      await user.click(disclosure);
      expect(actions).toHaveAttribute("open");
    } finally {
      viewport.mockRestore();
    }
  });

  it("[REQ:EXPL-002] requests and explains the saved meal-time fit for the selected slot", async () => {
    exploreRecipes.mockResolvedValue({ ...discovery,
      planRevision: 4n, profileRevision: 2n, profileConfigured: true, blockingReasons: [],
      candidates: [{ recipeId: "chili", name: "Bean chili", recipeRevision: 1n, summary: "", methodAssessments: [],
        fitReasons: [{ code: "meal_slot_match", rule: "Meal time", reference: "recipe.meal_slots.chili", message: "Suggested for dinner.", methodId: "" }] }],
    });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-09&slot=dinner"] });
    await userEvent.click(await screen.findByText(i18n.t(strings.explore.fitAndPreparation)));
    expect(screen.getByText(/Suggested for dinner/)).toBeVisible();
    await userEvent.click(screen.getByText(i18n.t(strings.explore.selectionDetails)));
    expect(screen.getByText(i18n.t(strings.explore.selectionCriteria))).toBeVisible();
    expect(exploreRecipes).toHaveBeenCalledWith("w1", "2026-10-09", "dinner");
  });

  it("[REQ:EXPL-002] shows a Use what you have section from recorded Kitchen stock", async () => {
    const apiReasonMessage = "Stock reason from API";
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      ...discovery.candidates,
      { recipeId: "stocked", name: "Bean and rice bowl", recipeRevision: 1n, summary: "", methodAssessments: [],
        fitReasons: [{ code: "uses_kitchen_stock", rule: "Beans, Rice", reference: "kitchen.exact_positive_stock", message: apiReasonMessage }] },
    ] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore"] });
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.useWhatYouHave) })).toBeVisible();
    expect(screen.getByText(i18n.t(strings.explore.recordedKitchenIngredients, { ingredients: "Beans, Rice" }))).toBeVisible();
    expect(screen.queryByText(apiReasonMessage)).not.toBeInTheDocument();
  });

  it.each(["ja", "ar"] as const)("[REQ:EXPL-003] describes a contextual action in %s", async (locale) => {
    await setLocale(locale);
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    const day = new Intl.DateTimeFormat(locale, { weekday: "long" }).format(new Date("2026-10-08T12:00:00"));
    const slot = i18n.t(strings.explore.slotDay, { day, slot: i18n.t(strings.meals.dinner) });
    expect(await screen.findByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot }) })).toBeEnabled();
    expect(screen.getByText(i18n.t(strings.explore.contextTitle, { slot }))).toBeVisible();
  });

  it("retains use-soon ingredient and active food-rule context from Kitchen", async () => {
    const names = encodeURIComponent(JSON.stringify({ spinach: "Baby spinach", rice: "Brown rice" }));
    renderWithProviders(<ExplorePage />, { routerEntries: [`/meals/explore?ingredients=spinach%2Crice&ingredientNames=${names}&rules=vegan%2Cpeanut-free`] });
    expect(await screen.findByRole("heading", { name: "Lentil soup" })).toBeInTheDocument();
    expect(screen.getByText((_, element) => element?.tagName === "P" && element.textContent === "Use soon ingredients: Baby spinach, Brown rice")).toBeInTheDocument();
    expect(screen.getByText((_, element) => element?.tagName === "P" && element.textContent === "Active food rules: vegan, peanut-free")).toBeInTheDocument();
    expect(screen.getByText(/Ingredient IDs filter meals; available stock and recipe quantities are not inferred/)).toBeInTheDocument();
  });

  it("[REQ:EXPL-002] filters Kitchen use-soon recommendations by ingredient ID and explains the match without claiming enough stock", async () => {
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      { ...discovery.candidates[0], ingredientIds: ["spinach"], ingredientNames: ["Baby spinach"] },
      { ...discovery.candidates[0], recipeId: "rice-meal", name: "Rice meal", ingredientIds: ["rice"], ingredientNames: ["Brown rice"] },
      { ...discovery.candidates[0], recipeId: "bean-meal", name: "Bean meal", ingredientIds: ["beans"] },
    ] });
    const names = encodeURIComponent(JSON.stringify({ spinach: "Baby spinach", rice: "Brown rice" }));
    renderWithProviders(<ExplorePage />, { routerEntries: [`/meals/explore?ingredients=spinach%2Crice&ingredientNames=${names}&filter=ingredients&rules=vegan`] });
    expect(await screen.findByRole("heading", { name: "Lentil soup" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Rice meal" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Bean meal" })).not.toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.explore.ingredientMatchReason, { ingredients: "Baby spinach" }))).toBeVisible();
    expect(screen.getByText(/Ingredient IDs filter meals/)).toBeInTheDocument();
  });

  it("[REQ:EXPL-002] does not claim fit when setup has not been applied", async () => {
    exploreRecipes.mockResolvedValue({ ...discovery, planRevision: 0n, profileRevision: 0n, profileConfigured: false, candidates: [{ recipeId: "r1", name: "Saved soup", recipeRevision: 1n, fitReasons: [{ code: "setup_unconfigured", rule: "setup", reference: "workspace.profile", message: "No setup rules are saved yet; this result is checked only against declared recipe evidence.", methodId: "" }], methodAssessments: [{ methodId: "ready", methodName: "Ready to eat", status: "eligible", reasons: [] }], summary: "" }] });
    renderWithProviders(<ExplorePage />);
    expect(await screen.findByText(/Setup is not applied yet/)).toBeInTheDocument();
    expect(screen.getByText(/checked only against declared recipe evidence/)).toBeInTheDocument();
  });

  it("offers a read-only sample without presenting it as a saved meal or candidate", async () => {
    const user = userEvent.setup();
    exploreRecipes.mockResolvedValue({ ...discovery, planRevision: 0n, profileRevision: 0n, profileConfigured: true, candidates: [], savedRecipeCount: 0 });
    renderWithProviders(<ExplorePage />);
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.noSavedMeals) })).toBeInTheDocument();
    const disclosure = screen.getByText(i18n.t(strings.explore.viewSamples));
    const sample = disclosure.closest("details");
    expect(sample).not.toHaveAttribute("open");
    await user.click(disclosure);
    expect(sample).toHaveAttribute("open");
    expect(screen.getByRole("heading", { name: i18n.t(strings.explore.sampleRecipe) })).toBeVisible();
    expect(screen.getByText(i18n.t(strings.explore.sampleScope))).toBeVisible();
    expect(screen.queryByRole("link", { name: i18n.t(strings.meals.openRecipe) })).not.toBeInTheDocument();
    expect(exploreRecipes).toHaveBeenCalledTimes(1);
    expect(previewSwap).not.toHaveBeenCalled();
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("opens a directly requested sample separately from saved meals", async () => {
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?samples=1"] });
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.sampleRecipe) })).toBeVisible();
    expect(screen.getByRole("heading", { name: "Lentil soup" })).toBeVisible();
    expect(screen.getAllByRole("link", { name: i18n.t(strings.meals.openRecipe) })).toHaveLength(1);
  });

  it("keeps samples out of slot decisions even when requested in the URL", async () => {
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [], savedRecipeCount: 0 });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&samples=1"] });
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.noSavedMeals) })).toBeVisible();
    expect(screen.queryByText(i18n.t(strings.explore.viewSamples))).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: i18n.t(strings.explore.forYourWeek) })).not.toBeInTheDocument();
  });

  it("[REQ:EXPL-002] names the evaluated blockers when saved recipes do not pass eligibility", async () => {
    exploreRecipes.mockResolvedValue({ ...discovery, planRevision: 0n, profileRevision: 2n, profileConfigured: true, savedRecipeCount: 2, candidates: [], blockingReasons: [{ code: "allergen_evidence_unknown", rule: "peanut", reference: "recipe.allergens.peanut", message: "Active allergen restriction lacks decisive evidence." }] });
    renderWithProviders(<ExplorePage />);
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.noFit) })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: i18n.t(strings.explore.forYourWeek) })).not.toBeInTheDocument();
    expect(screen.getByRole("list", { name: i18n.t(strings.explore.excludedReasons) })).toHaveTextContent("Active allergen restriction lacks decisive evidence. · peanut");
  });

  it("keeps a no-results search visible and offers a reset", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ExplorePage />);
    await screen.findByRole("heading", { name: "Lentil soup" });
    await user.type(screen.getByRole("searchbox", { name: i18n.t(strings.explore.searchLabel) }), "missing meal");
    expect(await screen.findByText(i18n.t(strings.explore.noSearchMatches, { query: "missing meal" }))).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.clearSearch) }));
    expect(await screen.findByRole("heading", { name: "Lentil soup" })).toBeInTheDocument();
  });

  it("combines tests against the same eligible method and matches Kitchen ingredient IDs", async () => {
    const eligible = { methodId: "cook", methodName: "Stovetop", status: "eligible", reasons: [] };
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      { ...discovery.candidates[0], methodAssessments: [
        { ...eligible, methodId: "other", activeMinutes: 8 },
        { ...eligible, requiredAppliances: ["stove"], activeMinutes: 16 },
      ], ingredientIds: ["lentils"] },
      { ...discovery.candidates[0], recipeId: "fast", name: "Fast soup", methodAssessments: [{ ...eligible, requiredAppliances: ["stove"], activeMinutes: 9, elapsedMinutes: 20 }], ingredientIds: ["lentils"] },
      { ...discovery.candidates[0], recipeId: "other", name: "Other fast soup", methodAssessments: [{ ...eligible, requiredAppliances: ["stove"], activeMinutes: 8 }], ingredientIds: ["potato"] },
    ] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?ingredients=lentils&filter=quick&filter=stovetop&filter=ingredients"] });
    expect(await screen.findByRole("heading", { name: "Fast soup" })).toBeVisible();
    expect(screen.getByText(i18n.t(strings.explore.methodTiming, { active: 9, elapsed: 20 }))).toBeVisible();
    expect(screen.queryByRole("button", { name: "Lentil soup" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Other fast soup" })).not.toBeInTheDocument();
  });

  it("shows quick alternatives only with known eligible active time and preserves active-only timing", async () => {
    const eligible = { methodId: "cook", methodName: "Stovetop", status: "eligible", reasons: [] };
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      discovery.candidates[0],
      { ...discovery.candidates[0], recipeId: "quick-known", name: "Quick known", methodAssessments: [{ ...eligible, activeMinutes: 10, elapsedMinutes: 24 }] },
      { ...discovery.candidates[0], recipeId: "quick-active", name: "Quick active", methodAssessments: [{ ...eligible, activeMinutes: 12 }] },
      { ...discovery.candidates[0], recipeId: "unknown", name: "Unknown time", methodAssessments: [{ ...eligible }] },
      { ...discovery.candidates[0], recipeId: "slow", name: "Slow meal", methodAssessments: [{ ...eligible, activeMinutes: 16 }] },
      { ...discovery.candidates[0], recipeId: "ineligible", name: "Ineligible fast", methodAssessments: [{ ...eligible, status: "ineligible", activeMinutes: 5 }] },
    ] });
    renderWithProviders(<ExplorePage />);
    const quick = await screen.findByRole("region", { name: i18n.t(strings.explore.quickMeals, { minutes: 15 }) });
    expect(within(quick).getByRole("button", { name: "Quick known" })).toHaveTextContent(i18n.t(strings.explore.methodTiming, { active: 10, elapsed: 24 }));
    expect(within(quick).getByRole("button", { name: "Quick active" })).toHaveTextContent(i18n.t(strings.recipe.knownActiveMinutes, { minutes: 12 }));
    expect(within(quick).queryByRole("button", { name: "Unknown time" })).not.toBeInTheDocument();
    expect(within(quick).queryByRole("button", { name: "Slow meal" })).not.toBeInTheDocument();
    expect(within(quick).queryByRole("button", { name: "Ineligible fast" })).not.toBeInTheDocument();
  });

  it("[REQ:EXPL-002] lets me change and save the Quick meals limit and restores it from the URL", async () => {
    const user = userEvent.setup();
    const eligible = { methodId: "cook", methodName: "Cook", status: "eligible", reasons: [] };
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      discovery.candidates[0],
      { ...discovery.candidates[0], recipeId: "twenty-minute", name: "Twenty minute meal", methodAssessments: [{ ...eligible, activeMinutes: 20 }] },
    ] });
    renderWithProviders(<ExplorePage />);

    const slider = await screen.findByRole("slider", { name: i18n.t(strings.explore.quickLimit, { minutes: 15 }) });
    expect(slider).toHaveValue("15");
    expect(screen.queryByRole("region", { name: i18n.t(strings.explore.quickMeals, { minutes: 15 }) })).not.toBeInTheDocument();

    fireEvent.change(slider, { target: { value: "25" } });
    const quick25 = await screen.findByRole("region", { name: i18n.t(strings.explore.quickMeals, { minutes: 25 }) });
    expect(screen.getByRole("slider", { name: i18n.t(strings.explore.quickLimit, { minutes: 25 }) })).toHaveValue("25");
    expect(within(quick25).getByRole("button", { name: "Twenty minute meal" })).toBeVisible();

    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.filters) }));
    expect(screen.getByRole("button", { name: i18n.t(strings.explore.filter.quick, { minutes: 25 }) })).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.quickLimitSave) }));
    await waitFor(() => expect(updateMealPreferences).toHaveBeenCalledWith("w1", { quickActiveMinutes: 25 }));
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(strings.explore.quickLimitSaved));
    fireEvent.change(screen.getByRole("slider", { name: i18n.t(strings.explore.quickLimit, { minutes: 25 }) }), { target: { value: "15" } });
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.quickLimitSave) }));
    await waitFor(() => expect(updateMealPreferences).toHaveBeenLastCalledWith("w1", { quickActiveMinutes: 15 }));

    cleanup();
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?quickMinutes=25"] });
    expect(await screen.findByRole("slider", { name: i18n.t(strings.explore.quickLimit, { minutes: 25 }) })).toHaveValue("25");
    expect(screen.getByRole("region", { name: i18n.t(strings.explore.quickMeals, { minutes: 25 }) })).toBeVisible();
  });

  it("[REQ:EXPL-002] shows Cook once, eat twice only for server-supported batch reuse", async () => {
    const base = discovery.candidates[0];
    if (!base) throw new Error("Expected the base Explore candidate fixture.");
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      base,
      { ...base, recipeId: "batch-soup", name: "Batch soup", fitReasons: [
        ...base.fitReasons,
        { code: "batch_reuse_supported", rule: "Batch and leftovers", reference: "recipe.methods.stove", methodId: "stove", message: "One pot can make 2 servings in one batch and has a 4-minute reheat method, enough for two household meals." },
      ] },
      { ...base, recipeId: "unverified-batch", name: "Unverified batch" },
    ] });
    renderWithProviders(<ExplorePage />);
    const section = await screen.findByRole("region", { name: i18n.t(strings.explore.cookOnceEatTwice) });
    expect(within(section).getByRole("button", { name: "Batch soup" })).toHaveTextContent(i18n.t(strings.explore.batchReuseReason));
    expect(within(section).queryByRole("button", { name: "Unverified batch" })).not.toBeInTheDocument();
  });

  it("[REQ:EXPL-002] matches Kitchen use-soon ingredients by ID without implying enough stock", async () => {
    const base = discovery.candidates[0];
    if (!base) throw new Error("Expected the base Explore candidate fixture.");
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      { ...base, ingredientIds: ["lentils"], ingredientNames: ["Lentils"] },
      { ...base, recipeId: "use-lentils", name: "Use lentils", ingredientIds: ["lentils"], ingredientNames: ["Lentils"] },
      { ...base, recipeId: "use-beans", name: "Use beans", ingredientIds: ["beans"], ingredientNames: ["Beans"] },
    ] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?ingredients=lentils&ingredientNames=%7B%22lentils%22%3A%22Brown%20lentils%22%7D"] });
    const section = await screen.findByRole("region", { name: i18n.t(strings.explore.useWhatYouHave) });
    expect(within(section).getByRole("button", { name: "Use lentils" })).toHaveTextContent("Brown lentils");
    expect(within(section).getByRole("button", { name: "Use lentils" })).toHaveTextContent("Check recipe quantities against your stock.");
    expect(within(section).queryByRole("button", { name: "Use beans" })).not.toBeInTheDocument();
  });

  it("[REQ:EXPL-002] shows different recipes only with a saved variety reason and current-plan evidence", async () => {
    const base = discovery.candidates[0];
    if (!base) throw new Error("Expected the base Explore candidate fixture.");
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      base,
      { ...base, recipeId: "different", name: "Different recipe", fitReasons: [
        ...base.fitReasons,
        { code: "different_from_current_week", rule: "Saved variety preference", reference: "plan.current_week.recipe_ids", methodId: "", message: "Server reason." },
      ] },
      { ...base, recipeId: "not-different", name: "No variety evidence" },
    ] });
    renderWithProviders(<ExplorePage />);
    const section = await screen.findByRole("region", { name: i18n.t(strings.explore.somethingDifferent) });
    expect(within(section).getByRole("button", { name: "Different recipe" })).toHaveTextContent(i18n.t(strings.explore.differentFromPlan));
    expect(within(section).queryByRole("button", { name: "No variety evidence" })).not.toBeInTheDocument();
  });

  it("[REQ:EXPL-002] shows affordable additions only with complete price and reuse evidence", async () => {
    const base = discovery.candidates[0];
    if (!base) throw new Error("Expected the base Explore candidate fixture.");
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      base,
      { ...base, recipeId: "priced-addition", name: "Priced addition", fitReasons: [
        ...base.fitReasons,
        { code: "affordable_addition", rule: "Current price observations", reference: "price-evidence:receipt", methodId: "", message: "Modeled ingredient portion cost is fully covered; reuses planned Beans." },
      ] },
      { ...base, recipeId: "unpriced-addition", name: "Unpriced addition" },
    ] });
    renderWithProviders(<ExplorePage />);
    const section = await screen.findByRole("region", { name: i18n.t(strings.explore.affordableAdditions) });
    expect(within(section).getByRole("button", { name: "Priced addition" })).toHaveTextContent(i18n.t(strings.explore.affordableAdditionReason));
    expect(within(section).queryByRole("button", { name: "Unpriced addition" })).not.toBeInTheDocument();
  });

  it("distinguishes an offline read from a request failure", async () => {
    const original = navigator.onLine;
    Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
    exploreRecipes.mockRejectedValue(new Error("request failed"));
    renderWithProviders(<ExplorePage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Explore is offline");
    Object.defineProperty(navigator, "onLine", { configurable: true, value: original });
  });

  it("retains a clear request error when the server cannot be read", async () => {
    exploreRecipes.mockRejectedValue(new Error("service unavailable"));
    renderWithProviders(<ExplorePage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("service unavailable");
  });

  it("[REQ:EXPL-003] [REQ:EXPL-004] adds a selected recipe to its slot with the household default and preserves existing snapshots", async () => {
    const user = userEvent.setup();
    exploreRecipes.mockResolvedValueOnce({ ...discovery, householdServings: 2 });
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date: "2026-10-09", slotName: "lunch", mode: "fixed", recipeId: "locked-r", recipeRevision: 7, recipeName: "Locked rice", quantity: "1", householdQuantity: "3", reason: "Owner selected", locked: true }], unresolved: [], inputReferences: ["workspace:w1", "profile:2", "recipe:locked-r:7"], runId: "existing", seed: 0, currentRevision: 4n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    await screen.findByRole("heading", { name: "Lentil soup" });
    expect(screen.getByText(i18n.t(strings.household.prepAndPersonal, { amount: 2, personal: 1 }))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }) }));
    expect(await screen.findByRole("status")).toHaveTextContent("was added to dinner on 2026-10-08");
    expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: "0001-01-01", toDate: "9999-12-31" }, { fresh: true });
    expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedRevision: 4n, draft: expect.objectContaining({ occurrences: [expect.objectContaining({ date: "2026-10-09", slotName: "lunch", recipeId: "locked-r", recipeRevision: 7, locked: true, quantity: "1", householdQuantity: "3" }), expect.objectContaining({ date: "2026-10-08", slotName: "dinner", recipeId: "r1", recipeRevision: 3, quantity: "1", householdQuantity: "2", locked: false })] }) }));
  });

  it("[REQ:EXPL-003] fills an unresolved leftover in its selected slot with saved portions and clears only that gap", async () => {
    const otherGap = { date: "2026-10-09", slotName: "lunch", code: "no_eligible_meal", message: "Choose a lunch." };
    const leftoverGap = { date: "2026-10-08", slotName: "dinner", code: "dependent_leftover_unresolved", message: "Choose a dinner.", quantity: "2", householdQuantity: "3" };
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [], unresolved: [leftoverGap, otherGap], inputReferences: ["workspace:w1", "profile:2"], runId: "existing", seed: 0, currentRevision: 4n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&expectedRecipeId="] });
    await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }) }));
    expect(await screen.findByRole("status")).toHaveTextContent("was added to dinner on 2026-10-08");
    expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({ draft: expect.objectContaining({
      occurrences: [expect.objectContaining({ date: leftoverGap.date, slotName: leftoverGap.slotName, quantity: "2", householdQuantity: "3" })],
      unresolved: [otherGap],
    }) }));
  });

  it("[REQ:EXPL-003] requires a preview and explicit confirmation before replacing an occupied slot", async () => {
    const user = userEvent.setup();
    const swapDraft = { occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "r1", recipeRevision: 3, recipeName: "Lentil soup" }], unresolved: [], inputReferences: [], runId: "swap", seed: 0, currentRevision: 4n };
    previewSwap.mockResolvedValue({ revision: 4n, preview: { draft: swapDraft, changes: [{ date: "2026-10-08", slotName: "dinner", beforeName: "Old soup", afterName: "Lentil soup" }], relatedOccurrences: [{ date: "2026-10-09", slotName: "lunch", recipeRevision: 7, recipeName: "Locked rice", locked: true }], preparedBatchImpacts: [], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["r1"], checked: false } }] }, affectedDates: ["2026-10-08"] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&replace=occurrence"] });
    await screen.findByRole("heading", { name: "Lentil soup" });
    const preview = screen.getByRole("button", { name: i18n.t(strings.explore.previewSlot, { slot: "Thursday dinner" }) });
    await user.click(preview);
    expect(await screen.findByRole("dialog")).toHaveTextContent("Old soup → Lentil soup");
    await waitFor(() => expect(screen.getByRole("heading", { name: i18n.t(strings.explore.reviewReplacement) })).toContainElement(requireHTMLElement(document.activeElement, "active element")));
    expect(screen.getByRole("region", { name: i18n.t(strings.explore.shoppingImpact) })).toHaveTextContent("need unknown → unknown");
    expect(screen.getByRole("region", { name: i18n.t(strings.explore.relatedMeals) })).toHaveTextContent("Locked rice, revision 7");
    const actionGroup = screen.getByRole("group", { name: i18n.t(strings.actions.replacementLabel) });
    expect(actionGroup.querySelectorAll(":scope > button")).toHaveLength(2);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(preview).toHaveFocus());
    expect(applyPlan).not.toHaveBeenCalled();
    await user.keyboard("{Enter}");
    await screen.findByRole("dialog");
    const confirm = screen.getByRole("button", { name: i18n.t(strings.actions.confirmReplacement) });
    expect(confirm).toHaveTextContent(i18n.t(strings.actions.confirmReplacement));
    await user.click(confirm);
    expect(await screen.findByRole("status")).toHaveTextContent("replaced the meal in dinner on 2026-10-08");
    expect(applyPlan).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: 4n, draft: swapDraft });
  });

  it("[REQ:EXPL-003] marks changed slot context stale and blocks actions until the latest slot is reviewed", async () => {
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "new", recipeRevision: 2, recipeName: "Current meal" }], unresolved: [], inputReferences: [], runId: "current", seed: 0, currentRevision: 5n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&basePlanRevision=4&expectedRecipeId=old&replace=occurrence"] });
    expect(await screen.findByRole("alert")).toHaveTextContent("This slot changed since you opened Explore");
    expect(screen.getByRole("alert")).toHaveTextContent("Current meal");
    expect(screen.getByRole("button", { name: i18n.t(strings.explore.previewSlot, { slot: "Thursday dinner" }) })).toBeDisabled();
    expect(previewSwap).not.toHaveBeenCalled();
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-003] filters the already planned meal from replacement options", async () => {
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "r1", recipeRevision: 3, recipeName: "Lentil soup" }], currentRevision: 4n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&expectedRecipeId=r1&replace=occurrence"] });
    expect(await screen.findByRole("heading", { name: i18n.t(strings.explore.noAlternatives) })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: i18n.t(strings.explore.previewSlot, { slot: "Thursday dinner" }) })).not.toBeInTheDocument();
    expect(previewSwap).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-004] treats a repeated add for the same pinned recipe as already complete", async () => {
    const user = userEvent.setup();
    getPlan.mockResolvedValueOnce({ hasPlan: false, draft: { occurrences: [], unresolved: [], inputReferences: [], runId: "open", seed: 0, currentRevision: 4n } });
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "r1", recipeRevision: 3, recipeName: "Lentil soup" }], unresolved: [], inputReferences: [], runId: "saved", seed: 0, currentRevision: 5n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    await screen.findByRole("heading", { name: "Lentil soup" });
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }) }));
    expect(await screen.findByRole("status")).toHaveTextContent("is already saved in dinner on 2026-10-08");
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-004] fills an intentionally open saved slot without duplicating its occurrence", async () => {
    const user = userEvent.setup();
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [{ date: "2026-10-08", slotName: "dinner", mode: "open", recipeId: "", recipeName: "", locked: false }], unresolved: [], inputReferences: [], runId: "open", seed: 0, currentRevision: 5n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });
    await screen.findByRole("heading", { name: "Lentil soup" });
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }) }));
    await screen.findByText(i18n.t(strings.explore.added, { recipe: "Lentil soup", slot: "dinner", date: "2026-10-08" }));
    const [request] = applyPlan.mock.calls[0] ?? [];
    expect(request.draft.occurrences).toHaveLength(1);
    expect(request.draft.occurrences[0]).toMatchObject({ recipeId: "r1", date: "2026-10-08", slotName: "dinner" });
  });
  it("clears an empty filter result without dropping search and focuses a keyboard-selected recipe", async () => {
    const user = userEvent.setup();
    const barleySoup = "Barley soup";
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [
      ...discovery.candidates, { ...discovery.candidates[0], recipeId: "barley", name: barleySoup },
    ] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?q=soup"] });

    const filterToggle = await screen.findByRole("button", { name: i18n.t(strings.explore.filters) });
    await user.click(filterToggle);
    const filters = screen.getByRole("group", { name: i18n.t(strings.explore.filters) });
    await user.click(within(filters).getByRole("button", { name: i18n.t(strings.explore.filter.favorites) }));
    expect(screen.getByRole("status")).toHaveTextContent(i18n.t(strings.explore.noFilterMatches, { query: "soup" }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.clearFilters) }));
    expect(screen.getByRole("searchbox")).toHaveValue("soup");

    screen.getByRole("button", { name: barleySoup }).focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("heading", { name: barleySoup })).toHaveFocus();
    const recipeHref = screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) }).getAttribute("href") ?? "";
    expect(new URL(recipeHref, "http://localhost").searchParams.get("return")).toBe("/meals/explore?q=soup&selected=barley");
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-004] keeps Favorite separate from saving and planning", async () => {
    const user = userEvent.setup();
    exploreRecipes.mockResolvedValue({ ...discovery, candidates: [{ ...discovery.candidates[0], favorite: true }] });
    setRecipeFavorite.mockRejectedValueOnce(new Error("connection interrupted")).mockResolvedValueOnce(false);
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?filter=favorites"] });

    const favorite = await screen.findByRole("button", { name: i18n.t(strings.explore.favorite) });
    expect(favorite).toHaveAttribute("aria-pressed", "true");
    await user.click(favorite);
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.explore.favoriteFailed));
    expect(favorite).toHaveAttribute("aria-pressed", "true");

    await user.click(favorite);
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(strings.explore.noFilterMatches, { query: "" }));
    expect(setRecipeFavorite.mock.calls).toEqual([["w1", "r1", false], ["w1", "r1", false]]);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(applyPlan).not.toHaveBeenCalled();
    expect(saveStarterRecipe).not.toHaveBeenCalled();
    expect(forkRecipeDraft).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-004] retries an ambiguous adaptation with the same key and links to the distinct draft", async () => {
    const user = userEvent.setup();
    forkRecipeDraft.mockRejectedValueOnce(new Error("response lost")).mockResolvedValueOnce({ id: "draft/one" });
    renderWithProviders(<ExplorePage />);
    const adapt = await screen.findByRole("button", { name: i18n.t(strings.explore.adaptAction) });

    await user.click(adapt);
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.explore.adaptFailed));
    expect(screen.queryByRole("link", { name: i18n.t(strings.explore.openDraft) })).not.toBeInTheDocument();

    await user.click(adapt);
    expect(await screen.findByRole("link", { name: i18n.t(strings.explore.openDraft) })).toHaveAttribute("href", "/meals?status=drafts&selected=draft%2Fone");
    expect(screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) })).toHaveAttribute("href", expect.stringContaining("/recipes/r1/revisions/3"));
    expect(forkRecipeDraft).toHaveBeenCalledTimes(2);
    const firstCall = forkRecipeDraft.mock.calls[0]?.[0];
    expect(firstCall).toEqual({
      workspaceId: "w1", sourceId: "r1", sourceRevision: 3n,
      name: i18n.t(strings.explore.adaptName, { name: "Lentil soup" }), idempotencyKey: expect.any(String),
    });
    expect(forkRecipeDraft).toHaveBeenLastCalledWith(firstCall);
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("offers only eligible replacement destinations and keeps the selected recipe when choosing one", async () => {
    const user = userEvent.setup();
    const oldSoup = "Mushroom soup";
    const lockedLunch = "Locked lunch";
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [
      { date: "2026-10-08", slotName: "dinner", recipeId: "old", recipeRevision: 2, recipeName: oldSoup },
      { date: "2026-10-09", slotName: "lunch", recipeId: "locked", recipeRevision: 1, recipeName: lockedLunch, locked: true },
      { date: "2026-10-09", slotName: "dinner", recipeId: "r1", recipeRevision: 3, recipeName: "Lentil soup" },
      { date: "2026-10-10", slotName: "dinner", recipeId: "", recipeName: "" },
    ], currentRevision: 7n } });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&q=soup"] });

    const chooseSlot = await screen.findByRole("button", { name: i18n.t(strings.explore.chooseSlot) });
    await user.click(chooseSlot);
    const dialog = await screen.findByRole("dialog", { name: i18n.t(strings.explore.chooseSlot) });
    const destination = await within(dialog).findByRole("link", { name: new RegExp(oldSoup) });
    expect(within(dialog).getAllByRole("link")).toEqual([destination]);
    expect(getPlan).toHaveBeenLastCalledWith({ workspaceId: "w1", fromDate: "2026-10-05", toDate: "2026-10-11" }, { fresh: true });

    await user.keyboard("{Escape}");
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await waitFor(() => expect(chooseSlot).toHaveFocus());
    await user.keyboard("{Enter}");
    await user.click(await screen.findByRole("link", { name: new RegExp(oldSoup) }));
    expect(await screen.findByRole("button", { name: i18n.t(strings.explore.previewSlot, { slot: "Thursday dinner" }) })).toBeEnabled();
    const recipeHref = screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) }).getAttribute("href") ?? "";
    const returnTo = new URL(recipeHref, "http://localhost").searchParams.get("return") ?? "";
    const params = new URL(returnTo, "http://localhost").searchParams;
    for (const [key, value] of Object.entries({ q: "soup", selected: "r1", basePlanRevision: "7", expectedRecipeId: "old", expectedRecipeRevision: "2" })) {
      expect(params.get(key)).toBe(value);
    }
    expect(previewSwap).not.toHaveBeenCalled();
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-003] rechecks the slot after a concurrent save and requires review before replacing its new occupant", async () => {
    const user = userEvent.setup();
    const date = "2026-10-08";
    const newMeal = "Newly saved stew";
    const empty = { hasPlan: false, draft: { occurrences: [], unresolved: [], inputReferences: [], currentRevision: 4n } };
    getPlan.mockResolvedValueOnce(empty).mockResolvedValueOnce(empty).mockResolvedValue({
      hasPlan: true, draft: { currentRevision: 5n, occurrences: [
        { date, slotName: "dinner", recipeId: "new", recipeName: newMeal, recipeRevision: 2 },
      ] },
    });
    applyPlan.mockRejectedValueOnce(new ConnectError("Plan changed", Code.Aborted));
    renderWithProviders(<ExplorePage />, { routerEntries: [`/meals/explore?date=${date}&slot=dinner`] });
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.explore.addToSlot, { slot: "Thursday dinner" }) }));

    const readLatest = await screen.findByRole("link", { name: i18n.t(strings.explore.latestSlot) });
    expect(screen.getByRole("alert")).toHaveTextContent(newMeal);
    expect(getPlan).toHaveBeenLastCalledWith({ workspaceId: "w1", fromDate: date, toDate: date }, { fresh: true });
    await user.click(readLatest);
    expect(await screen.findByRole("button", { name: i18n.t(strings.explore.previewSlot, { slot: "Thursday dinner" }) })).toBeEnabled();
    expect(applyPlan).toHaveBeenCalledTimes(1);
    expect(previewSwap).not.toHaveBeenCalled();
  });

  it("retries a failed starter review and saves only after the user confirms", async () => {
    const user = userEvent.setup();
    const recipeName = "Lemon and chickpea salad";
    const source = { key: "chickpea-salad", revision: 2n };
    const starterCandidate = { ...discovery.candidates[0], recipeId: "starter-salad", name: recipeName, curatedSource: source };
    const privateCopy = { ...discovery.candidates[0], recipeId: "saved-salad", name: recipeName, recipeRevision: 1n };
    exploreRecipes.mockResolvedValueOnce({ ...discovery, candidates: [], starterCandidates: [starterCandidate], savedRecipeCount: 0 })
      .mockResolvedValue({ ...discovery, candidates: [privateCopy] });
    const chickpeas = "Cooked chickpeas";
    getStarterRecipe.mockRejectedValueOnce(new Error("review unavailable")).mockResolvedValue({
      id: "starter-salad", revision: 2n, curatedSource: source, name: recipeName,
      canonicalYield: "2", servingUnit: "servings",
      ingredients: [{ id: "chickpeas", name: chickpeas, amount: "150", unit: "g" }],
      methods: [{ id: "assemble", name: "Assemble", steps: [{ id: "combine", instruction: "Toss the chickpeas with lemon." }] }],
    });
    saveStarterRecipe.mockRejectedValueOnce(new Error("response lost")).mockResolvedValueOnce({ id: "saved-salad", name: recipeName });
    renderWithProviders(<ExplorePage />);

    const review = await screen.findByRole("button", { name: i18n.t(strings.explore.starter.reviewAction) });
    await user.click(review);
    const dialog = await screen.findByRole("dialog", { name: recipeName });
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(i18n.t(strings.explore.starter.previewFailed));
    expect(saveStarterRecipe).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.explore.retry) }));
    expect(await within(dialog).findByText(chickpeas)).toBeVisible();
    expect(within(dialog).getByText(i18n.t(strings.explore.starter.copyRights))).toBeVisible();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(review).toHaveFocus();
    expect(saveStarterRecipe).not.toHaveBeenCalled();

    await user.click(review);
    const rereview = await screen.findByRole("dialog", { name: recipeName });
    const save = await within(rereview).findByRole("button", { name: i18n.t(strings.explore.starter.save) });
    await user.click(save);
    expect(await within(rereview).findByRole("alert")).toHaveTextContent(i18n.t(strings.explore.starter.saveFailed));
    await user.click(save);
    const receipt = await screen.findByText(i18n.t(strings.explore.starter.saved, { name: recipeName }));
    expect(receipt).toHaveFocus();
    expect(screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) })).toHaveAttribute("href", expect.stringContaining("/recipes/saved-salad/revisions/1"));
    expect(saveStarterRecipe.mock.calls).toEqual(Array.from({ length: 2 }, () => [{ workspaceId: "w1", sourceKey: source.key, sourceRevision: source.revision }]));
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("[REQ:EXPL-003] [REQ:EXPL-004] saves a reviewed starter and adds it directly to the open week slot", async () => {
    const user = userEvent.setup();
    const recipeName = "Lentil tomato pasta";
    const source = { key: "lentil-tomato-pasta", revision: 1n };
    const starterCandidate = { ...discovery.candidates[0], recipeId: "starter-pasta", name: recipeName, curatedSource: source };
    exploreRecipes.mockResolvedValue({ ...discovery, starterCandidates: [starterCandidate], candidates: [] });
    getStarterRecipe.mockResolvedValue({
      id: "starter-pasta", revision: 1n, curatedSource: source, name: recipeName,
      canonicalYield: "2", servingUnit: "servings", ingredients: [], methods: [],
    });
    saveStarterRecipe.mockResolvedValue({ id: "saved-pasta", revision: 1n, name: recipeName });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner"] });

    await user.click(await screen.findByRole("button", { name: i18n.t(strings.explore.starter.reviewAction) }));
    const dialog = await screen.findByRole("dialog", { name: recipeName });
    await user.click(await within(dialog).findByRole("button", {
      name: i18n.t(strings.explore.starter.saveAndAddToSlot),
    }));

    await waitFor(() => expect(applyPlan).toHaveBeenCalledTimes(1));
    expect(saveStarterRecipe).toHaveBeenCalledWith({ workspaceId: "w1", sourceKey: source.key, sourceRevision: source.revision });
    expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1",
      expectedRevision: 4n,
      draft: expect.objectContaining({
        occurrences: [expect.objectContaining({
          date: "2026-10-08", slotName: "dinner", recipeId: "saved-pasta", recipeRevision: 1,
        })],
      }),
    }));
    const addedReceipt = i18n.t(strings.explore.added, {
      recipe: recipeName, slot: "dinner", date: "2026-10-08",
    });
    await waitFor(() => expect(screen.getAllByRole("status")
      .map((status) => status.textContent).join(" ")).toContain(addedReceipt));
  });

  it("[REQ:EXPL-003] saves a reviewed starter then previews its occupied-slot replacement", async () => {
    const user = userEvent.setup();
    const recipeName = "Lentil tomato pasta";
    const source = { key: "lentil-tomato-pasta", revision: 1n };
    const starterCandidate = { ...discovery.candidates[0], recipeId: "starter-pasta", name: recipeName, curatedSource: source };
    exploreRecipes.mockResolvedValue({ ...discovery, starterCandidates: [starterCandidate], candidates: [] });
    getPlan.mockResolvedValue({ hasPlan: true, draft: {
      occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "old-meal", recipeRevision: 2, recipeName: "Old dinner" }],
      unresolved: [], inputReferences: [], currentRevision: 4n,
    } });
    getStarterRecipe.mockResolvedValue({
      id: "starter-pasta", revision: 1n, curatedSource: source, name: recipeName,
      canonicalYield: "2", servingUnit: "servings", ingredients: [], methods: [],
    });
    saveStarterRecipe.mockResolvedValue({ id: "saved-pasta", revision: 1n, name: recipeName });
    previewSwap.mockResolvedValue({ revision: 4n, preview: {
      draft: { occurrences: [{ date: "2026-10-08", slotName: "dinner", recipeId: "saved-pasta", recipeRevision: 1, recipeName }], unresolved: [], inputReferences: [] },
      changes: [{ date: "2026-10-08", slotName: "dinner", beforeName: "Old dinner", afterName: recipeName }],
      relatedOccurrences: [], preparedBatchImpacts: [], shoppingChanges: [], nutritionChanges: [],
    }, affectedDates: ["2026-10-08"] });
    renderWithProviders(<ExplorePage />, { routerEntries: ["/meals/explore?date=2026-10-08&slot=dinner&basePlanRevision=4&expectedRecipeId=old-meal&expectedRecipeRevision=2&replace=occurrence"] });

    await user.click(await screen.findByRole("button", { name: i18n.t(strings.explore.starter.reviewAction) }));
    const starterDialog = await screen.findByRole("dialog", { name: recipeName });
    await user.click(await within(starterDialog).findByRole("button", {
      name: i18n.t(strings.explore.starter.saveAndReviewReplacement),
    }));

    const replacementDialog = await screen.findByRole("dialog", { name: i18n.t(strings.explore.reviewReplacement) });
    expect(replacementDialog).toHaveTextContent("Old dinner → Lentil tomato pasta");
    expect(previewSwap).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: 4n, date: "2026-10-08", slotName: "dinner", replacementRecipeId: "saved-pasta" });
    expect(applyPlan).not.toHaveBeenCalled();
  });

});
