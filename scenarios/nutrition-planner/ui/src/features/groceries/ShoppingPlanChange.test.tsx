import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { ShoppingPlanChange } from "./ShoppingPlanChange";

describe("ShoppingPlanChange", () => {
  it("summarizes added amounts, confirmed purchases, and manual items with expandable detail", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const { container } = renderWithProviders(<ShoppingPlanChange
      additions={[{ lineKey: "rice", label: "Rice", amount: "2", unit: "cups" }]}
      lines={[
        shoppingLine("tofu", "Tofu", { actualQuantity: "400", actualUnit: "g" }),
        shoppingLine("milk", "Milk", { actualQuantity: "1", actualUnit: "L", purchaseOmitted: true }),
        shoppingLine("tea", "Tea", { manual: true }),
      ]}
    />);

    const region = screen.getByRole("region", { name: i18n.t(strings.shoppingPlanChange.heading) });
    expect(within(region).getByText(/Added Rice \(\+2 cups\)/)).toBeVisible();
    expect(within(region).getByText(/Confirmed purchase still recorded — 400 g Tofu/)).toBeVisible();
    expect(within(region).queryByText(/Milk/)).not.toBeInTheDocument();
    expect(within(region).getByText(/Manual items kept on the list — Tea/)).toBeVisible();

    await user.click(within(region).getByText(i18n.t(strings.shoppingPlanChange.review)));
    expect(within(region).getByText(i18n.t(strings.shoppingPlanChange.quantity, { amount: "2", unit: "cups" }))).toBeVisible();
    expect(container.querySelector("details")).toHaveAttribute("open");
  });

  it("does not render a plan-change notice when there are no added quantities", async () => {
    await setLocale("en");
    const { container } = renderWithProviders(<ShoppingPlanChange additions={[]} lines={[]} />);
    expect(container).toBeEmptyDOMElement();
  });
});

function shoppingLine(key: string, label: string, overrides: Partial<ShoppingLine> = {}): ShoppingLine {
  return {
    key, label, need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown",
    sourceRecipeIds: [], checked: false, haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
    ...overrides,
  };
}
