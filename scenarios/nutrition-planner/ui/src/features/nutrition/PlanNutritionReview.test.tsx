import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { renderWithProviders, requireHTMLElement } from "../../test-utils";
import { PlanNutritionReview } from "./PlanNutritionReview";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import type { PlanDayNutritionFit } from "../../api/planning";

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

it("distinguishes deadline, exhausted search, and missing day evidence in draft review", async () => {
  await setLocale("en");
  const copy = en.planNutritionReview;
  const target = {
    nutrientId: "protein", unit: "g", known: "20", complete: true,
    unresolved: [], lower: "30", upper: "unknown", status: "fail",
    reason: "complete total is below the lower bound", provenance: "User-entered target", enforcement: "required",
  };
  const limits = { solverVersion: "beam-search-v1", choiceLimit: 20, beamWidth: 24, seconds: 2 };
  const days: PlanDayNutritionFit[] = [
    { date: "2026-12-01", status: "required_conflict", searchLimited: true, search: { ...limits, outcome: "timed_out" }, targets: [target] },
    { date: "2026-12-02", status: "required_conflict", searchLimited: false, search: { ...limits, outcome: "infeasible" }, targets: [target] },
    { date: "2026-12-03", status: "incomplete", searchLimited: false, targets: [{
      ...target, complete: false, status: "unknown", unresolved: ["Lunch · no food is specified"], reason: "a meal is unspecified",
    }] },
  ];
  const user = userEvent.setup();
  renderWithProviders(<PlanNutritionReview days={days} />);
  const review = within(screen.getByRole("region", { name: copy.region }));

  await user.click(review.getByText(copy.searchTimedOutTitle));
  expect(review.getByText(copy.searchTimedOut)).toBeVisible();
  await user.click(review.getByText(copy.searchInfeasibleTitle));
  expect(review.getByText(copy.searchInfeasible)).toBeVisible();
  await user.click(review.getByText(copy.incomplete));
  expect(review.getByText(/Known subtotal 20 g/)).toBeVisible();
  expect(review.queryByText(copy.withinBounds)).toBeNull();

  const firstDay = requireHTMLElement(review.getByText(copy.searchTimedOutTitle).closest("details"), "timed-out search details");
  await user.click(within(firstDay).getByText(copy.searchDetails));
  expect(within(firstDay).getByText(/up to 20 choices per slot.*24 combinations.*2 seconds/)).toBeVisible();
});

it("keeps absent totals, unrestricted bounds, advisory targets, and limited search explicit", async () => {
  await setLocale("en");
  const copy = en.planNutritionReview;
  const { rerender } = renderWithProviders(<PlanNutritionReview days={[]} />);
  expect(screen.queryByRole("region", { name: copy.region })).not.toBeInTheDocument();

  rerender(<PlanNutritionReview days={[
    {
      date: "2026-12-01", status: "historical", searchLimited: false,
      search: { solverVersion: "beam-search-v1", choiceLimit: 10, beamWidth: 8, seconds: 1, outcome: "bounded" },
      targets: [{ nutrientId: "selenium", unit: "ug", known: "unknown", complete: true,
        unresolved: [], lower: "unknown", upper: "unknown", status: "unknown", reason: "No target is configured",
        provenance: "User-entered target", enforcement: "advisory" }],
    },
    {
      date: "2026-12-02", status: "incomplete", searchLimited: true,
      targets: [{ nutrientId: "fiber", unit: "g", known: "4", complete: false,
        unresolved: ["Dinner · unknown grain"], lower: "unknown", upper: "30", status: "unknown",
        reason: "Only a known subtotal is available", provenance: "User-entered target", enforcement: "preferred" }],
    },
  ]} />);

  const review = within(screen.getByRole("region", { name: copy.region }));
  await userEvent.click(review.getByText(/Tue, Dec 1/));
  await userEvent.click(review.getByText(/Wed, Dec 2/));
  expect(review.getByText(/No bounds available/)).toBeVisible();
  expect(review.getByText(/No confirmed total/)).toBeVisible();
  expect(review.getByText(/preferred · At most 30 g/)).toBeVisible();
  expect(review.getByText(copy.searchLimited)).toBeVisible();
  const details = requireHTMLElement(review.getByText(copy.searchDetails).closest("details"), "search details");
  await userEvent.click(within(details).getByText(copy.searchDetails));
  expect(within(details).getByText(copy.searchBoundedTitle)).toBeVisible();
});
