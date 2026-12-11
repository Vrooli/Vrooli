import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import type { previewSwap, ShoppingLine } from "../../api/planning";
import { ExploreReplacementReview } from "./ExploreReplacementReview";

type ReplacementPreview = Awaited<ReturnType<typeof previewSwap>>["preview"];

const shoppingLine = (overrides: Partial<ShoppingLine>): ShoppingLine => ({
  key: "rice", label: "Rice", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown",
  sourceRecipeIds: [], checked: false, haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
  ...overrides,
});

const impact = (overrides: Partial<ReplacementPreview> = {}): ReplacementPreview => ({
  draft: { occurrences: [], unresolved: [], inputReferences: [], runId: "test", seed: 1, currentRevision: 1n },
  changes: [{ date: "2026-12-02", slotName: "dinner", beforeName: "Soup", afterName: "Tofu bowl" }],
  nutritionChanges: [],
  shoppingChanges: [],
  relatedOccurrences: [],
  preparedBatchImpacts: [],
  ...overrides,
});

describe("ExploreReplacementReview", () => {
  it("explains shopping, dependent-meal, and prepared-portion effects, including unknown evidence", async () => {
    await setLocale("en");
    const confirm = vi.fn();
    const close = vi.fn();
    renderWithProviders(<ExploreReplacementReview recipeName="Tofu bowl" date="2026-12-02" slotName="dinner"
      busy={false} onConfirm={confirm} onClose={close} preview={impact({
        shoppingChanges: [
          { key: "rice", before: shoppingLine({ label: "Rice", need: "unknown", stock: "3 kg", price: "unknown" }), after: shoppingLine({ label: "Rice", need: "4 kg", stock: "unknown", price: "$2" }) },
          { key: "oil" },
        ],
        relatedOccurrences: [
          { date: "2026-12-03", slotName: "lunch", recipeName: "Rice bowl", recipeRevision: 4, locked: true },
          { date: "2026-12-04", slotName: "dinner", recipeName: "Tofu wrap", recipeRevision: 1, locked: false },
        ],
        preparedBatchImpacts: [{ batchId: "batch-1", recipeId: "tofu", recipeName: "Tofu bowl", recipeRevision: 2, available: "1", unit: "portion" }],
      })} />);

    const review = screen.getByRole("dialog", { name: i18n.t(strings.explore.reviewReplacement) });
    expect(within(review).getByText(/Tofu bowl will replace the planned meal/)).toBeVisible();
    expect(within(review).getByRole("region", { name: i18n.t(strings.explore.shoppingImpact) })).toBeVisible();
    expect(within(review).getByText(/Rice.*unknown.*4 kg.*unknown.*\$2/)).toBeVisible();
    expect(within(review).getByText(/oil.*unknown/)).toBeVisible();
    expect(within(review).getByText(/Rice bowl.*locked/)).toBeVisible();
    expect(within(review).getByText(/Tofu wrap/)).toBeVisible();
    expect(within(review).getByRole("region", { name: i18n.t(strings.explore.preparedImpact) })).toHaveTextContent("1 portion");

    await userEvent.click(within(review).getByRole("button", { name: i18n.t(strings.actions.confirmReplacement) }));
    expect(confirm).toHaveBeenCalledOnce();
  });

  it("disables replacement and close actions while an apply is in progress", async () => {
    await setLocale("en");
    const confirm = vi.fn();
    const close = vi.fn();
    renderWithProviders(<ExploreReplacementReview recipeName="Tofu bowl" date="2026-12-02" slotName="dinner"
      busy onConfirm={confirm} onClose={close} preview={impact()} />);
    const review = screen.getByRole("dialog", { name: i18n.t(strings.explore.reviewReplacement) });
    const confirmButton = within(review).getByRole("button", { name: i18n.t(strings.actions.applying) });
    const keepButton = within(review).getByRole("button", { name: i18n.t(strings.actions.keepMeal) });
    expect(confirmButton).toBeDisabled();
    expect(keepButton).toBeDisabled();
    await userEvent.keyboard("{Escape}");
    expect(confirm).not.toHaveBeenCalled();
    expect(close).not.toHaveBeenCalled();
  });
});
