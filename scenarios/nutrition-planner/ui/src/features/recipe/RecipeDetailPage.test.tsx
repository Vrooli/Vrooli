import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { CookingSessionSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { renderWithProviders } from "../../test-utils";
import { TestAppRouter } from "../../app/routes";
import { i18n } from "../../i18n";

const getRecipeRevision = vi.hoisted(() => vi.fn());
const listCookingSessions = vi.hoisted(() => vi.fn());
const startCookingSession = vi.hoisted(() => vi.fn());
vi.mock("../../api/recipes", () => ({ getRecipeRevision }));
vi.mock("../../api/cooking", () => ({ listCookingSessions, startCookingSession }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

describe("RecipeDetailPage", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); vi.clearAllMocks(); listCookingSessions.mockResolvedValue([]); });

  it("loads the requested immutable revision and scales only displayed ingredients", async () => {
    const user = userEvent.setup();
    const recipe = create(RecipeSchema, { id: "r1", revision: 1n, name: "Original soup", canonicalYield: "3", servingUnit: "bowls", originalText: "Original instructions", requiredAppliances: ["oven", "stove"], ingredients: [{ id: "lentils", name: "Lentils", amount: "1", unit: "cup", discrete: true }, { id: "onion", name: "Onion", amount: "1", unit: "each" }, { id: "salt", amount: "as needed", unit: "pinch" }], methods: [{ id: "stovetop", name: "Stovetop", steps: [{ id: "chop", instruction: "Chop onion", inputs: ["onion"], outputs: ["prepared_onion"], equipment: ["chef's knife", "cutting board"] }, { id: "simmer", instruction: "Simmer gently", dependsOn: ["chop"], inputs: ["lentils", "prepared_onion"], outputs: ["soup"], equipment: ["saucepan"], settings: ["low heat", "20 minutes"] }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake until browned" }] }] });
    Object.assign(recipe.methods[0]!, { preparationMode: "cooking", requiredAppliances: ["stove"], requiredCookware: ["saucepan"], requiredTools: ["chef_knife"], requiredDeviceFunctions: ["cooktop"] });
    Object.assign(recipe.methods[1]!, { preparationMode: "cooking", requiredAppliances: ["oven"], requiredDeviceFunctions: ["oven"] });
    getRecipeRevision.mockResolvedValue(recipe);
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Original soup" });
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", "r1", 1n);
    expect(screen.getByText("Recipe · Revision 1")).toBeInTheDocument();
    await user.clear(screen.getByLabelText("Displayed servings"));
    expect(screen.getByRole("button", { name: "Start cooking" })).toBeDisabled();
    await user.type(screen.getByLabelText("Displayed servings"), "2");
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
    const details = within(simmer.closest("li") as HTMLElement);
    expect(details.getByText("After step 1")).toBeInTheDocument();
    expect(details.getByText("saucepan")).toBeInTheDocument();
    expect(details.getByText("low heat, 20 minutes")).toBeInTheDocument();
    expect(details.queryByText("chef's knife, cutting board")).not.toBeInTheDocument();
    await user.click(screen.getByText("Method & equipment"));
    expect(screen.getByText("Preparation type").parentElement).toHaveTextContent("cooking");
    expect(screen.getByText("Required appliances").parentElement).toHaveTextContent("stove");
    expect(screen.getByText("Required device functions").parentElement).toHaveTextContent("cooktop");
    expect(screen.queryByText("oven, stove")).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Preparation method"), "oven");
    expect(screen.getByRole("heading", { name: "1. Bake until browned" })).toBeInTheDocument();
    expect(screen.getByText("Required appliances").parentElement).toHaveTextContent("oven");
    await user.click(screen.getByRole("tab", { name: "Notes" }));
    expect(screen.getByText("Original instructions")).toBeInTheDocument();
  });

  it("keeps a missing method explicit", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 3n, name: "Name only", notes: "Copied notes" }));
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    expect(await screen.findByText("No preparation method has been entered for this recipe revision.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Notes" }));
    expect(screen.getByText("Copied notes")).toBeInTheDocument();
  });

  it("resumes only an active session pinned to the selected revision and method", async () => {
    const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake" }] }] });
    getRecipeRevision.mockResolvedValue(recipe);
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "active-stove", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", status: "active" }),
      create(CookingSessionSchema, { id: "old-revision", workspaceId: "w1", recipeId: "r1", recipeRevision: 2n, methodId: "stove", scale: "4", status: "active" }),
    ]);
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3"]} />, { withoutRouter: true });
    expect(await screen.findByRole("link", { name: "Resume active cooking session" })).toHaveAttribute("href", "/cook/active-stove");
    await user.selectOptions(screen.getByLabelText("Preparation method"), "oven");
    expect(screen.queryByRole("link", { name: "Resume active cooking session" })).not.toBeInTheDocument();
  });

  it("links a cook to its planned serving and offers only the matching planned session", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { id: "r1", revision: 3n, name: "Soup", canonicalYield: "4", methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "cook", instruction: "Cook" }] }, { id: "oven", name: "Oven", steps: [{ id: "bake", instruction: "Bake" }] }] }));
    listCookingSessions.mockResolvedValue([
      create(CookingSessionSchema, { id: "unplanned-oven", recipeId: "r1", recipeRevision: 3n, methodId: "oven", scale: "6", status: "active" }),
      create(CookingSessionSchema, { id: "planned.2026-11-30.64696e6e6572.batch", recipeId: "r1", recipeRevision: 3n, methodId: "oven", scale: "6.0", status: "active" }),
    ]);
    renderWithProviders(<TestAppRouter initialEntries={["/recipes/r1/revisions/3?method=oven&yield=6&sourceDate=2026-11-30&sourceSlot=dinner&return=/week"]} />, { withoutRouter: true });
    const resume = await screen.findByRole("link", { name: "Resume active cooking session" });
    expect(resume).toHaveAttribute("href", "/cook/planned.2026-11-30.64696e6e6572.batch?return=%2Fweek&sourceDate=2026-11-30&sourceSlot=dinner");
    expect(within(screen.getByRole("region", { name: "Soup" })).getByRole("link", { name: "Week" })).toHaveAttribute("href", "/week");
    expect(screen.getByLabelText("Displayed servings")).toHaveValue("6");
    expect(screen.getByLabelText("Preparation method")).toHaveValue("oven");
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
    expect(screen.getByText("Unresolved component: missing_component")).toBeInTheDocument();
    expect(screen.getByText("Instruction not entered.")).toBeInTheDocument();
    expect(screen.getByText("Start anytime")).toBeInTheDocument();
  });
});
