import { create } from "@bufbuild/protobuf";
import { CoverageNutrientSchema, CoverageSliceSchema, CoverageTargetSchema, DailyCoverageSchema } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { afterAll, beforeAll, beforeEach, describe, expect, it } from "vitest";
import userEvent from "@testing-library/user-event";
import { screen, within } from "@testing-library/react";

import type { CoverageNutrient, CoverageSlice } from "../api/nutrition";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { formatNumber } from "../i18n/format";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { FuelCard } from "./FuelCard";

function nutrient(input: { nutrientId: string; known: string; unit: string; lower?: string; upper?: string; status?: string; complete?: boolean }): CoverageNutrient {
  return create(CoverageNutrientSchema, {
    nutrientId: input.nutrientId,
    known: input.known,
    unit: input.unit,
    complete: input.complete ?? true,
    targets: input.lower === undefined && input.upper === undefined ? [] : [create(CoverageTargetSchema, { lower: input.lower ?? "", upper: input.upper ?? "", status: input.status ?? "pass" })],
  });
}

function slice(nutrients: CoverageNutrient[]): CoverageSlice {
  return create(CoverageSliceSchema, { nutrients });
}

const target = (goal: number) => ({ goal, text: formatNumber(goal) });

describe("FuelCard", () => {
  // jsdom does not implement the native dialog lifecycle yet.
  beforeAll(() => {
    Object.assign(HTMLDialogElement.prototype, {
      showModal(this: HTMLDialogElement) { this.open = true; },
      close(this: HTMLDialogElement) { this.open = false; },
    });
  });
  afterAll(() => {
    Reflect.deleteProperty(HTMLDialogElement.prototype, "showModal");
    Reflect.deleteProperty(HTMLDialogElement.prototype, "close");
  });
  beforeEach(async () => { await setLocale("en"); });

  it("shows eaten against the kcal goal and where the plan lands", () => {
    const goal = target(2150);
    renderWithProviders(<FuelCard day={create(DailyCoverageSchema, {
      date: "2026-12-19",
      recorded: slice([nutrient({ nutrientId: "energy_kcal", known: "640", unit: "kcal" })]),
      planned: slice([nutrient({ nutrientId: "energy_kcal", known: "2050", unit: "kcal", lower: "2000", upper: "2300" })]),
    })} />);
    expect(screen.getByTestId("today-fuel-card")).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.today.fuel.heading))).toBeInTheDocument();
    expect(screen.getByText("640")).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.today.fuel.eatenOf, { goal: goal.text }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.today.fuel.landsAt, { value: formatNumber(2050) }))).toBeInTheDocument();
  });

  it("renders the secondary nutrient rows and the covered-of-total footer", () => {
    renderWithProviders(<FuelCard day={create(DailyCoverageSchema, {
      date: "2026-12-19",
      recorded: slice([nutrient({ nutrientId: "energy_kcal", known: "500", unit: "kcal" })]),
      planned: slice([
        nutrient({ nutrientId: "energy_kcal", known: "2000", unit: "kcal", lower: "1800", upper: "2200" }),
        nutrient({ nutrientId: "protein", known: "110", unit: "g", lower: "90" }),
        nutrient({ nutrientId: "carbohydrate", known: "210", unit: "g", lower: "180" }),
        nutrient({ nutrientId: "fat", known: "60", unit: "g", lower: "50" }),
        nutrient({ nutrientId: "calcium", known: "1100", unit: "mg", lower: "1000" }),
        nutrient({ nutrientId: "iron", known: "unknown", unit: "mg", lower: "10", complete: false, status: "unknown" }),
      ]),
    })} />);
    for (const label of [strings.today.fuel.protein, strings.today.fuel.carbohydrate, strings.today.fuel.fat, strings.today.fuel.fiber]) {
      expect(screen.getByRole("button", { name: i18n.t(label) })).toBeInTheDocument();
    }
    // Only calcium and iron count toward the vitamin and mineral summary.
    expect(screen.getByText(i18n.t(strings.today.fuel.micros, { covered: "1", total: "2" }))).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Vitamins/ })).toHaveAttribute("href", "/nutrition#nutrition-micros");
  });

  it("shows zero when only empty routine slots exist, and keeps unknown meals distinct", () => {
    const empty = (reason: string) => create(CoverageSliceSchema, {
      unresolved: [reason],
      nutrients: [{ nutrientId: "energy_kcal", known: "unknown", unresolved: [reason] }],
    });
    const day = create(DailyCoverageSchema, {
      planned: empty("breakfast: no food is specified"),
      recorded: empty("breakfast: intake not recorded"),
    });
    const { rerender } = renderWithProviders(<FuelCard day={day} />);
    expect(screen.getByText(i18n.t(strings.today.fuel.landsAt, { value: "0" }))).toBeVisible();
    expect(screen.queryByText(i18n.t(strings.today.fuel.unknown))).toBeNull();
    rerender(<FuelCard day={day} meals={[{ recipeId: "rice", name: "Rice", nutrients: {}, eaten: true }]} />);
    expect(screen.getByText(i18n.t(strings.today.fuel.unknown))).toBeVisible();
  });

  it("opens an empty calorie breakdown without a plan", async () => {
    const user = userEvent.setup();
    renderWithProviders(<FuelCard />);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.today.fuel.energy) }));
    const dialog = within(screen.getByRole("dialog"));
    expect(dialog.getAllByText(/^0 kcal$/)).toHaveLength(2);
    await user.click(dialog.getByRole("button", { name: i18n.t(strings.layout.close) }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("shows meal amounts, the expected total and the nutrient range", async () => {
    const user = userEvent.setup();
    renderWithProviders(<FuelCard day={create(DailyCoverageSchema, {
      planned: slice([nutrient({ nutrientId: "protein", known: "85", unit: "g", lower: "80", upper: "100" })]),
      expected: slice([nutrient({ nutrientId: "protein", known: "93", unit: "g" })]),
    })} meals={[{ recipeId: "tofu", name: "Tofu bowl", eaten: true, nutrients: { protein: 22, energy_kcal: 350 } }]} />);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.today.fuel.protein) }));
    const dialog = screen.getByRole("dialog");
    expect(dialog).toHaveTextContent(/Tofu bowl.*22/);
    expect(dialog).toHaveTextContent(/93 g.*80–100 g.*\+3 g/);
  });

  it("has no accessibility violations", async () => {
    const { container } = renderWithProviders(<FuelCard day={create(DailyCoverageSchema, {
      date: "2026-12-19",
      recorded: slice([nutrient({ nutrientId: "energy_kcal", known: "640", unit: "kcal" })]),
      planned: slice([
        nutrient({ nutrientId: "energy_kcal", known: "2050", unit: "kcal", lower: "1800", upper: "2200" }),
        nutrient({ nutrientId: "protein", known: "110", unit: "g", lower: "90" }),
        nutrient({ nutrientId: "fiber", known: "unknown", unit: "g", lower: "30", complete: false, status: "unknown" }),
      ]),
    })} />);
    await expectNoA11yViolations(container);
  });

  it("still renders when only a recorded slice is known", () => {
    renderWithProviders(<FuelCard day={create(DailyCoverageSchema, {
      date: "2026-12-19",
      recorded: slice([nutrient({ nutrientId: "energy_kcal", known: "300", unit: "kcal" })]),
    })} />);
    expect(screen.getByTestId("today-fuel-card")).toBeInTheDocument();
    expect(screen.getByText("300")).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.nutritionPage.moreNutrients))).toBeVisible();
  });
});
