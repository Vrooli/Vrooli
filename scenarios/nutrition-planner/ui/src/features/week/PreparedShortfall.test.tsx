import { Code, ConnectError } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { PlanDraft } from "../../api/planning";
import { selectors } from "../../consts/selectors";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { PreparedShortfall } from "./PreparedShortfall";

const planning = vi.hoisted(() => ({
  getPreparedCoverage: vi.fn(),
  previewPreparedRepair: vi.fn(),
  applyPlan: vi.fn(),
  exploreRecipes: vi.fn(),
}));
vi.mock("../../api/planning", () => planning);

const source = { date: "2026-11-30", slotName: "dinner" };
const meal = { date: "2026-12-01", slotName: "lunch" };
const group = {
  source, recipeId: "tofu", recipeName: "Sesame tofu", recipeRevision: 1, unit: "servings",
  batchIds: ["recorded-batch"], planned: "4", actual: "3", available: "3", shortfall: "1",
  reservations: [
    { meal: source, planned: "2", covered: "2", taken: "0", shortfall: "0", locked: true, canRepair: false },
    { meal, planned: "2", covered: "1", taken: "0", shortfall: "1", locked: false, canRepair: true },
  ],
};
const resized = {
  ...group, shortfall: "0",
  reservations: [group.reservations[0], { ...group.reservations[1], meal, planned: "1", covered: "1", shortfall: "0", canRepair: false }],
};
const draft: PlanDraft = { occurrences: [], unresolved: [], inputReferences: [], runId: "", seed: 0, currentRevision: 1n };
const residual = { ...meal, code: "prepared_portion_shortfall", message: "Some planned portions still need a meal.", quantity: "0", householdQuantity: "1" };
const revised = { ...draft, unresolved: [residual] };

function renderSection(saved = draft) {
  const onRefresh = vi.fn().mockResolvedValue(undefined);
  renderWithProviders(<PreparedShortfall draft={saved} workspaceId="fixture" fromDate={source.date} toDate="2026-12-06" disabled={false} onRefresh={onRefresh} onSelectMeal={vi.fn()} />);
  return onRefresh;
}

beforeEach(async () => {
  await setLocale("en");
  vi.resetAllMocks();
  planning.getPreparedCoverage.mockResolvedValue({ revision: 1n, groups: [group] });
  planning.previewPreparedRepair.mockResolvedValue({ revision: 1n, preview: { draft: revised, before: group, after: resized, shoppingChanges: [] } });
  planning.applyPlan.mockResolvedValue({ revision: 2n });
});

const copy = strings.preparedShortfall;

describe("prepared shortfall follow-through", () => {
  it("uses the released responsive dialog and restores focus when dismissed", async () => {
    const user = userEvent.setup();
    renderSection();
    const trigger = await screen.findByRole("button", { name: /review shortfall for/i });
    await user.click(trigger);
    const dialog = screen.getByTestId(selectors.weekActions.preparedRepairDialog);
    expect(dialog.closest("[data-rcl-responsive-dialog]")).toBeInTheDocument();
    expect(dialog).toHaveAttribute("aria-modal", "true");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it("shows the donor first and requires a preview before reducing the dependent meal", async () => {
    const onRefresh = renderSection();
    const user = userEvent.setup();
    const panel = await screen.findByRole("region", { name: i18n.t(copy.heading) });
    expect(within(panel).getByText(i18n.t(copy.coverage, { covered: "2", planned: "2" }))).toBeVisible();
    expect(within(panel).getByText(i18n.t(copy.short, { amount: "1" }))).toBeVisible();
    expect(within(panel).getByRole("link", { name: i18n.t(copy.reviewBatch) }).getAttribute("href")).toContain("serveDate=2026-11-30&serveSlot=dinner");
    await user.click(within(panel).getByRole("button", { name: /review shortfall for/i }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /keep the available portion/i }));
    await user.click(within(dialog).getByRole("button", { name: i18n.t(copy.preview) }));
    expect(await within(dialog).findByText(/1 of 1 covered/)).toBeVisible();
    expect(within(dialog).getByText(/1 still unresolved/)).toBeVisible();
    expect(planning.applyPlan).not.toHaveBeenCalled();
    expect(planning.previewPreparedRepair).toHaveBeenLastCalledWith({ workspaceId: "fixture", source, meal, expectedRevision: 1n, action: "reduce" });
    await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.week.applySwap) }));
    expect(planning.applyPlan).toHaveBeenLastCalledWith({ workspaceId: "fixture", expectedRevision: 1n, draft: revised });
    await waitFor(() => expect(onRefresh).toHaveBeenCalledOnce());
  });

  it("holds the residual visible after a reload and only offers serving the covered meal", async () => {
    planning.getPreparedCoverage.mockResolvedValue({ revision: 1n, groups: [resized] });
    renderSection(revised);
    expect(await screen.findByText(i18n.t(copy.unresolvedCount, { amount: "1" }))).toBeVisible();
    expect(screen.getByRole("link", { name: i18n.t(copy.reviewPortion) }).getAttribute("href")).toContain("serveDate=2026-12-01&serveSlot=lunch");
    expect(screen.queryByRole("button", { name: /review shortfall/i })).toBeNull();
  });

  it("pins a replacement revision and recovers from a stale preview without saving", async () => {
    planning.exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "salad", name: "Lentil salad", recipeRevision: 7n }] });
    planning.previewPreparedRepair.mockRejectedValue(new ConnectError("Changed stock", Code.Aborted));
    const onRefresh = renderSection();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /review shortfall for/i }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /choose a separate meal/i }));
    await within(dialog).findByRole("option", { name: "Lentil salad" });
    await user.selectOptions(within(dialog).getByRole("combobox"), "salad");
    await user.click(within(dialog).getByRole("button", { name: i18n.t(copy.preview) }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("The plan or stock changed.");
    expect(planning.applyPlan).not.toHaveBeenCalled();
    expect(planning.previewPreparedRepair).toHaveBeenLastCalledWith({ workspaceId: "fixture", source, meal, expectedRevision: 1n,
      action: "replace", replacementRecipeId: "salad", replacementRecipeRevision: 7n });
    await user.click(within(dialog).getByRole("button", { name: /review latest/i }));
    expect(onRefresh).toHaveBeenCalledOnce();
  });

  it("makes an entirely unresolved meal explicit in preview", async () => {
    planning.previewPreparedRepair.mockResolvedValue({ revision: 1n, preview: {
      draft: { ...draft, unresolved: [{ ...residual, householdQuantity: "2" }] }, before: group, after: { ...resized, reservations: [resized.reservations[0]] }, shoppingChanges: [],
    } });
    renderSection();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /review shortfall for/i }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /leave the whole meal unresolved/i }));
    await user.click(within(dialog).getByRole("button", { name: i18n.t(copy.preview) }));
    expect(await within(dialog).findByText(i18n.t(copy.unresolvedCount, { amount: "2" }), { exact: false })).toBeVisible();
    expect(planning.previewPreparedRepair).toHaveBeenLastCalledWith({ workspaceId: "fixture", source, meal, expectedRevision: 1n, action: "unresolved" });
  });
});
