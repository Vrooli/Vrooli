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
    expect(within(region).getByText(/Shopping needs changed/)).not.toBeVisible();
    await user.click(within(region).getByText(i18n.t(strings.shoppingPlanChange.review)));
    expect(within(region).getByText(/Shopping needs changed: Rice \(\+2 cups\)/)).toBeVisible();
    expect(within(region).getByText(/Confirmed purchase still recorded — 400 g Tofu/)).toBeVisible();
    expect(within(region).queryByText(/Milk/)).not.toBeInTheDocument();
    expect(within(region).getByText(/Manual items kept on the list — Tea/)).toBeVisible();

    expect(within(region).getByText(i18n.t(strings.shoppingPlanChange.changeDetail, { before: "0", after: "2", unit: "cups" }))).toBeVisible();
    expect(container.querySelector("details")).toHaveAttribute("open");
  });

  it("[REQ:GROC-007] shows increased, reduced, added, and no-longer-needed plan demand", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    renderWithProviders(<ShoppingPlanChange additions={[]} lines={[]} changes={[
      { lineKey: "rice", label: "Rice", kind: "increased", beforeNeed: "150", afterNeed: "300", changeAmount: "150", unit: "g" },
      { lineKey: "beans", label: "Beans", kind: "decreased", beforeNeed: "2", afterNeed: "1", changeAmount: "1", unit: "can" },
      { lineKey: "tofu", label: "Tofu", kind: "added", beforeNeed: "0", afterNeed: "200", changeAmount: "200", unit: "g" },
      { lineKey: "lentils", label: "Lentils", kind: "removed", beforeNeed: "100", afterNeed: "0", changeAmount: "100", unit: "g" },
    ]} />);

    const region = screen.getByRole("region", { name: i18n.t(strings.shoppingPlanChange.heading) });
    expect(region).toHaveTextContent("Rice increased by 150 g (150 → 300 g)");
    expect(region).toHaveTextContent("Beans decreased by 1 can (2 → 1 can)");
    expect(region).toHaveTextContent("Tofu (+200 g)");
    expect(region).toHaveTextContent("No longer needed: Lentils (previously 100 g)");
    await user.click(within(region).getByText(i18n.t(strings.shoppingPlanChange.review)));
    expect(within(region).getByText(i18n.t(strings.shoppingPlanChange.removedDetail, { amount: "100", unit: "g" }))).toBeVisible();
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
