import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { PurchaseReview } from "./ShoppingTrip";

const tofu: ShoppingLine = {
  key: "ingredient:tofu", label: "Firm tofu", need: "800 g", stock: "100 g", missing: "700 g",
  packageCount: "2", price: "unknown", sourceRecipeIds: [], checked: true, haveThis: false,
  actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
  pickup: { id: "first-pickup", amount: "400", unit: "g", stockCompatible: true },
};
const soap: ShoppingLine = {
  key: "manual:soap", label: "Dish soap", need: "1 bottle", stock: "unknown", missing: "1 bottle",
  packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false,
  actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false, manual: true,
};
const { t } = i18n;
const copy = strings.purchasePreview;
const groceries = strings.groceries;

describe("purchase review for saved pickups", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); });

  function preview(line: ShoppingLine, { purchaseOnly = false, pickupId = line.pickup?.id } = {}) {
    const onEdit = vi.fn();
    const onConfirm = vi.fn();
    const onBack = vi.fn();
    const onRemoveDraftLine = vi.fn();
    const onResolvePickup = vi.fn().mockResolvedValue(true);
    renderWithProviders(<PurchaseReview rows={[
      { line, key: line.key, label: line.label, amount: line.pickup?.amount ?? "", unit: line.pickup?.unit ?? "", pickupId, purchaseOnly, omitted: false, price: "" },
      { line: soap, key: soap.key, label: soap.label, amount: "", unit: "bottle", omitted: false, price: "" },
    ]} draftText="Saved on this device." requiresLiveReview={false} draftConflict={false} online working={false}
      onEdit={onEdit} onResolvePickup={onResolvePickup} onBack={onBack} onConfirm={onConfirm}
      onReview={vi.fn()} onDiscard={vi.fn()} onRemoveDraftLine={onRemoveDraftLine} />);
    return { onEdit, onConfirm, onBack, onRemoveDraftLine, onResolvePickup };
  }

  it("shows exact before and after stock, keeps the picked quantity fixed, and leaves household items on the list", async () => {
    const { onEdit, onConfirm, onBack } = preview(tofu);
    const user = userEvent.setup();
    const stock = within(screen.getByRole("complementary", { name: t(groceries.afterConfirmation) }));
    expect(stock.getByText(t(copy.onHandNow)).nextElementSibling).toHaveTextContent("100 g");
    expect(stock.getByText(t(copy.acquired)).nextElementSibling).toHaveTextContent("400 g");
    expect(stock.getByText(t(copy.onHandAfter)).nextElementSibling).toHaveTextContent("500 g");
    expect(screen.getByText(t(groceries.stillToAcquire)).nextElementSibling).toHaveTextContent("300 g");
    expect(within(screen.getByRole("list", { name: t(groceries.stayOnList) })).getByText(soap.label)).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: t(groceries.actualQuantityLabel, { item: tofu.label }) })).toHaveAttribute("readonly");
    expect(screen.getByRole("textbox", { name: t(groceries.actualUnitLabel, { item: tofu.label }) })).toHaveAttribute("readonly");
    await user.type(screen.getByRole("textbox", { name: t(groceries.actualPriceLabel, { item: tofu.label }) }), "3");
    expect(onEdit).toHaveBeenCalledWith(tofu, { price: "3" });
    await user.click(screen.getByRole("button", { name: t(copy.keepDraft) }));
    expect(onBack).toHaveBeenCalledOnce();
    expect(onConfirm).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: t(copy.confirmCount, { count: 1 }) }));
    expect(onConfirm).toHaveBeenCalledOnce();
  });

  it("requires an explicit purchase-only choice when an actual unit is incompatible", async () => {
    const incompatible = { ...tofu, pickupUnit: "g", pickup: { id: "pack-pickup", amount: "1", unit: "pack", stockCompatible: false } };
    const { onEdit, onResolvePickup, onConfirm } = preview(incompatible);
    expect(screen.getByRole("button", { name: t(copy.confirmCount, { count: 1 }) })).toBeDisabled();
    expect(screen.queryByText(t(copy.onHandAfter))).not.toBeInTheDocument();
    await userEvent.click(screen.getByText(t(copy.enterWeight)));
    const measurement = screen.getByRole("textbox", { name: t(copy.weightLabel, { unit: "g" }) });
    expect(measurement).toHaveValue("");
    await userEvent.type(measurement, "400");
    await userEvent.click(screen.getByRole("button", { name: t(copy.useMeasurement) }));
    expect(onResolvePickup).toHaveBeenCalledWith(incompatible, "400");
    expect(onConfirm).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("checkbox", { name: t(copy.purchaseOnlyLabel, { item: tofu.label }) }));
    expect(onEdit).toHaveBeenCalledWith(incompatible, { purchaseOnly: true });
  });

  it("preserves the existing shortage in purchase-only review", () => {
    preview(tofu, { purchaseOnly: true });
    expect(screen.getByRole("button", { name: t(copy.confirmOnly) })).toBeEnabled();
    expect(screen.getByText(t(copy.stockUpdatesOff))).toBeInTheDocument();
    expect(screen.getByText(t(copy.stockShortage)).nextElementSibling).toHaveTextContent("700 g");
    expect(screen.queryByText(t(copy.onHandAfter))).not.toBeInTheDocument();
  });

  it("blocks an outdated pickup and lets it be removed from the draft", async () => {
    const { onRemoveDraftLine } = preview(tofu, { pickupId: "older-pickup" });
    expect(screen.getByRole("alert")).toHaveTextContent(t(copy.pickupChanged));
    expect(screen.getByRole("button", { name: t(copy.confirmCount, { count: 1 }) })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: t(groceries.removeDraftRow, { item: tofu.label }) }));
    expect(onRemoveDraftLine).toHaveBeenCalledWith(tofu.key);
  });
});
