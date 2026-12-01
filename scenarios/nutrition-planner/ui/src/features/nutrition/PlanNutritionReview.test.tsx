import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { PlanNutritionReview } from "./PlanNutritionReview";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";

it("shows a required conflict and its confirmed subtotal even with missing ingredients", async () => {
  await setLocale("en");
  renderWithProviders(<PlanNutritionReview days={[{
    date: "2026-12-01",
    status: "required_conflict",
    searchLimited: true,
    targets: [{
      nutrientId: "sodium", unit: "mg", known: "2400", complete: false,
      unresolved: ["Lunch · unpinned dressing"], lower: "unknown", upper: "2300",
      status: "fail", reason: "known subtotal exceeds the upper bound",
      provenance: "User-entered target", enforcement: "required",
    }],
  }]} />);
  const review = within(screen.getByRole("region", { name: en.planNutritionReview.region }));
  expect(review.getByText(en.planNutritionReview.requiredConflict)).toBeVisible();
  expect(review.getByText(en.planNutritionReview.searchLimited)).toBeVisible();
  expect(review.getByText(/At most 2300 mg/)).toBeVisible();
  expect(review.getByText(/Known subtotal 2400 mg/)).toBeVisible();
  await userEvent.click(review.getByText(en.planNutritionReview.missingEvidence.replace("{{amount}}", "1")));
  expect(review.getByText(/unpinned dressing/)).toBeVisible();
});
