import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { CookingSessionSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { RecipeMethodSchema, RecipeSchema, RecipeStepSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { renderWithProviders } from "../../test-utils";
import { requireArrayItem, requireHTMLElement } from "../../test-utils/assertions";
import { TestAppRouter } from "../../app/routes";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { RecipeScaleReview } from "./RecipeEvidence";

const getRecipeRevision = vi.hoisted(() => vi.fn());
const getRecipeCoverage = vi.hoisted(() => vi.fn());
const listCookingSessions = vi.hoisted(() => vi.fn());
const startCookingSession = vi.hoisted(() => vi.fn());
vi.mock("../../api/recipes", () => ({ getRecipeRevision }));
vi.mock("../../api/nutrition", async (original) => ({ ...await original<typeof import("../../api/nutrition")>(), getRecipeCoverage }));
vi.mock("../../api/cooking", () => ({ listCookingSessions, startCookingSession }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

describe("RecipeDetailPage", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); vi.clearAllMocks(); listCookingSessions.mockResolvedValue([]); });

  it("[REQ:NUT-001] converts displayed nutrient mass without requesting another calculation or changing energy", async () => {
    const user = userEvent.setup();
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 1n, name: "Tofu bowl", canonicalYield: "2" }));
    getRecipeCoverage.mockResolvedValue({
      nutrients: [
        { nutrientId: "protein", known: "41.5", unit: "g", complete: true, sources: [], unresolved: [], targets: [] },
        { nutrientId: "energy_kcal", known: "580", unit: "kcal", complete: true, sources: [], unresolved: [], targets: [] },
        { nutrientId: "vitamin_b12", known: "0.002", unit: "ug", complete: true, sources: [], unresolved: [], targets: [] },
        { nutrientId: "sodium", known: "unknown", unit: "mg", complete: false, sources: [], unresolved: ["Source omitted sodium"], targets: [] },
      ], contributions: [], unresolved: [],
    });
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("tab", { name: i18n.t(strings.recipe.nutrition) }));
    expect(await screen.findByText(/^41\.5 g$/)).toBeInTheDocument();
    const units = screen.getByRole("combobox", { name: i18n.t(strings.recipe.nutrientMassUnits) });
    await user.selectOptions(units, "mg");
    expect(screen.getByText(/^41,500 mg$/)).toBeInTheDocument();
    expect(screen.getByText(/^580 kcal$/)).toBeInTheDocument();
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.moreNutrients)));
    expect(screen.getByText(/^0\.000002 mg$/)).toBeVisible();
    expect(screen.getByText(i18n.t(strings.nutritionPage.unknown))).toBeVisible();
    await user.selectOptions(units, "");
    expect(screen.getByText(/^41\.5 g$/)).toBeInTheDocument();
    expect(getRecipeCoverage).toHaveBeenCalledTimes(1);
  });

  it("loads the requested immutable revision and scales only displayed ingredients", async () => {
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, { id: "r1", revision: 1n, name: "Original soup", canonicalYield: "3", servingUnit: "bowls", originalText: "Original instructions", requiredAppliances: ["oven", "stove"], ingredients: [{ id: "lentils", name: "Lentils", amount: "1", unit: "cup", discrete: true }, { id: "onion", name: "Onion", amount: "1", unit: "each" }, { id: "salt", amount: "as needed", unit: "pinch" }], methods: [{ id: "stovetop", name: "Stovetop", steps: [{ id: "chop", instruction: "Chop onion", inputs: ["onion"], outputs: ["prepared_onion"], equipment: ["chef's knife", "cutting board"] }, { id: "simmer", instruction: "Simmer gently", dependsOn: ["chop"], inputs: ["lentils", "prepared_onion"], outputs: ["soup"], equipment: ["saucepan"], settings: ["low heat", "20 minutes"] }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake until browned" }] }] });
    Object.assign(requireArrayItem(recipe.methods, 0, "stovetop recipe method"), { preparationMode: "cooking", requiredAppliances: ["stove"], requiredCookware: ["saucepan"], requiredTools: ["chef_knife"], requiredDeviceFunctions: ["cooktop"] });
    Object.assign(requireArrayItem(recipe.methods, 1, "oven recipe method"), { preparationMode: "cooking", requiredAppliances: ["oven"], requiredDeviceFunctions: ["oven"] });
    getRecipeRevision.mockResolvedValue(recipe);
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Original soup" });
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", "r1", 1n);
    expect(screen.getByText([i18n.t(strings.recipe.kind), i18n.t(strings.recipe.revision, { revision: "1" })].join(" · "))).toBeInTheDocument();
    await user.clear(screen.getByLabelText(i18n.t(strings.recipe.displayedServings)));
    expect(screen.getByRole("button", { name: "Start cooking" })).toBeDisabled();
    await user.type(screen.getByLabelText(i18n.t(strings.recipe.displayedServings)), "2");
    const matrix = screen.getByRole("table", { name: "Ingredient allocations by step" });
    const lentils = within(matrix).getByRole("rowheader", { name: /Lentils/ });
    expect(lentils).toHaveTextContent("0.666666 cup");
    expect(lentils).toHaveTextContent("Whole units are required");
    expect(within(matrix).getByRole("rowheader", { name: /salt/ })).toHaveTextContent("as needed pinch");
    expect(within(matrix).getByRole("rowheader", { name: /salt/ })).toHaveTextContent("Not linked to a step");
    expect(within(matrix).getByRole("rowheader", { name: /prepared onion/ })).toHaveTextContent("From step 1");
    await user.click(within(matrix).getByRole("button", { name: /prepared onion, step 2: From step 1/ }));
    expect(screen.getByRole("tab", { name: "Reading" })).toHaveAttribute("aria-selected", "true");
    const simmer = screen.getByRole("heading", { name: "2. Simmer gently" });
    expect(simmer).toHaveFocus();
    const details = within(requireHTMLElement(simmer.closest("li"), "simmer instruction list item"));
    expect(details.getByText(i18n.t(strings.recipe.afterStep, { number: 1 }))).toBeInTheDocument();
    expect(details.getByText(/^saucepan$/)).toBeInTheDocument();
    expect(details.getByText(/^low heat, 20 minutes$/)).toBeInTheDocument();
    expect(details.queryByText(/^chef's knife, cutting board$/)).not.toBeInTheDocument();
    await user.click(screen.getByText(i18n.t(strings.recipe.methodEquipment)));
    expect(screen.getByText(i18n.t(strings.recipe.preparationType)).parentElement).toHaveTextContent("cooking");
    expect(screen.getByText(i18n.t(strings.recipe.requiredAppliances)).parentElement).toHaveTextContent("stove");
    expect(screen.getByText(i18n.t(strings.recipe.requiredFunctions)).parentElement).toHaveTextContent("cooktop");
    expect(screen.queryByText(/^oven, stove$/)).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText(i18n.t(strings.recipe.preparationMethod)), "oven");
    expect(screen.getByRole("heading", { name: "1. Bake until browned" })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.recipe.requiredAppliances)).parentElement).toHaveTextContent("oven");
    await user.click(screen.getByRole("tab", { name: "Notes" }));
    expect(screen.getByText(recipe.originalText)).toBeInTheDocument();
  });

  it.each([
    { viewing: "2", unit: "serving", expected: "Viewing 2 servings" },
    { viewing: "1", saved: "2", unit: "serving", expected: "Viewing 1 serving · plan 2 servings" },
    { viewing: "2", unit: "bowls", expected: "Viewing 2 bowls" },
  ])("labels the displayed portion as $expected", ({ viewing, saved, unit, expected }) => {
    renderWithProviders(<RecipeScaleReview viewing={viewing} saved={saved} unit={unit} action={null} />);
    expect(screen.getByRole("region", { name: i18n.t(strings.recipe.scaleHeading) })).toHaveTextContent(expected);
  });

  it("keeps a missing method explicit", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 3n, name: "Name only", notes: "Copied notes" }));
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    expect(await screen.findByText(i18n.t(strings.recipe.noMethod))).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Notes" }));
    expect(screen.getByText(/^Copied notes$/)).toBeInTheDocument();
  });

  it("keeps prep checks local and scales measured splits from the pinned yield", async () => {
    const user = userEvent.setup();
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, {
      id: "r1",
      revision: 2n,
      name: "Two-step soup",
      canonicalYield: "2",
      ingredients: [{ id: "oil", name: "Olive oil", amount: "12", unit: "g" }],
      methods: [{ id: "stove", maxBatchServings: "4", steps: [
        { id: "fry", title: "Fry", allocations: [{ ingredientId: "oil", amount: "4" }], outputs: ["fried_onion"] },
        { id: "finish", title: "Finish", inputs: ["fried_onion"], allocations: [{ ingredientId: "oil", amount: "8" }] },
      ] }],
    }));
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/2?yield=3.5"]} />, { withoutRouter: true });
    const map = await screen.findByRole("table", { name: "Ingredient allocations by step" });
    expect(within(map).getByRole("button", { name: "Olive oil, step 1: 7 g" })).toBeInTheDocument();
    expect(within(map).getByRole("button", { name: "Olive oil, step 2: 14 g" })).toBeInTheDocument();
    const openReading = screen.getByRole("button", { name: "Open step 2 in Reading" });
    openReading.focus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("heading", { name: "2. Finish" })).toHaveFocus();
    const getCheck = () => screen.getByRole("checkbox", { name: /Olive oil/ });
    await user.click(getCheck());
    await user.click(screen.getByRole("button", { name: "More servings" }));
    expect(screen.getByLabelText(i18n.t(strings.recipe.displayedServings))).toHaveValue("4.5");
    expect(screen.getByRole("button", { name: "Start cooking" })).toBeDisabled();
    expect(screen.getByText(/documented for up to 4 servings per run/)).toBeVisible();
    expect(getCheck()).toHaveAccessibleName("Olive oil 27 g");
    expect(getCheck()).toBeChecked();
    await user.click(screen.getByRole("tab", { name: "Recipe map" }));
    expect(screen.getByRole("button", { name: "Olive oil, step 2: 18 g" })).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Reading" }));
    expect(getCheck()).toBeChecked();
    await user.click(screen.getByRole("button", { name: "Reset" }));
    expect(screen.getByLabelText(i18n.t(strings.recipe.displayedServings))).toHaveValue("3.5");
    expect(screen.getByRole("button", { name: "Start cooking" })).toBeEnabled();
    expect(getCheck()).toHaveAccessibleName("Olive oil 21 g");
    expect(startCookingSession).not.toHaveBeenCalled();
  });

  it("offers resume only for a session pinned to the selected revision and method", async () => {
    const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake" }] }] });
    getRecipeRevision.mockResolvedValue(recipe);
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "active-stove", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", status: "active" }),
      create(CookingSessionSchema, { id: "old-revision", workspaceId: "w1", recipeId: "r1", recipeRevision: 2n, methodId: "stove", scale: "4", status: "active" }),
    ]);
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    expect(await screen.findByRole("button", { name: "Resume cooking session" })).toBeEnabled();
    await user.selectOptions(screen.getByLabelText(i18n.t(strings.recipe.preparationMethod)), "oven");
    expect(screen.queryByRole("button", { name: "Resume cooking session" })).not.toBeInTheDocument();
  });

  it("offers paused sessions for explicit resume", async () => {
    const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }] });
    getRecipeRevision.mockResolvedValue(recipe);
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "paused-stove", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", status: "paused" }),
    ]);
    startCookingSession.mockResolvedValue({ id: "paused-stove", version: 3n });
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Resume cooking session" }));
    expect(startCookingSession).toHaveBeenCalledWith({ workspaceId: "w1", sessionId: "paused-stove", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4" });
  });

  it("[REQ:COOK-001] reopens a planned cooking session on its original revision after a recipe edit", async () => {
    const original = create(RecipeSchema, { id: "r1", revision: 1n, name: "Lentil soup", canonicalYield: "2", methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [create(RecipeStepSchema, { id: "cook", instruction: "Simmer the lentils." })] })] });
    const updated = create(RecipeSchema, { ...original, revision: 2n, name: "Updated lentil soup", methods: [create(RecipeMethodSchema, { id: "stove", name: "Updated stovetop", steps: [create(RecipeStepSchema, { id: "cook", instruction: "Use the updated method." })] })] });
    const sessionId = "planned.2026-11-30.64696e6e6572.session-1";
    getRecipeRevision.mockImplementation((_workspaceId: string, _recipeId: string, revision: bigint) => Promise.resolve(revision === 1n ? original : updated));
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: sessionId, workspaceId: "w1", recipeId: "r1", recipeRevision: 1n, methodId: "stove", scale: "2", status: "paused" }),
    ]);
    startCookingSession.mockResolvedValue({ id: sessionId, version: 3n });
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/2"]} />, { withoutRouter: true });

    const earlier = await screen.findByRole("region", { name: i18n.t(strings.recipe.earlierCooksTitle) });
    expect(within(earlier).getByText(i18n.t(strings.recipe.earlierCookPaused, { revision: "1" }))).toBeVisible();
    await user.click(within(earlier).getByRole("link", { name: i18n.t(strings.recipe.openEarlierCook, { revision: "1" }) }));

    expect(await screen.findByRole("heading", { name: "Lentil soup" })).toBeVisible();
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", "r1", 1n);
    const resume = await screen.findByRole("button", { name: i18n.t(strings.recipe.resumeCook) });
    expect(resume).toBeEnabled();
    await user.click(resume);
    expect(startCookingSession).toHaveBeenCalledWith({ workspaceId: "w1", sessionId, recipeId: "r1", recipeRevision: 1n, methodId: "stove", scale: "2" });
  });

  it("starts a fresh planned session after the prior session was abandoned", async () => {
    const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }] });
    const oldSessionId = "planned.2026-11-30.64696e6e6572.batch";
    getRecipeRevision.mockResolvedValue(recipe);
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: oldSessionId, workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", status: "abandoned" }),
    ]);
    startCookingSession.mockResolvedValue({ id: "new-session", version: 1n });
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3?sourceDate=2026-11-30&sourceSlot=dinner&return=/week"]} />, { withoutRouter: true });
    const history = await screen.findByRole("region", { name: "Cooking history" });
    expect(history).toHaveTextContent("Session abandoned");
    expect(within(history).getByRole("link", { name: "Open session record" })).toHaveAttribute("href", `/cook/${oldSessionId}?return=%2Fweek&sourceDate=2026-11-30&sourceSlot=dinner`);
    await user.click(await screen.findByRole("button", { name: "Start cooking" }));
    expect(startCookingSession.mock.calls[0]?.[0]?.sessionId).not.toBe(oldSessionId);
  });

  it("offers a distinct new session alongside Resume", async () => {
    const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }] });
    getRecipeRevision.mockResolvedValue(recipe);
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "active-stove", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", status: "active" }),
    ]);
    startCookingSession.mockResolvedValue({ id: "new-stove", version: 1n });
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    expect(await screen.findByRole("button", { name: "Resume cooking session" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Start another session" }));
    expect(startCookingSession).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", sessionId: expect.any(String), recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4",
    }));
    expect(startCookingSession.mock.calls[0]?.[0]?.sessionId).not.toBe("active-stove");
  });

  it("keeps an archived revision available to its matching planned cooking session", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 3n, archived: true, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake" }] }] }));
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "unplanned-oven", recipeId: "r1", recipeRevision: 3n, methodId: "oven", scale: "6", status: "active" }),
      create(CookingSessionSchema, { id: "planned.2026-11-30.64696e6e6572.batch", recipeId: "r1", recipeRevision: 3n, methodId: "oven", scale: "6.0", status: "active" }),
    ]);
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3?method=oven&yield=6&sourceDate=2026-11-30&sourceSlot=dinner&return=/week"]} />, { withoutRouter: true });
    const resume = await screen.findByRole("button", { name: "Resume cooking session" });
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", "r1", 3n);
    expect(screen.getByText(/Revision 3 · Archived/)).toBeVisible();
    expect(resume).toBeEnabled();
    expect(within(screen.getByRole("region", { name: "Soup" })).getByRole("link", { name: "Week" })).toHaveAttribute("href", "/week");
    expect(screen.getByLabelText(i18n.t(strings.recipe.displayedServings))).toHaveValue("6");
    expect(screen.getByLabelText(i18n.t(strings.recipe.preparationMethod))).toHaveValue("oven");
  });

  it("reports an invalid revision path and server lookup failures", async () => {
    const invalid = renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/0"]} />, { withoutRouter: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("revision link is invalid");

    invalid.unmount();
    getRecipeRevision.mockRejectedValueOnce(new Error("revision was removed"));
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/2"]} />, { withoutRouter: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("revision was removed");
  });

  it("uses a plain fallback when the loader rejects without an Error", async () => {
    getRecipeRevision.mockRejectedValue("offline");
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/2"]} />, { withoutRouter: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to load this recipe revision.");
  });

  it("shows unresolved historical graph references without inventing links", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 1n, name: "Imported method", methods: [{ id: "legacy", name: "Imported", steps: [{ id: "old-step", instruction: "", inputs: ["missing_component"] }] }] }));
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/1"]} />, { withoutRouter: true });
    const diagram = await screen.findByRole("region", { name: "How it comes together" });
    await userEvent.click(within(diagram).getByRole("button", { name: /old step/ }));
    expect(screen.getByText(i18n.t(strings.recipe.unresolvedComponent, { id: "missing_component" }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.recipe.noInstruction))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.recipe.startAnytime))).toBeInTheDocument();
  });
});
