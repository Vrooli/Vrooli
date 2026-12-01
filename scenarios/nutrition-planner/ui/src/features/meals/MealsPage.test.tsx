import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { Route, Routes } from "react-router-dom";
import { renderWithProviders } from "../../test-utils";
import { CatalogRevisionSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

const listRecipes = vi.hoisted(() => vi.fn());
const createRecipe = vi.hoisted(() => vi.fn());
const updateRecipe = vi.hoisted(() => vi.fn());
const getRecipeRevision = vi.hoisted(() => vi.fn());
const exportRecipePDF = vi.hoisted(() => vi.fn());
const getCaptureCapabilities = vi.hoisted(() => vi.fn().mockResolvedValue({}));
const extractMeal = vi.hoisted(() => vi.fn());
const searchFoods = vi.hoisted(() => vi.fn());
const reviewFood = vi.hoisted(() => vi.fn());
const saveFood = vi.hoisted(() => vi.fn());
const stageMealImport = vi.hoisted(() => vi.fn());
const getMealImport = vi.hoisted(() => vi.fn());
const runMealImport = vi.hoisted(() => vi.fn());
const cancelMealImport = vi.hoisted(() => vi.fn());
vi.mock("../../api/capture", () => ({ getCaptureCapabilities, extractMeal, searchFoods, reviewFood, saveFood, stageMealImport, getMealImport, runMealImport, cancelMealImport }));
vi.mock("../../api/catalog", () => ({ listCatalogRevisions: vi.fn().mockResolvedValue([]) }));
vi.mock("../../api/recipes", () => ({ listRecipes, createRecipe, updateRecipe, getRecipeRevision }));
vi.mock("../../api/cooking", () => ({ listCookingSessions: vi.fn().mockResolvedValue([]) }));
vi.mock("../../api/portability", () => ({ exportRecipePDF }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
import { MealsPage } from "./MealsPage";
import { RecipeDetailPage } from "../recipe/RecipeDetailPage";

const renderMeals = () => renderWithProviders(<MealsPage />);

describe("MealsPage", () => {
  beforeEach(() => { vi.clearAllMocks(); listRecipes.mockResolvedValue([]); });
  it("marks only the recipes supplied with the starter collection", async () => {
    listRecipes.mockResolvedValue([
      create(RecipeSchema, { id: "sample", name: "Lemon salmon plate", sourceType: "starter", revision: 1n }),
      create(RecipeSchema, { id: "own", name: "Lemon salmon plate", sourceType: "manual", revision: 1n }),
    ]);
    renderMeals();
    expect(await screen.findByText(strings.meals.starterRecipe)).toBeInTheDocument();
  });
  it("links the saved-meals collection to Explore", async () => { renderMeals(); expect(await screen.findByRole("link", { name: "Explore meals" })).toHaveAttribute("href", "/meals/explore"); });
  it("restores the saved-draft search and filter from a pinned recipe’s Meals return link", async () => {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    const draft = create(RecipeSchema, {
      id: "pantry-draft", name: "Sunday pantry dinner draft", status: "draft", revision: 3n,
      notes: "Roast what remains and fill in measurements later.",
    });
    listRecipes.mockResolvedValue([
      draft,
      create(RecipeSchema, { id: "pantry-archived", name: "Sunday pantry casserole", status: "archived", revision: 1n }),
      create(RecipeSchema, { id: "other-draft", name: "Winter oats", status: "draft", revision: 1n }),
    ]);
    getRecipeRevision.mockResolvedValue(draft);
    renderWithProviders(<Routes>
      <Route path="/meals" element={<MealsPage />} />
      <Route path="/recipes/:id/revisions/:revision" element={<RecipeDetailPage />} />
    </Routes>, { routerEntries: ["/meals?workspace=fixture"] });

    await screen.findByRole("heading", { name: draft.name });
    await user.type(screen.getByRole("searchbox", { name: /Search saved meals/ }), "Sunday pantry");
    await user.click(screen.getByRole("button", { name: /Drafts/ }));
    const open = screen.getByRole("link", { name: /Open recipe/ });
    const pinnedPath = new URL(open.getAttribute("href") ?? "", "https://nooch.example");
    expect(pinnedPath.searchParams.get("workspace")).toBe("fixture");
    await user.click(open);
    await screen.findByRole("heading", { level: 1, name: draft.name });
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", draft.id, 3n);
    await user.click(screen.getByRole("tab", { name: /Notes/ }));
    expect(screen.getByText(draft.notes)).toBeVisible();

    const back = screen.getByRole("link", { name: i18n.t(strings.layout.nav.meals) });
    expect(back).toHaveAttribute("href", "/meals?workspace=fixture&q=Sunday+pantry&status=drafts");
    await user.click(back);
    expect(screen.getByRole("searchbox", { name: /Search saved meals/ })).toHaveValue("Sunday pantry");
    expect(screen.getByRole("button", { name: /Drafts/ })).toHaveAttribute("aria-pressed", "true");
    expect(await screen.findByRole("heading", { name: draft.name })).toBeVisible();
    expect(screen.getByText(draft.notes)).toBeVisible();
    expect(screen.queryByRole("heading", { name: /Sunday pantry casserole|Winter oats/ })).not.toBeInTheDocument();
  });
  it("keeps an empty collection honest", async () => { renderMeals(); await waitFor(() => expect(screen.getByText(/Your collection starts here/)).toBeInTheDocument()); expect(screen.queryByText("0 kcal")).not.toBeInTheDocument(); });
  it("persists a name-only draft and links to its exact revision", async () => { const user = userEvent.setup(); const recipe = create(RecipeSchema, { id: "r1", name: "Lentil salad", revision: 1n, status: "draft" }); createRecipe.mockResolvedValue(recipe); renderMeals(); await user.type(screen.getByLabelText("Meal name"), "Lentil salad"); await user.click(screen.getByRole("button", { name: "Save draft" })); await waitFor(() => expect(screen.getByText("Lentil salad")).toBeInTheDocument()); expect(screen.getByText(/Ingredients not added/)).toBeInTheDocument(); expect(screen.getByRole("link", { name: /Open recipe/ })).toHaveAttribute("href", "/recipes/r1/revisions/1"); });
  it("preserves structured recipe evidence through a quick edit and returned revision", async () => {
    const user = userEvent.setup();
    const structured = {
      methods: [{ id: "method-1", name: "Roast", steps: [{ id: "step-1", instruction: "Roast until tender", dependsOn: [], inputs: ["carrots"], outputs: ["roasted carrots"] }] }],
      groups: ["Dinner", "Make ahead"],
      requiredAppliances: ["Oven"],
      allergenEvidence: { peanuts: "Verified absent" },
      canonicalYield: "4", servingUnit: "bowls",
      ingredients: [{ id: "ingredient-1", name: "Carrots", amount: "500", unit: "g", preparation: "chopped" }],
    };
    const recipe = create(RecipeSchema, { id: "r1", name: "Lentil salad", notes: "Old note", originalText: "Original source excerpt", sourceUrl: "https://origin.example/recipe", sourceType: "url", revision: 1n, status: "draft", ...structured });
    const updated = create(RecipeSchema, { ...recipe, name: "Warm lentil salad", notes: "With herbs", revision: 2n });
    listRecipes.mockResolvedValue([recipe]);
    updateRecipe.mockResolvedValue(updated);
    renderMeals();
    await user.click(await screen.findByRole("button", { name: "Edit Lentil salad" }));
    await user.clear(screen.getByLabelText("Meal name"));
    await user.type(screen.getByLabelText("Meal name"), "Warm lentil salad");
    await user.clear(screen.getByLabelText("Notes or pasted text"));
    await user.type(screen.getByLabelText("Notes or pasted text"), "With herbs");
    await user.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "Warm lentil salad" })).toBeInTheDocument());
    expect(updateRecipe).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", id: "r1", expectedRevision: 1n, name: "Warm lentil salad", notes: "With herbs",
      originalText: "Original source excerpt", sourceUrl: "https://origin.example/recipe", sourceType: "url",
      methods: recipe.methods, groups: recipe.groups, requiredAppliances: recipe.requiredAppliances,
      allergenEvidence: recipe.allergenEvidence, canonicalYield: recipe.canonicalYield,
      servingUnit: recipe.servingUnit, ingredients: recipe.ingredients,
    }));
    expect(screen.getByText(/Revision 2/)).toBeInTheDocument();
    expect(screen.getByText(/Yield · 4 bowls/)).toBeInTheDocument();
    expect(screen.getByText("Dinner")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Edit Warm lentil salad" }));
    expect(screen.getByLabelText("Meal name")).toHaveValue("Warm lentil salad");
    expect(screen.getByLabelText("Notes or pasted text")).toHaveValue("With herbs");
    expect(screen.getByLabelText("Source URL (optional)")).toHaveValue("https://origin.example/recipe");
  });
  it("keeps referenced ingredients while allowing amount, unit, and evidence corrections", async () => {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, {
      id: "guided-soup", name: "Guided soup", revision: 1n, canonicalYield: "4",
      ingredients: [
        { id: "lentils", name: "Lentils", amount: "1.5", unit: "cups", catalogRevisionId: "missing-food", catalogRevision: 2n },
        { id: "parsley", name: "Parsley" },
      ],
      methods: [{ id: "simmer", name: "Simmer", steps: [{ id: "first", instruction: "Simmer lentils", inputs: ["lentils"] }] }],
    });
    listRecipes.mockResolvedValue([recipe]);
    updateRecipe.mockResolvedValue(create(RecipeSchema, { ...recipe, revision: 2n }));
    renderMeals();
    await user.click(await screen.findByRole("button", { name: "Edit Guided soup" }));
    const lentils = within(screen.getByRole("group", { name: "Ingredient 1" }));
    expect(lentils.getByRole("button", { name: "Remove ingredient 1" })).toBeDisabled();
    expect(lentils.getByRole("option", { name: "Pinned source unavailable" })).toBeInTheDocument();
    await user.clear(lentils.getByLabelText(i18n.t(strings.capture.amount)));
    await user.type(lentils.getByLabelText(i18n.t(strings.capture.amount)), "300");
    await user.clear(lentils.getByLabelText(i18n.t(strings.capture.unit)));
    await user.type(lentils.getByLabelText(i18n.t(strings.capture.unit)), "g");
    await user.selectOptions(lentils.getByLabelText(i18n.t(strings.capture.nutritionSource)), "");
    await user.click(screen.getByRole("button", { name: "Remove ingredient 2" }));
    expect(screen.queryByRole("group", { name: "Ingredient 2" })).not.toBeInTheDocument();
    await user.clear(screen.getByRole("textbox", { name: `${i18n.t(strings.capture.yield)} ${i18n.t(strings.capture.optional)}` }));
    await user.type(screen.getByRole("textbox", { name: `${i18n.t(strings.capture.yield)} ${i18n.t(strings.capture.optional)}` }), "3");
    await user.click(screen.getByRole("button", { name: "Save changes" }));
    expect(updateRecipe).toHaveBeenCalledWith(expect.objectContaining({
      id: recipe.id, canonicalYield: "3", methods: recipe.methods,
      ingredients: [expect.objectContaining({ id: "lentils", amount: "300", unit: "g", catalogRevisionId: "", catalogRevision: 0n })],
    }));
    await user.click(await screen.findByRole("button", { name: "Edit Guided soup" }));
    await user.click(screen.getByRole("button", { name: "Cancel edit" }));
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("");
  });
  it("searches saved meals across names, notes, and source URLs", async () => { const user = userEvent.setup(); listRecipes.mockResolvedValue([create(RecipeSchema, { id: "r1", name: "Lentil salad", notes: "Fresh mint", revision: 1n }), create(RecipeSchema, { id: "r2", name: "Bean soup", notes: "Smoky paprika", sourceUrl: "https://meals.example/soup", revision: 1n })]); renderMeals(); await screen.findAllByRole("link", { name: /Open recipe/ }); const search = screen.getByRole("searchbox"); await user.type(search, "Lentil"); expect(screen.getByRole("heading", { name: "Lentil salad" })).toBeInTheDocument(); expect(screen.queryByRole("heading", { name: "Bean soup" })).not.toBeInTheDocument(); await user.clear(search); await user.type(search, "MINT"); expect(screen.getByRole("heading", { name: "Lentil salad" })).toBeInTheDocument(); await user.clear(search); await user.type(search, "meals.example"); expect(screen.getByRole("heading", { name: "Bean soup" })).toBeInTheDocument(); await user.clear(search); await user.type(search, "nothing here"); expect(screen.getByRole("status")).toHaveTextContent("No saved meals match"); });
  it("retains the draft when the save fails", async () => { const user = userEvent.setup(); createRecipe.mockRejectedValue(new Error("offline")); renderMeals(); await user.type(screen.getByLabelText("Meal name"), "Keep me"); await user.click(screen.getByRole("button", { name: "Save draft" })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("offline")); expect(screen.getByDisplayValue("Keep me")).toBeInTheDocument(); });
  it("reviews and saves routine meal drafts without changing the pasted source or inventing amounts", async () => {
    const user = userEvent.setup();
    const source = "Breakfast (daily): smoothie\nLunch (weekdays): tofu meal\nSupplement: product and dose not recorded";
    const breakfast = create(RecipeSchema, { id: "r-breakfast", name: "My smoothie", revision: 1n, status: "draft" });
    const lunch = create(RecipeSchema, { id: "r-lunch", name: "tofu meal", revision: 1n, status: "draft" });
    createRecipe.mockResolvedValueOnce(breakfast).mockResolvedValueOnce(lunch);
    listRecipes.mockResolvedValueOnce([]).mockResolvedValueOnce([breakfast, lunch]);
    renderMeals();
    await user.type(screen.getByLabelText("Your rough routine"), source);
    await user.click(screen.getByRole("button", { name: "Review routine" }));
    expect(screen.getByTestId("routine-source-preserved").textContent).toBe(source);
    expect(screen.getByText(/Foods explicitly mentioned: smoothie/)).toBeInTheDocument();
    expect(screen.getByText(/product and dose unknown/)).toBeInTheDocument();
    expect(screen.getAllByText(/quantity and basis/).length).toBeGreaterThanOrEqual(2);
    await user.clear(screen.getByLabelText("Breakfast · daily"));
    await user.type(screen.getByLabelText("Breakfast · daily"), "My smoothie");
    await user.click(screen.getByRole("button", { name: "Save reviewed meal drafts" }));
    await waitFor(() => expect(screen.getByRole("link", { name: "My smoothie · revision 1" })).toBeInTheDocument());
    expect(createRecipe).toHaveBeenNthCalledWith(1, expect.objectContaining({ name: "My smoothie", originalText: source, notes: source }));
    expect(createRecipe).toHaveBeenNthCalledWith(2, expect.objectContaining({ name: "tofu meal", originalText: source, notes: source }));
  });
});

describe("Meals collection organization", () => {
  beforeEach(() => { vi.clearAllMocks(); });
  it("searches truthful ingredient and saved group fields and filters drafts", async () => {
    const user = userEvent.setup();
    listRecipes.mockResolvedValue([
      create(RecipeSchema, { id: "r1", name: "Weeknight bowl", ingredients: [{ name: "Chickpeas" }], groups: ["Dinner"], status: "draft", revision: 1n }),
      create(RecipeSchema, { id: "r2", name: "Saved soup", status: "ready", revision: 1n }),
    ]);
    renderMeals();
    await screen.findByRole("heading", { name: "Weeknight bowl" });
    expect(screen.getByRole("list")).toHaveClass("meals-grid");
    await user.type(screen.getByRole("searchbox"), "chickpeas");
    expect(screen.getByRole("heading", { name: "Weeknight bowl" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Saved soup" })).not.toBeInTheDocument();
    await user.clear(screen.getByRole("searchbox"));
    await user.click(screen.getByRole("button", { name: "Drafts" }));
    expect(screen.getByRole("heading", { name: "Weeknight bowl" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Saved soup" })).not.toBeInTheDocument();
    expect(screen.queryByText(/minutes|kcal|favorite/i)).not.toBeInTheDocument();
  });
});


describe("Meals export", () => {
  beforeEach(() => { vi.clearAllMocks(); });
  it("requests and downloads the selected saved recipe PDF", async () => {
    const user = userEvent.setup();
    listRecipes.mockResolvedValue([create(RecipeSchema, { id: "r-export", name: "Saved soup", revision: 3n })]);
    exportRecipePDF.mockResolvedValue({ content: [37, 80, 68, 70], filename: "saved-soup.pdf" });
    const createObjectURL = vi.fn(() => "blob:recipe-pdf");
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, "createObjectURL", { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    renderMeals();
    await user.click(await screen.findByRole("button", { name: "Download PDF for Saved soup" }));
    await waitFor(() => expect(exportRecipePDF).toHaveBeenCalledWith({ workspaceId: "w1", recipeId: "r-export" }));
    expect(createObjectURL).toHaveBeenCalled();
    expect(click).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:recipe-pdf");
    delete (URL as unknown as { createObjectURL?: unknown }).createObjectURL;
    delete (URL as unknown as { revokeObjectURL?: unknown }).revokeObjectURL;
    click.mockRestore();
  });
});


describe("Optional meal capture", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.clearAllMocks();
    getCaptureCapabilities.mockResolvedValue({});
    listRecipes.mockResolvedValue([]);
  });

  it("keeps a model suggestion out of the draft until the user applies it", async () => {
    const user = userEvent.setup();
    getCaptureCapabilities.mockResolvedValue({ assistance: { state: "configured" } });
    extractMeal.mockResolvedValue({ name: "Tofu bowl", ingredients: [{ sourceLine: "200 g tofu" }, { sourceLine: "cilantro" }], questions: ["How many servings?"], sourceId: "fixture", schemaVersion: 1 });
    createRecipe.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 1n, name: "Tofu bowl" }));
    const source = "Tofu bowl\n200 g tofu\ncilantro";
    renderMeals();
    await user.type(await screen.findByLabelText("Notes or pasted text"), source);
    await user.click(await screen.findByRole("button", { name: "Suggest from notes" }));
    expect(await screen.findByText("How many servings?")).toBeInTheDocument();
    expect(screen.getByLabelText("Meal name")).toHaveValue("");
    expect(screen.queryByRole("group", { name: "Ingredient 1" })).not.toBeInTheDocument();
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: "cilantro" }));
    await user.click(screen.getByRole("button", { name: "Use selected in draft" }));
    expect(screen.getByLabelText("Meal name")).toHaveValue("Tofu bowl");
    expect(screen.getByLabelText("Name", { exact: true })).toHaveValue("tofu");
    expect(screen.getByLabelText("Amount", { exact: true })).toHaveValue("200");
    expect(createRecipe).not.toHaveBeenCalled();

    await user.type(screen.getByLabelText("Notes or pasted text"), "{enter}Serve warm");
    await user.click(screen.getByRole("button", { name: "Save draft" }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({
      originalText: source, sourceType: "local_assisted",
      ingredients: [expect.objectContaining({ name: "tofu", amount: "200", unit: "g" })],
    }));
  });

  it("lets the user review a USDA food, save it, and pin the reviewed revision", async () => {
    const user = userEvent.setup();
    getCaptureCapabilities.mockResolvedValue({ nutrition: { state: "configured" } });
    searchFoods.mockResolvedValue({ matches: [{ sourceId: "123", name: "Cooked lentils", dataType: "Foundation" }] });
    const revision = create(CatalogRevisionSchema, {
      id: "food-lentils", revision: 1n, name: "Cooked lentils", servingQuantity: "100", servingUnit: "g",
      sourceRef: "https://fdc.nal.usda.gov/food-details/123/nutrients",
      nutrients: [{ nutrientId: "protein", amount: "9", unit: "g", evidence: "source" }],
    });
    reviewFood.mockResolvedValue({ reviewId: "fixture", candidate: revision, warnings: ["Missing nutrients remain unknown."], dataType: "Foundation" });
    saveFood.mockResolvedValue({ revision });
    createRecipe.mockResolvedValue(create(RecipeSchema, { id: "r2", revision: 1n, name: "Lentil bowl" }));
    renderMeals();

    await user.click(await screen.findByText("FoodData Central"));
    await user.type(await screen.findByLabelText("Food or product name"), "lentils");
    await user.click(screen.getByRole("button", { name: "Search USDA" }));
    await user.click(await screen.findByRole("button", { name: "Review Cooked lentils (FDC 123)" }));
    expect(await screen.findByText("Nutrients per 100 g")).toBeInTheDocument();
    expect(screen.getByText("9 g")).toBeInTheDocument();
    expect(saveFood).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Save to food catalog" }));
    expect(await screen.findByText(/Saved Cooked lentils/)).toBeInTheDocument();
    expect(saveFood).toHaveBeenCalledWith("w1", "fixture");

    await user.type(screen.getByLabelText("Meal name"), "Lentil bowl");
    await user.click(screen.getByRole("button", { name: "Add ingredient" }));
    await user.type(screen.getByLabelText("Name", { exact: true }), "Lentils");
    await user.selectOptions(screen.getByLabelText("Nutrition source"), "food-lentils:1");
    await user.click(screen.getByRole("button", { name: "Save draft" }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({
      ingredients: [expect.objectContaining({ catalogRevisionId: "food-lentils", catalogRevision: 1n })],
    }));
  });

  it("recovers from USDA search, missing evidence, and save failures without changing the draft", async () => {
    const user = userEvent.setup();
    getCaptureCapabilities.mockResolvedValue({ nutrition: { state: "configured" } });
    searchFoods.mockRejectedValueOnce(new Error("Provider rate limit")).mockResolvedValueOnce({ matches: [] }).mockResolvedValueOnce({
      matches: [{ sourceId: "123", name: "Cooked lentils", dataType: "Foundation" }],
    });
    const revision = create(CatalogRevisionSchema, {
      id: "food-lentils", revision: 1n, name: "Cooked lentils", servingQuantity: "100", servingUnit: "g",
      nutrients: [{ nutrientId: "protein", amount: "9", unit: "g", evidence: "source" }],
    });
    reviewFood.mockResolvedValueOnce({}).mockResolvedValueOnce({ reviewId: "review-1", candidate: revision, warnings: [] });
    saveFood.mockRejectedValueOnce(new Error("Catalog temporarily unavailable"));
    renderMeals();
    await user.type(await screen.findByRole("textbox", { name: "Meal name" }), "Weeknight bowl");
    await user.click(await screen.findByText(i18n.t(strings.capture.fdcTitle)));
    await user.type(await screen.findByLabelText(i18n.t(strings.capture.foodName)), "lentils");
    const search = screen.getByRole("button", { name: "Search USDA" });
    await user.click(search);
    expect(await screen.findByRole("alert")).toHaveTextContent("Provider rate limit");
    await user.click(search);
    expect(await screen.findByText(i18n.t(strings.capture.noMatches))).toBeInTheDocument();
    await user.click(search);
    await user.click(await screen.findByRole("button", { name: "Review Cooked lentils (FDC 123)" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("No nutrient evidence was returned.");
    await user.click(screen.getByRole("button", { name: "Review Cooked lentils (FDC 123)" }));
    await user.click(await screen.findByRole("button", { name: "Save to food catalog" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Catalog temporarily unavailable");
    await user.click(screen.getByRole("button", { name: "Back to results" }));
    expect(screen.getByRole("button", { name: "Review Cooked lentils (FDC 123)" })).toBeEnabled();
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("Weeknight bowl");
    expect(createRecipe).not.toHaveBeenCalled();
  });

  it("ignores late assisted suggestions after notes change and requires an explicit title choice", async () => {
    const user = userEvent.setup();
    const delayed = {
      name: "Old meal", ingredients: [{ sourceLine: "100 g old beans" }], questions: [], sourceId: "old", schemaVersion: 1,
    };
    let deliver: ((proposal: typeof delayed) => void) | undefined;
    getCaptureCapabilities.mockResolvedValue({ assistance: { state: "configured" } });
    extractMeal.mockImplementationOnce(() => new Promise((resolve) => { deliver = resolve; }))
      .mockResolvedValueOnce({ ...delayed, schemaVersion: 0 })
      .mockResolvedValueOnce({ ...delayed, name: "", ingredients: [], sourceId: "new" })
      .mockResolvedValueOnce({ ...delayed, name: "New meals", ingredients: [{ sourceLine: "New beans" }], sourceId: "new" });
    renderMeals();
    const title = await screen.findByRole("textbox", { name: "Meal name" });
    const notes = screen.getByRole("textbox", { name: "Notes or pasted text" });
    await user.type(title, "Keep my title");
    await user.type(notes, "Old meal\n100 g old beans");
    await user.click(await screen.findByRole("button", { name: "Suggest from notes" }));
    await user.clear(notes);
    await user.type(notes, "New meals\nNew beans");
    await act(() => { deliver?.(delayed); return Promise.resolve(); });
    expect(extractMeal.mock.calls[0]?.[2].aborted).toBe(true);
    expect(screen.queryByText("Old meal")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Suggest from notes" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("This meal proposal could not be reviewed.");
    await user.click(screen.getByRole("button", { name: "Suggest from notes" }));
    expect(await screen.findByText(i18n.t(strings.capture.noDetails))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Use selected in draft" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    await user.click(screen.getByRole("button", { name: "Suggest from notes" }));
    const choice = await screen.findByRole("checkbox", { name: "Use title “New meals”" });
    expect(choice).not.toBeChecked();
    await user.click(choice);
    await user.click(screen.getByRole("button", { name: "Use selected in draft" }));
    expect(title).toHaveValue("New meals");
  });
});

describe("Recipe source imports", () => {
  const url = "https://cook.example/lentil-soup";
  const staged = { id: "import-a", attempts: 0, state: "queued", sourceName: url, sourceKind: "url", instructions: [] };
  const ready = {
    ...staged, attempts: 1, state: "waiting_for_review", originalText: "Exact sourced recipe text",
    proposal: { name: "Lentil soup", ingredients: [{ sourceLine: "1.5 cups lentils" }, { sourceLine: "a handful of parsley" }], questions: [] },
    instructions: ["Simmer until tender.", "Sprinkle with parsley."],
  };

  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.clearAllMocks();
    localStorage.clear();
    listRecipes.mockResolvedValue([]);
    getCaptureCapabilities.mockResolvedValue({});
    stageMealImport.mockResolvedValue(staged);
    runMealImport.mockResolvedValue(ready);
    getMealImport.mockResolvedValue(ready);
  });

  it("reopens a durable link proposal, preserves current edits and saves only reviewed details", async () => {
    const user = userEvent.setup();
    createRecipe.mockResolvedValue(create(RecipeSchema, { id: "reviewed-soup", name: "My soup", revision: 1n }));
    const app = renderMeals();
    await user.type(await screen.findByRole("textbox", { name: "Source URL (optional)" }), url);
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.click(screen.getByRole("button", { name: "Read source URL" }));
    expect(await screen.findByRole("group", { name: "Review imported details" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("");
    expect(createRecipe).not.toHaveBeenCalled();
    expect(stageMealImport).toHaveBeenCalledWith("w1", { case: "url", value: url }, expect.any(AbortSignal));
    expect(runMealImport).toHaveBeenCalledWith("w1", "import-a", 0, expect.any(AbortSignal));
    app.unmount();

    renderMeals();
    const review = await screen.findByRole("group", { name: "Review imported details" });
    expect(getMealImport).toHaveBeenCalledWith("w1", "import-a", expect.any(AbortSignal));
    await user.type(screen.getByRole("textbox", { name: "Meal name" }), "My soup");
    expect(within(review).getByRole("checkbox", { name: "Use title “Lentil soup”" })).not.toBeChecked();
    await user.click(within(review).getByRole("checkbox", { name: "Add these directions as a cooking method" }));
    await user.click(within(review).getByRole("button", { name: "Use selected in draft" }));
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("My soup");
    expect(screen.getByRole("textbox", { name: "Source URL (optional)" })).toHaveValue(url);
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Save draft" }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({
      name: "My soup", sourceUrl: url, sourceType: "url", originalText: "Exact sourced recipe text",
      ingredients: [expect.objectContaining({ name: "lentils", amount: "1.5", unit: "cups" }), expect.objectContaining({ name: "a handful of parsley", amount: "", unit: "" })],
      methods: [expect.objectContaining({ steps: [expect.objectContaining({ instruction: "Simmer until tender." }), expect.objectContaining({ instruction: "Sprinkle with parsley.", dependsOn: ["imported-step-1"] })] })],
    }));
    await waitFor(() => expect(localStorage.getItem("nooch:meal-import:w1")).toBeNull());
  });

  it("can save the original URL when reading fails", async () => {
    const user = userEvent.setup();
    runMealImport.mockResolvedValue({ ...staged, attempts: 1, state: "failed", errorCode: "blocked_url" });
    createRecipe.mockResolvedValue(create(RecipeSchema, { id: "saved-link", name: "Untitled recipe", revision: 1n }));
    renderMeals();
    await user.type(await screen.findByRole("textbox", { name: "Source URL (optional)" }), url);
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.click(screen.getByRole("button", { name: "Read source URL" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Keep the link or enter the details by hand.");
    expect(screen.getByRole("button", { name: "Retry import" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Save draft" }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({ name: "Untitled recipe", sourceUrl: url, sourceType: "url", ingredients: [] }));
  });

  it("stages a selected text attachment and leaves its structure pending review", async () => {
    const user = userEvent.setup();
    const originalText = "# Lentil soup\n\n## Ingredients\n- 1.5 cups lentils\n";
    const bytes = new TextEncoder().encode(originalText);
    const file = new File([bytes], "soup.md", { type: "text/markdown" });
    Object.defineProperty(file, "arrayBuffer", { value: () => Promise.resolve(bytes.buffer) });
    const attachment = { ...staged, sourceName: file.name, sourceKind: "attachment", originalText };
    stageMealImport.mockResolvedValue(attachment);
    runMealImport.mockResolvedValue({ ...ready, sourceName: file.name, sourceKind: "attachment", originalText });
    renderMeals();
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.upload(screen.getByLabelText(i18n.t(strings.capture.sourceImport.attachment)), file);
    const review = await screen.findByRole("group", { name: "Review imported details" });
    await user.click(within(review).getByText(i18n.t(strings.capture.sourceImport.original)));
    expect(within(review).getByText(/# Lentil soup/).textContent).toBe(originalText);
    expect(stageMealImport).toHaveBeenCalledTimes(1);
    expect(stageMealImport).toHaveBeenCalledWith("w1", { case: "attachment", value: expect.objectContaining({ filename: file.name }) }, expect.any(AbortSignal));
    const transmitted = stageMealImport.mock.calls[0]?.[1].value.content as Uint8Array;
    expect(Array.from(transmitted)).toEqual(Array.from(bytes));
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("");
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(within(review).getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("Lentil soup");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.detach) }));
    expect(screen.getByRole("textbox", { name: "Meal name" })).toHaveValue("Lentil soup");
    expect(screen.getByRole("group", { name: i18n.t(strings.capture.ingredientNumber, { number: 1 }) })).toBeInTheDocument();
    expect(createRecipe).not.toHaveBeenCalled();
  });
});
