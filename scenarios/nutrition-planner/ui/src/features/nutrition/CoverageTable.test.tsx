import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { create } from "@bufbuild/protobuf";
import { CoverageSliceSchema } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { CoverageTable, SwapNutrition } from "./CoverageTable";
import { renderWithProviders } from "../../test-utils";

beforeEach(async () => { await setLocale("en"); });

describe("CoverageTable", () => {
  it("exposes evidence, explains partial failures, and distinguishes unknown from measured zero", async () => {
    const user = userEvent.setup();
    const label = { label: "Product label", kind: "product_label", reference: "https://example.test/label" };
    const estimate = { label: "Unreviewed estimate", kind: "estimate", reference: "catalog:estimate:1" };
    const withheld = { label: "Untrusted source", reference: "javascript:alert(1)" };
    renderWithProviders(<CoverageTable coverage={create(CoverageSliceSchema, {
      nutrients: [
        {
          nutrientId: "sodium", unit: "mg", known: "2500", complete: false,
          targets: [{ lower: "unknown", upper: "2300", status: "fail", reason: "Known subtotal exceeds the upper bound", provenance: "user_assertion" }],
          unresolved: ["Lunch: missing food evidence", "Lunch: missing food evidence"],
          sources: [label, label, estimate, withheld],
        },
        {
          nutrientId: "protein", unit: "g", known: "86.5", complete: true,
          targets: [{ lower: "80", upper: "90", status: "pass", reason: "Complete total is within the configured bounds" }],
        },
        {
          nutrientId: "fiber", unit: "g", known: "8", complete: false,
          targets: [{ lower: "7", upper: "unknown", status: "pass", reason: "Known subtotal meets the lower bound" }],
        },
        { nutrientId: "vitamin_d", unit: "ug", known: "0", complete: true },
        { nutrientId: "vitamin_b12", unit: "ug", known: "unknown", complete: false },
      ],
      unresolved: ["Lunch needs a recipe", "Lunch needs a recipe"],
    })} />);
    expect(screen.getByText(i18n.t(strings.nutritionPage.maximum, { amount: "2,300 mg" }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.nutritionPage.outsideTarget))).toBeVisible();
    expect(screen.getAllByText(i18n.t(strings.nutritionPage.subtotal))).toHaveLength(2);
    expect(screen.getByText([i18n.t(strings.nutritionPage.minimum, { amount: "80 g" }), i18n.t(strings.nutritionPage.maximum, { amount: "90 g" })].join(" · "))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.nutritionPage.withinTarget))).toBeVisible();
    expect(screen.getByText([i18n.t(strings.nutritionPage.withinTarget), i18n.t(strings.nutritionPage.incompleteEvidence)].join(" · "))).toBeVisible();
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.evidenceFor, { nutrient: i18n.t(strings.nutritionPage.names.sodium) })));
    expect(screen.getByText(/Known subtotal exceeds the upper bound · user assertion/)).toBeVisible();
    expect(screen.getAllByText(/Lunch: missing food evidence/)).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Product label" })).toHaveAttribute("href", label.reference);
    const sources = within(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.nutrientSources) }));
    expect(sources.getAllByRole("listitem")).toHaveLength(3);
    expect(sources.getByText(/Unreviewed estimate.*catalog:estimate:1/)).toBeVisible();
    expect(sources.queryByRole("link", { name: "Untrusted source" })).not.toBeInTheDocument();

    await user.click(screen.getByText(i18n.t(strings.nutritionPage.moreNutrients)));
    expect(screen.getByText(/^0 µg$/)).toBeVisible();
    expect(screen.getByText(i18n.t(strings.nutritionPage.unknown))).toBeVisible();
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.contributors, { count: 1 })));
    expect(screen.getByText(/Lunch needs a recipe/)).toBeVisible();
  });
});

describe("SwapNutrition", () => {
  it("shows lost evidence, newly documented micro amounts and separate expected impact", async () => {
    const user = userEvent.setup();
    const before = create(CoverageSliceSchema, {
      nutrients: [
        { nutrientId: "protein", unit: "g", known: "41", complete: true },
        { nutrientId: "fat", unit: "g", known: "12", complete: true },
        { nutrientId: "sodium", unit: "mg", known: "400", complete: true },
        { nutrientId: "potassium", unit: "mg", known: "unknown", complete: false },
      ],
      unresolved: ["Old meal is missing potassium evidence", "Old meal is missing potassium evidence"],
    });
    const after = create(CoverageSliceSchema, {
      nutrients: [
        { nutrientId: "protein", unit: "g", known: "41", complete: false },
        { nutrientId: "sodium", unit: "mg", known: "unknown", complete: false },
        { nutrientId: "vitamin_b12", unit: "ug", known: "3.25", complete: true },
        { nutrientId: "potassium", unit: "mg", known: "unknown", complete: false },
      ],
      unresolved: ["Replacement is missing a source"],
    });
    const expectedBefore = create(CoverageSliceSchema, { nutrients: [{ nutrientId: "protein", unit: "g", known: "30", complete: true }] });
    const expectedAfter = create(CoverageSliceSchema, {
      nutrients: [{
        nutrientId: "protein", unit: "g", known: "35", complete: false,
        targets: [{ lower: "40", upper: "unknown", status: "unknown", reason: "Only partially evaluated" }],
      }],
    });
    renderWithProviders(<SwapNutrition changes={[{ date: "2026-09-18", before, after, expectedBefore, expectedAfter }]} />);
    const unchangedProtein = screen.getByText(/41 g →/, { selector: "dd" });
    expect(unchangedProtein).toHaveTextContent("41 g → 41 g");
    expect(within(unchangedProtein).getByText(i18n.t(strings.nutritionPage.incompleteEvidence))).toBeVisible();
    expect(screen.getByText(/12 g →/, { selector: "dd" })).toHaveTextContent("12 g → Unknown");
    expect(screen.queryByText(i18n.t(strings.nutritionPage.names.potassium))).not.toBeInTheDocument();
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.otherNutrientChanges)));
    expect(screen.getByText(/400 mg →/, { selector: "dd" })).toHaveTextContent("400 mg → Unknown");
    expect(screen.getByText(/^3\.25 µg$/)).toBeVisible();
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.reviewGaps)));
    expect(screen.getByText(/Old meal is missing potassium evidence/)).toHaveTextContent(i18n.t(strings.nutritionPage.before));
    expect(screen.getByText(/Replacement is missing a source/)).toHaveTextContent(i18n.t(strings.nutritionPage.after));
    await user.click(screen.getByText(i18n.t(strings.nutritionPage.expectedImpact)));
    expect(screen.getByText(/30 g →/, { selector: "dd" })).toHaveTextContent("30 g → 35 g");
    expect(screen.getByText(i18n.t(strings.nutritionPage.unresolvedTarget))).toBeVisible();
  });

  it("tells the user when a swap has no comparable amount or evidence changes", () => {
    const same = create(CoverageSliceSchema, { nutrients: [{ nutrientId: "protein", unit: "g", known: "30", complete: true }] });
    renderWithProviders(<SwapNutrition changes={[{ date: "2026-09-18", before: same, after: same }]} />);
    expect(screen.getByText(i18n.t(strings.nutritionPage.swapNoChange))).toBeVisible();
    expect(screen.queryByText(i18n.t(strings.nutritionPage.expectedImpact))).not.toBeInTheDocument();
  });
});
