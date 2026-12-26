import { beforeEach, describe, expect, it, vi } from "vitest";
import { webcrypto } from "node:crypto";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { Route, Routes } from "react-router-dom";
import { renderWithProviders } from "../../test-utils";
import { requireArrayItem, requireInstanceOf } from "../../test-utils/assertions";
import { CatalogRevisionSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";

const listRecipes = vi.hoisted(() => vi.fn());
const createRecipe = vi.hoisted(() => vi.fn());
const updateRecipe = vi.hoisted(() => vi.fn());
const setRecipeFavorite = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn().mockResolvedValue({ draft: { occurrences: [] } }));
vi.mock("../../api/planning", () => ({ getPlan }));
const setRecipeArchived = vi.hoisted(() => vi.fn());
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
const ensureWorkspace = vi.hoisted(() => vi.fn().mockResolvedValue({ id: "w1" }));
vi.mock("../../api/capture", () => ({ getCaptureCapabilities, extractMeal, searchFoods, reviewFood, saveFood, stageMealImport, getMealImport, runMealImport, cancelMealImport }));
vi.mock("../../api/catalog", () => ({ listCatalogRevisions: vi.fn().mockResolvedValue([]) }));
vi.mock("../../api/recipes", () => ({ listRecipes, createRecipe, updateRecipe, getRecipeRevision, setRecipeArchived, setRecipeFavorite }));
vi.mock("../../api/cooking", () => ({ listCookingSessions: vi.fn().mockResolvedValue([]) }));
vi.mock("../../api/portability", () => ({ exportRecipePDF }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace }));
import { MealsPage } from "./MealsPage";
import { RecipeDetailPage } from "../recipe/RecipeDetailPage";

const sourceUrlLabel = () => [i18n.t(strings.meals.sourceUrl), i18n.t(strings.capture.optional)].join(" ");
const renderMeals = (entry = "/meals") => renderWithProviders(<MealsPage />, { initialEntries: [entry] });
const openCardMenu = async (user: ReturnType<typeof userEvent.setup>, name: string) => {
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.meals.recipeTools, { name }) }));
};

beforeEach(async () => { await i18n.changeLanguage("en"); });

describe("MealsPage", () => {
  beforeEach(() => { vi.clearAllMocks(); ensureWorkspace.mockResolvedValue({ id: "w1" }); listRecipes.mockResolvedValue([]); });
  it("marks only the recipes supplied with the starter collection", async () => {
    listRecipes.mockResolvedValue([
      create(RecipeSchema, { id: "sample", name: "Lemon salmon plate", sourceType: "starter", revision: 1n }),
      create(RecipeSchema, { id: "own", name: "Lemon salmon plate", sourceType: "manual", revision: 1n }),
    ]);
    renderMeals();
    expect(await screen.findByText(i18n.t(strings.meals.starterRecipe))).toBeInTheDocument();
  });
  it("offers Explore in meal tools", async () => { const user = userEvent.setup(); renderMeals(); await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.tools) })); expect(await screen.findByRole("menuitem", { name: i18n.t(strings.meals.exploreMeals) })).toBeVisible(); });
  it("opens capture tasks from the collection without placing their forms after the results", async () => {
    const user = userEvent.setup();
    renderMeals();
    await screen.findByText(i18n.t(strings.meals.emptyTitle));
    expect(screen.queryByRole("form", { name: i18n.t(strings.meals.captureForm) })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(i18n.t(strings.meals.routineInput))).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.tools) }));
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.routineTitle) }));
    expect(screen.getByLabelText(i18n.t(strings.meals.routineInput))).toBeVisible();
    await user.click(screen.getByRole("link", { name: i18n.t(strings.actions.cancel) }));
    await waitFor(() => expect(screen.getByRole("heading", { name: i18n.t(strings.meals.collectionTitle) })).toHaveFocus());
    await user.click(screen.getByRole("link", { name: i18n.t(strings.meals.addMeal) }));
    expect(await screen.findByRole("form", { name: i18n.t(strings.meals.captureForm) })).toBeVisible();
  });
  it("moves a recipe to Archived and restores it without changing its pinned route", async () => {
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, { id: "soup", name: "Red lentil soup", status: "ready", revision: 2n });
    const archived = create(RecipeSchema, { ...recipe, archived: true });
    listRecipes.mockResolvedValue([recipe]);
    setRecipeArchived.mockResolvedValueOnce(archived).mockResolvedValueOnce(recipe);
    renderMeals();

    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.archiveRecipe, { name: recipe.name }) }));
    await screen.findByText(i18n.t(strings.meals.archiveSuccess, { name: recipe.name }));
    expect(screen.queryByRole("heading", { name: recipe.name })).not.toBeInTheDocument();
    expect(setRecipeArchived).toHaveBeenCalledWith("w1", recipe, true);

    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterArchived) }));
    expect(screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) })).toHaveAttribute("href", expect.stringContaining("/recipes/soup/revisions/2"));
    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.restoreRecipe, { name: recipe.name }) }));
    await screen.findByText(i18n.t(strings.meals.restoreSuccess, { name: recipe.name }));
    expect(setRecipeArchived).toHaveBeenCalledWith("w1", archived, false);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterAll) }));
    expect(screen.getByRole("heading", { name: recipe.name })).toBeVisible();
  });
  it("keeps the selected recipe and its filter when archiving fails, then clears the saved selection on retry", async () => {
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, { id: "soup", name: "Red lentil soup", status: "ready", favorite: true, revision: 2n });
    const archived = create(RecipeSchema, { ...recipe, archived: true });
    listRecipes.mockResolvedValue([recipe]);
    setRecipeArchived.mockRejectedValueOnce(new Error("revision conflict")).mockResolvedValueOnce(archived);
    renderMeals("/meals?status=favorites&q=lentil&selected=soup");

    await openCardMenu(user, recipe.name);
    const archive = screen.getByRole("menuitem", { name: i18n.t(strings.meals.archiveRecipe, { name: recipe.name }) });
    await user.click(archive);
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.meals.archiveError));
    expect(screen.getByText(i18n.t(strings.capture.revisionSaved))).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: recipe.name })).toBeVisible();
    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.archiveRecipe, { name: recipe.name }) }));
    expect(await screen.findByText(i18n.t(strings.meals.archiveSuccess, { name: recipe.name }))).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByText(i18n.t(strings.capture.revisionSaved))).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: recipe.name })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: i18n.t(strings.meals.collectionTitle) })).toHaveFocus();
    expect(screen.getByRole("searchbox")).toHaveValue("lentil");
    expect(screen.getByRole("button", { name: i18n.t(strings.explore.filter.favorites) })).toHaveAttribute("aria-pressed", "true");
  });
  it("opens an archived draft in the archive even when an old saved-meal link selects it", async () => {
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, { id: "soup", name: "Red lentil soup", status: "draft", archived: true });
    listRecipes.mockResolvedValue([recipe]);
    renderMeals("/meals?selected=soup");

    expect(await screen.findByText(i18n.t(strings.meals.noFilterResults))).toBeVisible();
    expect(screen.queryByRole("button", { name: i18n.t(strings.meals.editRecipe, { name: recipe.name }) })).not.toBeInTheDocument();
    expect(screen.queryByText(i18n.t(strings.capture.draftSaved))).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterArchived) }));
    expect(screen.getByRole("heading", { name: recipe.name })).toBeVisible();
    await openCardMenu(user, recipe.name);
    expect(screen.getByRole("menuitem", { name: i18n.t(strings.meals.restoreRecipe, { name: recipe.name }) })).toBeEnabled();
  });
  it("restores the saved-draft search and filter from a pinned recipe’s Meals return link", async () => {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    const draft = create(RecipeSchema, {
      id: "pantry-draft", name: "Sunday pantry dinner draft", status: "draft", revision: 3n,
      notes: "Roast what remains and fill in measurements later.",
    });
    listRecipes.mockResolvedValue([
      draft,
      create(RecipeSchema, { id: "pantry-archived", name: "Sunday pantry casserole", archived: true, revision: 1n }),
      create(RecipeSchema, { id: "other-draft", name: "Winter oats", status: "draft", revision: 1n }),
    ]);
    getRecipeRevision.mockResolvedValue(draft);
    renderWithProviders(<Routes>
      <Route path="/meals" element={<MealsPage />} />
      <Route path="/recipes/:id/revisions/:revision" element={<RecipeDetailPage />} />
    </Routes>, { routerEntries: ["/meals?workspace=fixture"] });

    await screen.findByRole("heading", { name: draft.name });
    await user.type(screen.getByRole("searchbox", { name: i18n.t(strings.meals.searchLabel) }), "Sunday pantry");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterDrafts) }));
    const open = screen.getByRole("link", { name: i18n.t(strings.meals.openRecipe) });
    const pinnedPath = new URL(open.getAttribute("href") ?? "", "https://nooch.example");
    expect(pinnedPath.searchParams.get("workspace")).toBe("fixture");
    await user.click(open);
    await screen.findByRole("heading", { level: 1, name: draft.name });
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", draft.id, 3n);
    await user.click(screen.getByRole("tab", { name: i18n.t(strings.recipe.notes) }));
    expect(screen.getByText(draft.notes)).toBeVisible();

    const back = screen.getByRole("link", { name: i18n.t(strings.layout.nav.meals) });
    expect(back).toHaveAttribute("href", "/meals?workspace=fixture&q=Sunday+pantry&status=drafts");
    await user.click(back);
    expect(screen.getByRole("searchbox", { name: i18n.t(strings.meals.searchLabel) })).toHaveValue("Sunday pantry");
    expect(screen.getByRole("button", { name: i18n.t(strings.meals.filterDrafts) })).toHaveAttribute("aria-pressed", "true");
    expect(await screen.findByRole("heading", { name: draft.name })).toBeVisible();
    expect(screen.getByText(draft.notes)).toBeVisible();
    expect(screen.queryByRole("heading", { name: /Sunday pantry casserole|Winter oats/ })).not.toBeInTheDocument();
  });
  it("keeps an empty collection honest", async () => { renderMeals(); await waitFor(() => expect(screen.getByText(i18n.t(strings.meals.emptyTitle))).toBeInTheDocument()); expect(screen.queryByText(/^0 kcal$/)).not.toBeInTheDocument(); });
  it("persists and focuses a name-only draft before it has a canonical revision", async () => {
    const user = userEvent.setup();
    const draft = create(RecipeSchema, { id: "draft-1", name: "Lentil salad", status: "draft" });
    createRecipe.mockResolvedValue(draft);
    renderMeals("/meals#meal-name");
    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealName)), draft.name);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
    await waitFor(() => expect(screen.getByRole("heading", { name: draft.name })).toHaveFocus());
    expect(screen.getByText(i18n.t(strings.meals.noIngredients))).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: i18n.t(strings.meals.openRecipe) })).not.toBeInTheDocument();
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({ saveDraft: true }));
  });
  it("reopens a saved draft outside the active filter and validates its cooking method before publishing", async () => {
    const user = userEvent.setup();
    const draft = create(RecipeSchema, {
      id: "draft-1", name: "Lentil salad", status: "draft",
      updatedAt: { seconds: 1730000000n, nanos: 0 },
    });
    listRecipes.mockResolvedValue([draft]);
    updateRecipe.mockResolvedValue(create(RecipeSchema, { ...draft, revision: 1n, status: "ready" }));
    renderMeals("/meals?status=favorites&selected=draft-1");

    await user.click(await screen.findByRole("button", { name: i18n.t(strings.meals.editRecipe, { name: draft.name }) }));
    expect(screen.getByText(i18n.t(strings.capture.revisionRequirements))).toBeVisible();
    await user.type(screen.getByLabelText(new RegExp(i18n.t(strings.capture.yield))), "2");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.addMethod) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.addStep) }));
    await user.type(screen.getByLabelText(i18n.t(strings.capture.stepTitle)), "Finish the salad");
    await user.type(screen.getByLabelText(i18n.t(strings.capture.instructions)), "Toss the lentils with lemon.");
    const minutes = screen.getByLabelText(i18n.t(strings.capture.activeMinutes));
    await user.type(minutes, "-1");
    await user.click(screen.getByLabelText(i18n.t(strings.capture.editStep, { name: "Finish the salad" })));
    expect(minutes).not.toBeVisible();

    const publish = screen.getByRole("button", { name: i18n.t(strings.capture.publishRevision, { revision: 1 }) });
    await user.click(publish);
    expect(minutes).toBeVisible();
    expect(updateRecipe).not.toHaveBeenCalled();
    await user.clear(minutes);
    await user.type(minutes, "1");
    await user.click(publish);

    expect(await screen.findByRole("link", { name: i18n.t(strings.capture.openRecipe) })).toHaveAttribute("href", expect.stringContaining("/recipes/draft-1/revisions/1"));
    expect(updateRecipe).toHaveBeenCalledWith(expect.objectContaining({
      id: draft.id, expectedRevision: 0n, draftUpdatedAt: draft.updatedAt, publishDraft: true, canonicalYield: "2",
      methods: [expect.objectContaining({ steps: [expect.objectContaining({ instruction: "Toss the lentils with lemon.", activeMinutes: 1 })] })],
    }));
  });
  it("preserves structured recipe evidence through a quick edit and returned revision", async () => {
    const user = userEvent.setup();
    const instruction = "Roast until tender";
    const structured = {
      methods: [{ id: "method-1", name: "Roast", steps: [{ id: "step-1", instruction, dependsOn: [], inputs: ["carrots"], outputs: ["roasted carrots"] }] }],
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
    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: recipe.name }) }));
    expect(screen.getByRole("heading", { level: 1, name: i18n.t(strings.capture.reviewRecipe) })).toHaveFocus();
    expect(screen.getByText(recipe.originalText)).toBeVisible();
    expect(screen.getByText(instruction, { selector: "p" })).toBeVisible();
    await user.click(screen.getByText(i18n.t(strings.capture.methodBatch), { selector: "summary" }));
    await user.type(screen.getByLabelText(i18n.t(strings.capture.methodCapacity)), "6");
    await user.click(screen.getByRole("checkbox", { name: i18n.t(strings.capture.methodLeftovers) }));
    await user.type(screen.getByLabelText(i18n.t(strings.capture.methodServingMinutes)), "0");
    await user.clear(screen.getByLabelText(i18n.t(strings.meals.mealName)));
    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealName)), "Warm lentil salad");
    await user.clear(screen.getByLabelText(i18n.t(strings.meals.mealNotes)));
    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealNotes)), "With herbs");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveChanges) }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "Warm lentil salad" })).toBeInTheDocument());
    expect(updateRecipe).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", id: "r1", expectedRevision: 1n, name: "Warm lentil salad", notes: "With herbs",
      originalText: "Original source excerpt", sourceUrl: "https://origin.example/recipe", sourceType: "url",
      methods: [{ ...recipe.methods[0], maxBatchServings: "6", batchable: true, reheatMinutes: 0 }],
      groups: recipe.groups, requiredAppliances: recipe.requiredAppliances,
      allergenEvidence: recipe.allergenEvidence, canonicalYield: recipe.canonicalYield,
      servingUnit: recipe.servingUnit, ingredients: recipe.ingredients,
    }));
    expect(screen.getByText(i18n.t(strings.recipe.revision, { revision: "2" }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.meals.yieldAmount, { amount: "4 bowls" }))).toBeInTheDocument();
    expect(within(screen.getByLabelText(i18n.t(strings.meals.recipeDetails))).getByText(/^Dinner$/)).toBeVisible();
    await openCardMenu(user, updated.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: updated.name }) }));
    expect(screen.getByLabelText(i18n.t(strings.meals.mealName))).toHaveValue("Warm lentil salad");
    expect(screen.getByLabelText(i18n.t(strings.meals.mealNotes))).toHaveValue("With herbs");
    expect(screen.getByLabelText(sourceUrlLabel())).toHaveValue("https://origin.example/recipe");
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
    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: recipe.name }) }));
    const lentils = within(screen.getByRole("group", { name: i18n.t(strings.capture.ingredientNumber, { number: 1 }) }));
    expect(lentils.getByRole("button", { name: i18n.t(strings.capture.removeIngredient, { number: 1 }) })).toBeDisabled();
    expect(lentils.getByRole("option", { name: i18n.t(strings.capture.missingSource) })).toBeInTheDocument();
    await user.clear(lentils.getByLabelText(i18n.t(strings.capture.amount)));
    await user.type(lentils.getByLabelText(i18n.t(strings.capture.amount)), "300");
    await user.clear(lentils.getByLabelText(i18n.t(strings.capture.unit)));
    await user.type(lentils.getByLabelText(i18n.t(strings.capture.unit)), "g");
    await user.selectOptions(lentils.getByLabelText(i18n.t(strings.capture.nutritionSource)), "");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.removeIngredient, { number: 2 }) }));
    expect(screen.queryByRole("group", { name: i18n.t(strings.capture.ingredientNumber, { number: 2 }) })).not.toBeInTheDocument();
    await user.clear(screen.getByRole("textbox", { name: `${i18n.t(strings.capture.yield)} ${i18n.t(strings.capture.optional)}` }));
    await user.type(screen.getByRole("textbox", { name: `${i18n.t(strings.capture.yield)} ${i18n.t(strings.capture.optional)}` }), "3");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveChanges) }));
    expect(updateRecipe).toHaveBeenCalledWith(expect.objectContaining({
      id: recipe.id, canonicalYield: "3", methods: recipe.methods,
      ingredients: [expect.objectContaining({ id: "lentils", amount: "300", unit: "g", catalogRevisionId: "", catalogRevision: 0n })],
    }));
    await openCardMenu(user, recipe.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: recipe.name }) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.cancelEdit) }));
    expect(screen.queryByRole("textbox", { name: i18n.t(strings.meals.mealName) })).not.toBeInTheDocument();
  });
  it("searches saved meals across names, notes, and source URLs", async () => { const user = userEvent.setup(); listRecipes.mockResolvedValue([create(RecipeSchema, { id: "r1", name: "Lentil salad", notes: "Fresh mint", revision: 1n }), create(RecipeSchema, { id: "r2", name: "Bean soup", notes: "Smoky paprika", sourceUrl: "https://meals.example/soup", revision: 1n })]); renderMeals(); await screen.findAllByRole("link", { name: i18n.t(strings.meals.openRecipe) }); const search = screen.getByRole("searchbox"); await user.type(search, "Lentil"); expect(screen.getByRole("heading", { name: "Lentil salad" })).toBeInTheDocument(); expect(screen.queryByRole("heading", { name: "Bean soup" })).not.toBeInTheDocument(); await user.clear(search); await user.type(search, "MINT"); expect(screen.getByRole("heading", { name: "Lentil salad" })).toBeInTheDocument(); await user.clear(search); await user.type(search, "meals.example"); expect(screen.getByRole("heading", { name: "Bean soup" })).toBeInTheDocument(); await user.clear(search); await user.type(search, "nothing here"); expect(screen.getByRole("status")).toHaveTextContent(i18n.t(strings.meals.noQueryResults, { query: "nothing here" })); });
  it("retains the draft when the save fails", async () => { const user = userEvent.setup(); createRecipe.mockRejectedValue(new Error("offline")); renderMeals("/meals#meal-name"); await user.type(screen.getByLabelText(i18n.t(strings.meals.mealName)), "Keep me"); await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("offline")); expect(screen.getByDisplayValue(/^Keep me$/)).toBeInTheDocument(); });
  it("reviews and saves routine meal drafts without changing the pasted source or inventing amounts", async () => {
    const user = userEvent.setup();
    const source = "Breakfast (daily): smoothie\nLunch (weekdays): tofu meal\nSupplement: product and dose not recorded";
    const breakfast = create(RecipeSchema, { id: "r-breakfast", name: "My smoothie", revision: 1n, status: "draft" });
    const lunch = create(RecipeSchema, { id: "r-lunch", name: "tofu meal", revision: 1n, status: "draft" });
    createRecipe.mockResolvedValueOnce(breakfast).mockResolvedValueOnce(lunch);
    listRecipes.mockResolvedValueOnce([]).mockResolvedValueOnce([breakfast, lunch]);
    renderMeals("/meals?routine=1");
    await user.type(screen.getByLabelText(i18n.t(strings.meals.routineInput)), source);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineReviewAction) }));
    expect(screen.getByTestId("routine-source-preserved").textContent).toBe(source);
    expect(screen.getByText(i18n.t(strings.meals.routineFoods, { foods: "smoothie" }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.meals.routineSupplementUnknown))).toBeInTheDocument();
    expect(screen.getAllByText(/quantity and basis/).length).toBeGreaterThanOrEqual(2);
    await user.clear(screen.getByLabelText(i18n.t(strings.meals.routineSlotRecurrence, { slot: "Breakfast", recurrence: "daily" })));
    await user.type(screen.getByLabelText(i18n.t(strings.meals.routineSlotRecurrence, { slot: "Breakfast", recurrence: "daily" })), "My smoothie");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineSave) }));
    await waitFor(() => expect(screen.getByRole("link", { name: i18n.t(strings.meals.routineDraftRevision, { name: "My smoothie", revision: "1" }) })).toBeInTheDocument());
    expect(createRecipe).toHaveBeenNthCalledWith(1, expect.objectContaining({ name: "My smoothie", originalText: source, notes: source }));
    expect(createRecipe).toHaveBeenNthCalledWith(2, expect.objectContaining({ name: "tofu meal", originalText: source, notes: source }));
  });
  it("shows a routine save failure and reuses keys when retrying a partially saved routine", async () => {
    const user = userEvent.setup();
    const breakfast = create(RecipeSchema, { id: "breakfast", name: "smoothie", revision: 1n });
    const lunch = create(RecipeSchema, { id: "lunch", name: "tofu", revision: 1n });
    createRecipe.mockResolvedValueOnce(breakfast).mockRejectedValueOnce(new Error("Connection lost"))
      .mockResolvedValueOnce(breakfast).mockResolvedValueOnce(lunch);
    listRecipes.mockResolvedValueOnce([]).mockResolvedValueOnce([breakfast, lunch]);
    renderMeals("/meals?routine=1");
    await user.type(screen.getByLabelText(i18n.t(strings.meals.routineInput)), "Breakfast: smoothie\nLunch: tofu");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineReviewAction) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineSave) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineSave) }));
    await waitFor(() => expect(createRecipe).toHaveBeenCalledTimes(4));
    expect(requireArrayItem(createRecipe.mock.calls, 0, "first save")[0].idempotencyKey).toBe(requireArrayItem(createRecipe.mock.calls, 2, "first retry")[0].idempotencyKey);
    expect(requireArrayItem(createRecipe.mock.calls, 1, "second save")[0].idempotencyKey).toBe(requireArrayItem(createRecipe.mock.calls, 3, "second retry")[0].idempotencyKey);
    expect(await screen.findByRole("link", { name: i18n.t(strings.meals.routineDraftRevision, { name: "tofu", revision: "1" }) })).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
  it("waits for the workspace before allowing a routine save", async () => {
    const user = userEvent.setup();
    let finishWorkspace!: (workspace: { id: string }) => void;
    ensureWorkspace.mockReturnValueOnce(new Promise((resolve) => { finishWorkspace = resolve; }));
    renderMeals("/meals?routine=1");
    await user.type(screen.getByLabelText(i18n.t(strings.meals.routineInput)), "Breakfast: smoothie");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineReviewAction) }));
    const save = screen.getByRole("button", { name: i18n.t(strings.meals.routineSave) });
    expect(save).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent(i18n.t(strings.meals.workspaceLoading));
    act(() => { finishWorkspace({ id: "w1" }); });
    await waitFor(() => expect(save).toBeEnabled());
  });
  it("retains retry keys across a page remount in the same browser session", async () => {
    vi.stubGlobal("crypto", webcrypto);
    sessionStorage.clear();
    try {
      const user = userEvent.setup();
      const breakfast = create(RecipeSchema, { id: "breakfast", name: "smoothie", revision: 1n });
      const lunch = create(RecipeSchema, { id: "lunch", name: "tofu", revision: 1n });
      createRecipe.mockResolvedValueOnce(breakfast).mockRejectedValueOnce(new Error("Connection lost"))
        .mockResolvedValueOnce(breakfast).mockResolvedValueOnce(lunch);
      listRecipes.mockResolvedValue([]);
      const first = renderMeals("/meals?routine=1");
      const enterRoutine = async () => {
        await user.type(screen.getByLabelText(i18n.t(strings.meals.routineInput)), "Breakfast: smoothie\nLunch: tofu");
        await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineReviewAction) }));
        await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.routineSave) }));
      };
      await enterRoutine();
      await screen.findByRole("alert");
      first.unmount();
      renderMeals("/meals?routine=1");
      await enterRoutine();
      await waitFor(() => expect(createRecipe).toHaveBeenCalledTimes(4));
      expect(requireArrayItem(createRecipe.mock.calls, 0, "first save")[0].idempotencyKey).toBe(requireArrayItem(createRecipe.mock.calls, 2, "first retry")[0].idempotencyKey);
      expect(requireArrayItem(createRecipe.mock.calls, 1, "second save")[0].idempotencyKey).toBe(requireArrayItem(createRecipe.mock.calls, 3, "second retry")[0].idempotencyKey);
    } finally {
      sessionStorage.clear();
      vi.unstubAllGlobals();
    }
  });
});

describe("Meals collection organization", () => {
  beforeEach(() => { vi.clearAllMocks(); });
  it("features repeated meals and filters by planned times and saved groups", async () => {
    const user = userEvent.setup();
    listRecipes.mockResolvedValue([
      create(RecipeSchema, { id: "oats", name: "Oats", revision: 1n }),
      create(RecipeSchema, { id: "soup", name: "Soup", revision: 1n, groups: ["Lunch"] }),
    ]);
    getPlan.mockImplementationOnce(({ fromDate, toDate }) => Promise.resolve({ draft: { occurrences: [
      { date: fromDate, recipeId: "oats", slotName: "breakfast" },
      { date: toDate, recipeId: "oats", slotName: "breakfast" },
    ] } }));
    renderMeals();
    const usuals = await screen.findByRole("region", { name: i18n.t(strings.meals.usuals) });
    expect(await within(usuals).findByText(i18n.t(strings.meals.weekCount, { count: 2 }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.meals.planSummary, { count: 1, saved: 2 }))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.firstMeal) }));
    expect(usuals).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Oats" })).toBeVisible();
    expect(screen.queryByRole("heading", { name: "Soup" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.setupWizard.mealLabels.lunch) }));
    expect(screen.getByRole("heading", { name: "Soup" })).toBeVisible();
    expect(screen.queryByRole("heading", { name: "Oats" })).not.toBeInTheDocument();
  });

  it("shows the saved favorite with its planned days and hides the row during search", async () => {
    const user = userEvent.setup();
    listRecipes.mockResolvedValue([create(RecipeSchema, { id: "soup", name: "Soup", revision: 1n })]);
    setRecipeFavorite.mockResolvedValueOnce(true);
    getPlan.mockImplementationOnce(({ fromDate }) => Promise.resolve({ draft: { occurrences: [{ date: fromDate, recipeId: "soup" }] } }));
    renderMeals();
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.explore.favorite) }));
    expect(setRecipeFavorite).toHaveBeenCalledWith("w1", "soup", true);
    const row = await screen.findByRole("region", { name: i18n.t(strings.meals.usuals) });
    await waitFor(() => expect(row.querySelectorAll("[data-planned=true]")).toHaveLength(1));
    expect(row.querySelectorAll("[data-planned=false]")).toHaveLength(6);
    await user.type(screen.getByRole("searchbox"), "Soup");
    expect(row).not.toBeInTheDocument();
  });
  it("searches truthful ingredient and saved group fields and filters drafts and personal favorites", async () => {
    const user = userEvent.setup();
    listRecipes.mockResolvedValue([
      create(RecipeSchema, { id: "r1", name: "Weeknight bowl", ingredients: [{ name: "Chickpeas" }], groups: ["Dinner"], status: "draft", revision: 1n }),
      create(RecipeSchema, { id: "r2", name: "Saved soup", status: "ready", revision: 1n, favorite: true }),
    ]);
    renderMeals();
    await screen.findByRole("heading", { name: "Weeknight bowl" });
    expect(screen.getAllByRole("list").every((list) => list.classList.contains("meals-grid"))).toBe(true);
    await user.type(screen.getByRole("searchbox"), "chickpeas");
    expect(screen.getByRole("heading", { name: "Weeknight bowl" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Saved soup" })).not.toBeInTheDocument();
    await user.clear(screen.getByRole("searchbox"));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterDrafts) }));
    expect(screen.getByRole("heading", { name: "Weeknight bowl" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Saved soup" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.filter.favorites) }));
    expect(screen.getByRole("heading", { name: "Saved soup" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Weeknight bowl" })).not.toBeInTheDocument();
    expect(screen.queryByText(/minutes|kcal/i)).not.toBeInTheDocument();
  });
  it("keeps archived drafts and favorites out of active filters and searches inside Archived", async () => {
    const user = userEvent.setup();
    const [draft, favorite, archived, otherArchived] = [
      create(RecipeSchema, { id: "1", name: "Lentil draft", status: "draft" }),
      create(RecipeSchema, { id: "2", name: "Lentil favorite", status: "ready", favorite: true, revision: 1n }),
      create(RecipeSchema, { id: "3", name: "Lentil archive", status: "draft", favorite: true, archived: true, revision: 1n }),
      create(RecipeSchema, { id: "4", name: "Archived oats", status: "ready", archived: true, revision: 1n }),
    ];
    listRecipes.mockResolvedValue([draft, favorite, archived, otherArchived]);
    renderMeals("/meals?q=lentil");
    const collection = await screen.findByRole("region", { name: i18n.t(strings.meals.savedMeals) });
    const visibleMeals = () => within(collection).getAllByRole("heading", { level: 3 }).map((heading) => heading.textContent);
    await within(collection).findByRole("heading", { name: draft.name });
    expect(visibleMeals()).toEqual([draft.name, favorite.name]);

    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterDrafts) }));
    expect(visibleMeals()).toEqual([draft.name]);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.explore.filter.favorites) }));
    expect(visibleMeals()).toEqual([favorite.name]);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.filterArchived) }));
    expect(visibleMeals()).toEqual([archived.name]);
    await user.clear(screen.getByRole("searchbox"));
    expect(visibleMeals()).toEqual([archived.name, otherArchived.name]);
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
    await openCardMenu(user, "Saved soup");
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.downloadRecipePdf, { name: "Saved soup" }) }));
    await waitFor(() => expect(exportRecipePDF).toHaveBeenCalledWith({ workspaceId: "w1", recipeId: "r-export" }));
    expect(createObjectURL).toHaveBeenCalled();
    expect(click).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:recipe-pdf");
    Reflect.deleteProperty(URL, "createObjectURL");
    Reflect.deleteProperty(URL, "revokeObjectURL");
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
    renderMeals("/meals#meal-name");
    await user.type(await screen.findByLabelText(i18n.t(strings.meals.mealNotes)), source);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.suggest) }));
    expect(await screen.findByText(/^How many servings\?$/)).toBeInTheDocument();
    expect(screen.getByLabelText(i18n.t(strings.meals.mealName))).toHaveValue("");
    expect(screen.queryByRole("group", { name: i18n.t(strings.capture.ingredientNumber, { number: 1 }) })).not.toBeInTheDocument();
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: "cilantro" }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(screen.getByLabelText(i18n.t(strings.meals.mealName))).toHaveValue("Tofu bowl");
    expect(screen.getByLabelText(i18n.t(strings.capture.name), { exact: true })).toHaveValue("tofu");
    expect(screen.getByLabelText(i18n.t(strings.capture.amount), { exact: true })).toHaveValue("200");
    expect(createRecipe).not.toHaveBeenCalled();

    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealNotes)), "{enter}Serve warm");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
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
    renderMeals("/meals#meal-name");

    await user.click(await screen.findByText(i18n.t(strings.capture.fdcTitle)));
    await user.type(await screen.findByLabelText(i18n.t(strings.capture.foodName)), "lentils");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.searchUsda) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.reviewFdcMatch, { name: "Cooked lentils", id: "123" }) }));
    expect(await screen.findByText(i18n.t(strings.capture.foodBasis, { quantity: "100", unit: "g" }))).toBeInTheDocument();
    expect(screen.getByText(/^9 g$/)).toBeInTheDocument();
    expect(saveFood).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.saveFood) }));
    expect(await screen.findByText(/Saved Cooked lentils/)).toBeInTheDocument();
    expect(saveFood).toHaveBeenCalledWith("w1", "fixture");

    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealName)), "Lentil bowl");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.addIngredient) }));
    await user.type(screen.getByLabelText(i18n.t(strings.capture.name), { exact: true }), "Lentils");
    await user.selectOptions(screen.getByLabelText(i18n.t(strings.capture.nutritionSource)), "food-lentils:1");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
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
    renderMeals("/meals#meal-name");
    await user.type(await screen.findByRole("textbox", { name: i18n.t(strings.meals.mealName) }), "Weeknight bowl");
    await user.click(await screen.findByText(i18n.t(strings.capture.fdcTitle)));
    await user.type(await screen.findByLabelText(i18n.t(strings.capture.foodName)), "lentils");
    const search = screen.getByRole("button", { name: i18n.t(strings.capture.searchUsda) });
    await user.click(search);
    expect(await screen.findByRole("alert")).toHaveTextContent("Provider rate limit");
    await user.click(search);
    expect(await screen.findByText(i18n.t(strings.capture.noMatches))).toBeInTheDocument();
    await user.click(search);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.reviewFdcMatch, { name: "Cooked lentils", id: "123" }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.capture.noFoodEvidence));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.reviewFdcMatch, { name: "Cooked lentils", id: "123" }) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.saveFood) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Catalog temporarily unavailable");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.backToResults) }));
    expect(screen.getByRole("button", { name: i18n.t(strings.capture.reviewFdcMatch, { name: "Cooked lentils", id: "123" }) })).toBeEnabled();
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("Weeknight bowl");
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
    renderMeals("/meals#meal-name");
    const title = await screen.findByRole("textbox", { name: i18n.t(strings.meals.mealName) });
    const notes = screen.getByRole("textbox", { name: i18n.t(strings.meals.mealNotes) });
    await user.type(title, "Keep my title");
    await user.type(notes, "Old meal\n100 g old beans");
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.suggest) }));
    await user.clear(notes);
    await user.type(notes, "New meals\nNew beans");
    await act(() => { deliver?.(delayed); return Promise.resolve(); });
    expect(extractMeal.mock.calls[0]?.[2].aborted).toBe(true);
    expect(screen.queryByText(/^Old meal$/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.suggest) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.capture.invalidProposal));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.retryExtraction) }));
    expect(await screen.findByText(i18n.t(strings.capture.noDetails))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.capture.useSelected) })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.dismiss) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.suggest) }));
    const choice = await screen.findByRole("checkbox", { name: i18n.t(strings.capture.useTitle, { title: "New meals" }) });
    expect(choice).not.toBeChecked();
    await user.click(choice);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(title).toHaveValue("New meals");
  });

  it("keeps the failed source with manual corrections and restores the filtered Meals collection", async () => {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    const original = "Sesame tofu bowl\nTofu and broccoli";
    const draft = create(RecipeSchema, {
      id: "sesame", name: "Sesame bowl", revision: 0n, status: "draft",
      originalText: original, notes: `${original}\nServe warm`, sourceType: "manual",
    });
    createRecipe.mockResolvedValue(draft);
    extractMeal.mockRejectedValue(new Error("Unavailable"));
    getCaptureCapabilities.mockResolvedValue({ assistance: { state: "configured" } });
    renderMeals("/meals?q=sesame&status=drafts#meal-name");

    expect(await screen.findByRole("heading", { level: 1, name: i18n.t(strings.capture.keepRecipe) })).toBeVisible();
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
    const title = screen.getByLabelText(i18n.t(strings.meals.mealName));
    const notes = screen.getByLabelText(i18n.t(strings.meals.mealNotes));
    await user.type(title, draft.name);
    await user.type(notes, original);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.suggest) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.capture.sourceSafe));
    expect(notes).toHaveValue(original);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.correctSource) }));
    expect(notes).toHaveFocus();
    await user.type(notes, "{enter}Serve warm");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.retryExtraction) }));
    await screen.findByRole("alert");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));

    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({
      name: draft.name, notes: `${original}\nServe warm`, originalText: original, sourceType: "manual",
    }));
    expect(await screen.findByRole("searchbox")).toHaveValue("sesame");
    expect(screen.getByRole("button", { name: i18n.t(strings.meals.filterDrafts) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("listitem")).toHaveAttribute("data-recently-saved", "true");

    await openCardMenu(user, draft.name);
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: draft.name }) }));
    expect(await screen.findByText((_text, node) => node?.textContent === original)).toBeVisible();
    expect(screen.getByLabelText(i18n.t(strings.meals.mealNotes))).toHaveValue(`${original}\nServe warm`);
    expect(screen.getByLabelText(i18n.t(strings.meals.mealName))).toHaveValue(draft.name);
    expect(screen.getByText(i18n.t(strings.capture.sourceRetained))).toBeVisible();
  });

  it("[REQ:CAP-002] saves and reopens the original text when extraction is not configured", async () => {
    const user = userEvent.setup();
    const original = "Quick pantry soup\nA can of beans and whatever greens are left.";
    getCaptureCapabilities.mockResolvedValue({ assistance: { state: "unavailable" } });
    createRecipe.mockImplementation((input) => Promise.resolve(create(RecipeSchema, {
      id: "manual-draft", name: input.name, notes: input.notes, originalText: input.originalText,
      sourceType: input.sourceType, status: "draft", revision: 0n,
    })));
    renderMeals("/meals#meal-name");

    const title = await screen.findByLabelText(i18n.t(strings.meals.mealName));
    await user.type(title, "Pantry soup");
    await user.type(screen.getByLabelText(i18n.t(strings.meals.mealNotes)), original);
    expect(screen.queryByRole("button", { name: i18n.t(strings.capture.suggest) })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({ originalText: original, sourceType: "manual" }));

    await openCardMenu(user, "Pantry soup");
    await user.click(screen.getByRole("menuitem", { name: i18n.t(strings.meals.editRecipe, { name: "Pantry soup" }) }));
    const sourceText = await screen.findByText((_text, node) => node?.classList.contains("capture-original-text") === true);
    expect(sourceText.textContent).toBe(original);
    expect(screen.getByLabelText(i18n.t(strings.meals.mealNotes))).toHaveValue(original);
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
    const app = renderMeals("/meals#meal-name");
    await user.type(await screen.findByRole("textbox", { name: sourceUrlLabel() }), url);
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.readLink) }));
    expect(await screen.findByRole("group", { name: i18n.t(strings.capture.sourceImport.review) })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("");
    expect(createRecipe).not.toHaveBeenCalled();
    expect(stageMealImport).toHaveBeenCalledWith("w1", { case: "url", value: url }, expect.any(AbortSignal));
    expect(runMealImport).toHaveBeenCalledWith("w1", "import-a", 0, expect.any(AbortSignal));
    app.unmount();

    renderMeals("/meals#meal-name");
    const review = await screen.findByRole("group", { name: i18n.t(strings.capture.sourceImport.review) });
    expect(getMealImport).toHaveBeenCalledWith("w1", "import-a", expect.any(AbortSignal));
    await user.type(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) }), "My soup");
    expect(within(review).getByRole("checkbox", { name: i18n.t(strings.capture.useTitle, { title: "Lentil soup" }) })).not.toBeChecked();
    await user.click(within(review).getByRole("checkbox", { name: i18n.t(strings.capture.sourceImport.keepDirections) }));
    await user.click(within(review).getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("My soup");
    expect(screen.getByRole("textbox", { name: sourceUrlLabel() })).toHaveValue(url);
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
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
    renderMeals("/meals#meal-name");
    await user.type(await screen.findByRole("textbox", { name: sourceUrlLabel() }), url);
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.readLink) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.capture.sourceImport.manualFallback));
    expect(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.retry) })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));
    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({ name: "Untitled recipe", sourceUrl: url, sourceType: "url", ingredients: [] }));
  });

  it("keeps pasted compound amounts and fractions unresolved without changing the source", async () => {
    const user = userEvent.setup();
    const sourceLines = [
      "1.5 cups lentils",
      "1.5 cups or 2 cups rolled barley",
      "1.5 cups + 2 tbsp oat flour",
      "1.5 cups to 2 cups broth",
      "1/3 cup rye",
      "½ cup farro",
      "1 cup 2% milk",
    ];
    const originalText = ["# Lentil soup", "Ingredients:", ...sourceLines].join("\n");
    const notesSource = { sourceName: "Pasted notes", sourceKind: "notes", originalText };
    stageMealImport.mockResolvedValue({ ...staged, ...notesSource });
    runMealImport.mockResolvedValue({
      ...ready, ...notesSource,
      proposal: { ...ready.proposal, ingredients: sourceLines.map((sourceLine) => ({ sourceLine })) },
    });
    createRecipe.mockResolvedValue(create(RecipeSchema, { id: "draft-soup", name: "Lentil soup" }));
    renderMeals("/meals#meal-name");
    await user.type(await screen.findByLabelText(i18n.t(strings.meals.mealNotes)), originalText);
    await user.click(screen.getByText(i18n.t(strings.capture.sourceImport.title)));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.reviewNotes) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.meals.saveDraft) }));

    expect(createRecipe).toHaveBeenCalledWith(expect.objectContaining({
      sourceType: "notes",
      originalText,
      ingredients: [
        expect.objectContaining({ name: "lentils", amount: "1.5", unit: "cups" }),
        ...sourceLines.slice(1, -1).map((name) => expect.objectContaining({ name, amount: "", unit: "" })),
        expect.objectContaining({ name: "2% milk", amount: "1", unit: "cup" }),
      ],
    }));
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
    renderMeals("/meals#meal-name");
    await user.click(await screen.findByText(i18n.t(strings.capture.sourceImport.title)));
    await user.upload(screen.getByLabelText(i18n.t(strings.capture.sourceImport.attachment)), file);
    const review = await screen.findByRole("group", { name: i18n.t(strings.capture.sourceImport.review) });
    await user.click(within(review).getByText(i18n.t(strings.capture.sourceImport.original)));
    expect(within(review).getByText(/# Lentil soup/).textContent).toBe(originalText);
    expect(stageMealImport).toHaveBeenCalledTimes(1);
    expect(stageMealImport).toHaveBeenCalledWith("w1", { case: "attachment", value: expect.objectContaining({ filename: file.name }) }, expect.any(AbortSignal));
    const transmitted = requireInstanceOf(
      requireArrayItem(stageMealImport.mock.calls, 0, "staged meal import call")[1].value.content,
      (value): value is Uint8Array => value instanceof Uint8Array,
      "staged attachment content",
    );
    expect(Array.from(transmitted)).toEqual(Array.from(bytes));
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("");
    expect(createRecipe).not.toHaveBeenCalled();
    await user.click(within(review).getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("Lentil soup");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.capture.sourceImport.detach) }));
    expect(screen.getByRole("textbox", { name: i18n.t(strings.meals.mealName) })).toHaveValue("Lentil soup");
    expect(screen.getByRole("group", { name: i18n.t(strings.capture.ingredientNumber, { number: 1 }) })).toBeInTheDocument();
    expect(createRecipe).not.toHaveBeenCalled();
  });
});
