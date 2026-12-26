import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { CheckoutBudgetReview } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { WeekCheckoutBudget, WeekCheckoutBudgetReview } from "./WeekCheckoutBudget";

beforeEach(async () => { await setLocale("en"); });

const period = { fromDate: "2026-12-02", toDate: "2026-12-08" };
const copy = strings.week.checkoutBudget;
const incomplete: CheckoutBudgetReview = {
  ...period, amount: "12", currency: "USD", status: "incomplete",
  knownAmount: "6", unknownItems: ["White beans", "Brown lentils"], unknownSlots: 2,
};

describe("Week checkout budget form", () => {
  it("leaves the cap unset until a user completes and submits both labeled fields", async () => {
    const user = userEvent.setup();
    const onDraft = vi.fn();
    renderWithProviders(<WeekCheckoutBudget busy={false} onDraft={onDraft} />);

    const summary = screen.getByText(i18n.t(copy.heading));
    expect(summary.closest("details")).not.toHaveAttribute("open");
    expect(onDraft).not.toHaveBeenCalled();
    await user.click(summary);
    expect(summary.closest("details")).toHaveAttribute("open");
    const amount = screen.getByRole("textbox", { name: i18n.t(copy.amount) });
    const currency = screen.getByRole("textbox", { name: i18n.t(copy.currency) });
    expect(amount).toHaveValue("");
    expect(currency).toHaveValue("");
    await user.click(screen.getByRole("button", { name: i18n.t(copy.draft) }));
    expect(onDraft).not.toHaveBeenCalled();

    await user.type(amount, " 12,50 ");
    await user.type(currency, "us");
    await user.keyboard("{Enter}");
    expect(onDraft).not.toHaveBeenCalled();
    await user.type(currency, "d{Enter}");
    expect(onDraft).toHaveBeenCalledTimes(1);
    expect(onDraft).toHaveBeenCalledWith({ amount: "12.50", currency: "USD" });
  });

  it("keeps the entered cap visible while generation is busy", async () => {
    const user = userEvent.setup();
    const onDraft = vi.fn();
    const { rerender } = renderWithProviders(<WeekCheckoutBudget busy={false} onDraft={onDraft} />);
    await user.click(screen.getByText(i18n.t(copy.heading)));
    const currency = screen.getByRole("textbox", { name: i18n.t(copy.currency) });
    await user.type(screen.getByRole("textbox", { name: i18n.t(copy.amount) }), "0");
    await user.type(currency, "eur");

    rerender(<WeekCheckoutBudget busy onDraft={onDraft} />);
    expect(screen.getByRole("button", { name: i18n.t(copy.draft) })).toBeDisabled();
    await user.keyboard("{Enter}");
    expect(onDraft).not.toHaveBeenCalled();

    rerender(<WeekCheckoutBudget busy={false} onDraft={onDraft} />);
    await user.keyboard("{Enter}");
    expect(onDraft).toHaveBeenCalledTimes(1);
    expect(onDraft).toHaveBeenCalledWith({ amount: "0", currency: "EUR" });
  });
});

describe("Week checkout budget review", () => {
  const reviewRegion = () => within(screen.getByRole("region", { name: i18n.t(copy.heading) }));
  const onRetry = vi.fn();
  const onUsePreference = vi.fn();

  beforeEach(() => {
    onRetry.mockClear();
    onUsePreference.mockClear();
  });

  it("presents the amount as a known subtotal and names the missing evidence", () => {
    renderWithProviders(<WeekCheckoutBudgetReview review={incomplete} stale={false} busy={false}
      onRetry={onRetry} onUsePreference={onUsePreference} />);

    const review = reviewRegion();
    expect(review.getByRole("heading", { name: i18n.t(copy.limit, { amount: "12", currency: "USD" }) })).toBeVisible();
    expect(review.getByRole("status")).toHaveTextContent("Checkout budget can’t be verified. This draft can’t be saved with this cap.");
    expect(review.getByText(i18n.t(copy.known, { amount: "6", currency: "USD" }))).toBeVisible();
    expect(review.getAllByRole("listitem").map((item) => item.textContent)).toEqual(["White beans", "Brown lentils"]);
    expect(review.getByText(i18n.t(copy.unknownSlots, { count: 2 }))).toBeVisible();
  });

  it.each([
    { status: "over_budget", cap: "9", packageTotal: "10", message: "Estimated checkout exceeds the required budget. This draft can’t be saved with this cap." },
    { status: "within_budget", cap: "0", packageTotal: "0", message: "Estimated checkout is within the required budget." },
  ] as const)("announces $status with the complete recorded package subtotal", ({ status, cap, packageTotal, message }) => {
    renderWithProviders(<WeekCheckoutBudgetReview review={{ ...period, amount: cap, currency: "USD", status, knownAmount: packageTotal }}
      stale={false} busy={false} onRetry={onRetry} onUsePreference={onUsePreference} />);

    const review = reviewRegion();
    expect(review.getByRole("status")).toHaveTextContent(message);
    expect(review.getByText(i18n.t(copy.known, { amount: packageTotal, currency: "USD" }))).toBeVisible();
    expect(review.queryByRole("list")).not.toBeInTheDocument();
  });

  it("withholds a subtotal when no package costs are known", () => {
    renderWithProviders(<WeekCheckoutBudgetReview review={{ ...incomplete, knownAmount: undefined }}
      stale={false} busy={false} onRetry={onRetry} onUsePreference={onUsePreference} />);

    const review = reviewRegion();
    expect(review.getByRole("status")).toHaveTextContent("Checkout budget can’t be verified.");
    expect(review.queryByText(/Known package subtotal/)).not.toBeInTheDocument();
  });

  it("clears stale evidence and gives distinct keyboard actions to retry or draft without a cap", async () => {
    const user = userEvent.setup();
    const { rerender } = renderWithProviders(<WeekCheckoutBudgetReview review={incomplete} stale busy
      onRetry={onRetry} onUsePreference={onUsePreference} />);

    const review = reviewRegion();
    expect(review.getByRole("status")).toHaveTextContent("Review the draft again to check the checkout budget.");
    expect(review.queryByText(/Known package subtotal|White beans|Meal slots with unknown cost/)).not.toBeInTheDocument();
    expect(review.getByRole("button", { name: i18n.t(copy.retry) })).toBeDisabled();
    expect(review.getByRole("button", { name: i18n.t(copy.usePreference) })).toBeDisabled();

    rerender(<WeekCheckoutBudgetReview review={incomplete} stale busy={false}
      onRetry={onRetry} onUsePreference={onUsePreference} />);
    await user.tab();
    expect(review.getByRole("button", { name: i18n.t(copy.retry) })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(onUsePreference).not.toHaveBeenCalled();
    await user.tab();
    expect(review.getByRole("button", { name: i18n.t(copy.usePreference) })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onUsePreference).toHaveBeenCalledTimes(1);
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
});
