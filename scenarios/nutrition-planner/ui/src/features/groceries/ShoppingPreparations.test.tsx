import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import type { ShoppingPreparation } from "../../api/planning";
import { ShoppingPreparations } from "./ShoppingPreparations";

const preparation = (overrides: Partial<ShoppingPreparation> = {}): ShoppingPreparation => ({
  recipeId: "tofu", recipeRevision: 2n, recipeName: "Sesame tofu", prepQuantity: "1",
  source: { date: "2026-12-02", slotName: "dinner", quantity: "2" },
  leftovers: [{ date: "2026-12-03", slotName: "lunch", quantity: "1" }],
  ...overrides,
});

describe("ShoppingPreparations", () => {
  it("[REQ:GROC-001] links a planned shopping meal to its pinned recipe and preserves the grocery return path", async () => {
    await setLocale("en");
    renderWithProviders(<ShoppingPreparations workspaceId="w1" compact={false} preparations={[preparation()]} />, {
      routerEntries: ["/groceries?fromDate=2026-12-01&toDate=2026-12-07&workspace=w1"],
    });

    const openRecipe = screen.getByRole("link", { name: i18n.t(strings.shoppingPreparations.openRecipe) });
    expect(openRecipe).toHaveAttribute("href", expect.stringContaining("/recipes/tofu/revisions/2?sourceDate=2026-12-02&sourceSlot=dinner&return="));
    expect(openRecipe).toHaveAttribute("href", expect.stringContaining("return=%2Fgroceries%3FfromDate%3D2026-12-01%26toDate%3D2026-12-07"));
    expect(openRecipe.getAttribute("href")).not.toContain("workspace=w1");
  });

  it("renders the pinned batch and later portions in the expanded shopping view", async () => {
    await setLocale("en");
    renderWithProviders(<ShoppingPreparations workspaceId="w1" compact={false} preparations={[preparation()]} />);

    expect(screen.getByRole("heading", { name: i18n.t(strings.shoppingPreparations.heading) })).toBeVisible();
    expect(screen.getByText(i18n.t(strings.shoppingPreparations.pinnedRecipe, { recipe: "Sesame tofu", revision: "2" }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.shoppingPreparations.prepareOne, { quantity: "1" }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.shoppingPreparations.planned, { quantity: "2" }))).toBeVisible();
    const sourceMeal = i18n.t(strings.shoppingPreparations.occasion, {
      day: new Intl.DateTimeFormat("en", { weekday: "long", timeZone: "UTC" }).format(new Date("2026-12-02T12:00:00Z")),
      slot: i18n.t(strings.week.dinner),
    });
    expect(screen.getByText(i18n.t(strings.shoppingPreparations.fromBatch, { meal: sourceMeal }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.shoppingPreparations.planned, { quantity: "1" }))).toBeVisible();
  });

  it("keeps compact rows readable for unknown amounts, unnamed recipes, and larger meal lists", async () => {
    await setLocale("en");
    const meals = [
      preparation({ recipeName: "", recipeRevision: 0n, prepQuantity: "", source: { date: "not-a-date", slotName: "dinner", quantity: "" }, leftovers: [] }),
      preparation({ recipeName: "Soup", source: { date: "2026-12-03", slotName: "lunch", quantity: "1" }, leftovers: [] }),
      preparation({ recipeName: "Rice", source: { date: "2026-12-04", slotName: "breakfast", quantity: "2" }, leftovers: [] }),
      preparation({ recipeName: "Beans", source: { date: "2026-12-05", slotName: "snack", quantity: "1" }, leftovers: [] }),
    ];
    const { container } = renderWithProviders(<ShoppingPreparations workspaceId="w1" compact preparations={meals} />);

    expect(screen.queryByRole("heading", { name: i18n.t(strings.groceries.plannedMeals) })).not.toBeInTheDocument();
    expect(screen.getByText(/not-a-date dinner/)).toBeVisible();
    expect(screen.getAllByText(i18n.t(strings.groceries.unknown))).toHaveLength(1);
    expect(screen.getByText(i18n.t(strings.groceries.moreMeals, { count: 1 }))).toBeVisible();
    expect(container.querySelector(".groceries-meal-art")).toBeNull();
  });

  it("omits an empty preparation panel", async () => {
    await setLocale("en");
    const { container } = renderWithProviders(<ShoppingPreparations workspaceId="w1" compact={false} preparations={[]} />);
    expect(container).toBeEmptyDOMElement();
  });
});
