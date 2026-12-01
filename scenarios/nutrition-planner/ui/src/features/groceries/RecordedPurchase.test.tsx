import { Code, ConnectError } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ShoppingPurchaseReview } from "../../api/planning";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { RecordedPurchase } from "./RecordedPurchase";

const recoverShoppingPurchase = vi.hoisted(() => vi.fn());
vi.mock("../../api/planning", () => ({ recoverShoppingPurchase }));

const review: ShoppingPurchaseReview = {
  reviewId: "confirmed-trip",
  createdAt: "2026-10-28T12:00:00Z",
  recoveryAvailable: true,
  lines: [{ lineKey: "ingredient:rice", itemId: "rice", amount: "100", unit: "g", price: "3", omitted: false }],
};

describe("recorded purchase recovery", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    recoverShoppingPurchase.mockReset();
    sessionStorage.clear();
  });

  const receipt = (onRecovered: () => Promise<void>) => <RecordedPurchase
    review={review}
    labels={new Map([["ingredient:rice", "Rice"]])}
    workspaceId="demo"
    online
    onRecovered={onRecovered}
  />;

  it("requires separate confirmation for undo and offers correction after a stock conflict", async () => {
    const refreshReceipt = vi.fn().mockResolvedValue(undefined);
    recoverShoppingPurchase
      .mockRejectedValueOnce(new ConnectError("Keep 80 g in the corrected receipt.", Code.FailedPrecondition))
      .mockResolvedValueOnce(undefined);
    renderWithProviders(receipt(refreshReceipt));
    await userEvent.click(screen.getByText(i18n.t(strings.recordedPurchase.title)));
    await userEvent.click(screen.getByRole("button", { name: "Undo this purchase" }));
    expect(recoverShoppingPurchase).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Confirm undo" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Keep 80 g in the corrected receipt.");
    expect(recoverShoppingPurchase).toHaveBeenLastCalledWith({ workspaceId: "demo", reviewId: "confirmed-trip" });
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await userEvent.click(screen.getByRole("button", { name: "Correct this purchase" }));
    expect(screen.getByRole("button", { name: "Save correction" })).toBeDisabled();
    const price = screen.getByRole("textbox", { name: "Actual price Rice" });
    await userEvent.clear(price);
    await userEvent.type(price, "2.50");
    await userEvent.click(screen.getByRole("button", { name: "Save correction" }));
    await waitFor(() => expect(refreshReceipt).toHaveBeenCalledOnce());
    expect(recoverShoppingPurchase).toHaveBeenLastCalledWith({
      workspaceId: "demo",
      reviewId: "confirmed-trip",
      replacementReviewId: expect.stringMatching(/^shopping-review-/),
      lines: [{ ...review.lines[0], price: "2.50" }],
    });
  });

  it("resends the same saved correction after an uncertain response and remount", async () => {
    const refreshReceipt = vi.fn().mockResolvedValue(undefined);
    recoverShoppingPurchase.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    const rendered = renderWithProviders(receipt(refreshReceipt));
    await userEvent.click(screen.getByText(i18n.t(strings.recordedPurchase.title)));
    await userEvent.click(screen.getByRole("button", { name: "Correct this purchase" }));
    const quantity = screen.getByRole("textbox", { name: "Actual quantity Rice" });
    await userEvent.clear(quantity);
    await userEvent.type(quantity, "90");
    await userEvent.click(screen.getByRole("button", { name: "Save correction" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("No confirmation received");
    expect(quantity).toBeDisabled();

    rendered.unmount();
    recoverShoppingPurchase.mockResolvedValueOnce(undefined);
    renderWithProviders(receipt(refreshReceipt));
    await userEvent.click(screen.getByRole("button", { name: "Retry this change" }));
    await waitFor(() => expect(refreshReceipt).toHaveBeenCalledOnce());
    expect(recoverShoppingPurchase.mock.calls[1]).toEqual(recoverShoppingPurchase.mock.calls[0]);
  });

  it("refreshes a committed undo without resending it when readback failed", async () => {
    const refreshReceipt = vi.fn().mockRejectedValueOnce(new Error("read failed")).mockResolvedValueOnce(undefined);
    recoverShoppingPurchase.mockResolvedValueOnce(undefined);
    renderWithProviders(receipt(refreshReceipt));
    await userEvent.click(screen.getByText(i18n.t(strings.recordedPurchase.title)));
    await userEvent.click(screen.getByRole("button", { name: "Undo this purchase" }));
    await userEvent.click(screen.getByRole("button", { name: "Confirm undo" }));
    await userEvent.click(await screen.findByRole("button", { name: "Refresh groceries" }));
    await waitFor(() => expect(refreshReceipt).toHaveBeenCalledTimes(2));
    expect(recoverShoppingPurchase).toHaveBeenCalledOnce();
  });
});
