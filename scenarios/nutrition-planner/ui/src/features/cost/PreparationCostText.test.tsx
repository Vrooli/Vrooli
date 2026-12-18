import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { PreparationCostSchema } from "@vrooli/proto-types/nutrition-planner/v1/inventory/inventory_pb";
import type { PreparationCost } from "../../api/inventory";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { PreparationCostText } from "./PreparationCostText";

type PreparationCostFields = Pick<PreparationCost, "knownAmount" | "pricedIngredients" | "totalIngredients" | "mixedCurrencies">;
const preparationCost = (overrides: Partial<PreparationCostFields> = {}) => create(PreparationCostSchema, {
  ...overrides,
});

describe("PreparationCostText", () => {
  it("distinguishes missing, unavailable, mixed-currency and complete costs", async () => {
    await setLocale("en");
    const { rerender } = renderWithProviders(<PreparationCostText />);
    expect(screen.getByText(i18n.t(strings.preparationCost.notSaved))).toBeVisible();

    rerender(<PreparationCostText cost={preparationCost({ totalIngredients: 2, pricedIngredients: 0 })} />);
    expect(screen.getByText(i18n.t(strings.preparationCost.unavailable))).toBeVisible();

    rerender(<PreparationCostText cost={preparationCost({ mixedCurrencies: true })} />);
    expect(screen.getByText(i18n.t(strings.preparationCost.mixed))).toBeVisible();

    rerender(<PreparationCostText cost={preparationCost({ knownAmount: "12 USD", totalIngredients: 2, pricedIngredients: 2 })} />);
    expect(screen.getByText(/USD.*12\.00/)).toBeVisible();
    expect(screen.getByText(/USD.*12\.00/).tagName).toBe("BDI");
  });

  it("preserves untrusted amount formatting and labels a partial estimate", async () => {
    await setLocale("en");
    const { rerender } = renderWithProviders(<PreparationCostText cost={preparationCost({
      knownAmount: "012.50 USD", totalIngredients: 3, pricedIngredients: 1,
    })} />);
    expect(screen.getByText(/012\.50 USD/)).toBeVisible();
    expect(screen.getByText(/1 of 3 ingredients fully priced/)).toBeVisible();

    rerender(<PreparationCostText cost={preparationCost({
      knownAmount: "12.50 dollars", totalIngredients: 1, pricedIngredients: 0,
    })} />);
    expect(screen.getByText(/12\.50 dollars/)).toBeVisible();
  });
});
