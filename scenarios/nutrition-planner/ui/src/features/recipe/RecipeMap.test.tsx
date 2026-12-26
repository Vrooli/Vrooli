import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { renderWithProviders } from "../../test-utils";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { buildMethodGraph } from "./methodGraph";
import { RecipeMap } from "./RecipeMap";

function makeGraph() {
  const recipe = create(RecipeSchema, {
    canonicalYield: "4",
    ingredients: [
      { id: "rice", name: "Dry rice", amount: "300", unit: "g" },
      { id: "water", name: "Water", amount: "unknown", unit: "ml" },
      { id: "tofu", name: "Tofu", amount: "800", unit: "g" },
      { id: "oil", name: "Cooking oil", amount: "2", unit: "tbsp" },
    ],
    methods: [{
      id: "main",
      steps: [
        { id: "cook-rice", title: "Cook rice", instruction: "Cook the rice.", inputs: ["rice", "water"], allocations: [{ ingredientId: "rice", amount: "300" }], outputs: ["cooked_rice"] },
        { id: "prep-tofu", title: "Prepare tofu", instruction: "Cut the tofu.", inputs: ["tofu"], outputs: ["prepared_tofu"] },
        { id: "cook-tofu", title: "Cook tofu", instruction: "Cook prepared tofu.", dependsOn: ["prep-tofu"], inputs: ["prepared_tofu", "oil"], allocations: [{ ingredientId: "oil", amount: "1" }], outputs: ["cooked_tofu"] },
        { id: "finish", title: "Finish and serve", instruction: "Join the components.", dependsOn: ["cook-rice", "cook-tofu"], inputs: ["cooked_rice", "cooked_tofu", "oil"], allocations: [{ ingredientId: "oil", amount: "1" }], outputs: ["finished bowl"] },
      ],
    }],
  });
  return buildMethodGraph(recipe, recipe.methods[0], "4");
}

function usePhoneLayout(matches: boolean) {
  const listeners = new Set<() => void>();
  vi.stubGlobal("matchMedia", vi.fn((media: string) => ({
    matches,
    media,
    onchange: null,
    addEventListener: (_: string, listener: () => void) => listeners.add(listener),
    removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => true,
  })));
}

describe("RecipeMap", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); });
  afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

  it("renders the dependency flow, ingredient allocations, named outputs, and unknown quantities", async () => {
    usePhoneLayout(false);
    const onOpenStep = vi.fn();
    const graph = makeGraph();
    renderWithProviders(<RecipeMap graph={graph} onOpenStep={onOpenStep} focusedStep={3} />);

    expect(screen.getByRole("heading", { name: i18n.t(strings.recipe.convergingFlow) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Cook rice.*Dry rice · 300 g.*Water · Amount unknown ml.*cooked rice/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Finish and serve.*After steps 1 \+ 3/i })).toHaveAttribute("aria-current", "step");
    const matrix = screen.getByRole("table", { name: i18n.t(strings.recipe.allocations) });
    expect(within(matrix).getByRole("rowheader", { name: /Water.*Amount unknown ml/ })).toBeInTheDocument();
    expect(within(matrix).getByRole("row", { name: /Named output/ })).toHaveTextContent("finished bowl");

    await userEvent.setup().click(within(matrix).getByRole("button", { name: /Dry rice, step 1: 300 g/ }));
    expect(onOpenStep).toHaveBeenCalledWith(0);
  });

  it("uses a compact vertical flow and per-step ingredient paths on phones", async () => {
    usePhoneLayout(true);
    const onOpenStep = vi.fn();
    renderWithProviders(<RecipeMap graph={makeGraph()} onOpenStep={onOpenStep} />);

    expect(screen.getByRole("heading", { name: i18n.t(strings.recipe.ingredientPaths) })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.recipe.fullIngredientList))).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "4. Finish and serve" })).toBeInTheDocument();
    expect(screen.queryByRole("table", { name: i18n.t(strings.recipe.allocations) })).not.toBeInTheDocument();
    expect(screen.getAllByText(/Amount unknown ml/).length).toBeGreaterThan(0);

    await userEvent.setup().click(screen.getByRole("button", { name: i18n.t(strings.recipe.openStep, { number: 4 }) }));
    expect(onOpenStep).toHaveBeenCalledWith(3);
  });
});
