import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { InventoryEvent } from "../../api/inventory";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { LeftoverReview } from "./LeftoverReview";

const inventory = vi.hoisted(() => ({
  listInventoryBatches: vi.fn(),
  listInventoryEvents: vi.fn(),
  consumeInventoryBatchPortion: vi.fn(),
  undoInventoryBatchPortion: vi.fn(),
}));
const getPlan = vi.hoisted(() => vi.fn());
const getPreparedCoverage = vi.hoisted(() => vi.fn());
vi.mock("../../api/inventory", () => inventory);
vi.mock("../../api/nutrition", () => ({
  getCoverage: vi.fn().mockResolvedValue([{ mealIntakes: [], preparedIntakes: [] }]),
  recordPreparedIntake: vi.fn(),
  undoPreparedIntake: vi.fn(),
}));
vi.mock("../../api/planning", () => ({ getPlan, getPreparedCoverage }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "test" }) }));

describe("Prepared portions", () => {
  it.each(["en", "ar", "ja"])("uses the pinned batch and reverses the recorded portion in %s", async (locale) => {
    await i18n.changeLanguage(locale);
    const meal = { date: "2026-12-02", slotName: "lunch", recipeId: "beans", recipeRevision: 2, recipeName: "Smoky beans", quantity: "1", householdQuantity: "2", leftoverSourceDate: "2026-11-30", leftoverSourceSlot: "dinner" };
    getPlan.mockResolvedValue({ draft: { currentRevision: 1n, occurrences: [meal], unresolved: [] } });
    const matched = { id: "cook-session:planned.2026-11-30.64696e6e6572.matched", recipeId: "beans", recipeRevision: 2n, availableAmount: "3", yieldAmount: "3", unit: "servings" };
    inventory.listInventoryBatches.mockResolvedValue([
      { ...matched, id: "cook-session:planned.2026-11-29.64696e6e6572.other" },
      { ...matched, id: "cook-session:planned.2026-11-30.64696e6e6572.old-revision", recipeRevision: 1n },
      matched,
    ]);
    let events: Partial<InventoryEvent>[] = [];
    inventory.listInventoryEvents.mockImplementation(() => Promise.resolve(events));
    getPreparedCoverage.mockImplementation(() => Promise.resolve({ revision: 1n, groups: [{
      source: { date: meal.leftoverSourceDate, slotName: meal.leftoverSourceSlot }, recipeId: meal.recipeId, recipeName: meal.recipeName,
      actual: "3", planned: "3", available: "3", unit: "servings", batchIds: [matched.id],
      reservations: [{ meal, planned: "2", covered: "2", taken: events.at(-1)?.id?.includes(":serve:") ? "2" : "0", shortfall: "0" }],
    }] }));
    inventory.consumeInventoryBatchPortion.mockImplementation((input) => {
      events = [{ id: input.eventId, amount: input.amount, unit: input.unit, batchId: input.batchId, recipeId: input.recipeId }];
      return Promise.resolve({ ...matched, availableAmount: "1" });
    });
    inventory.undoInventoryBatchPortion.mockImplementation((input) => {
      events = [...events, { id: input.eventId }];
      return Promise.resolve(matched);
    });
    const user = userEvent.setup();
    renderWithProviders(<LeftoverReview date={meal.date} slot={meal.slotName} returnPath="/week" />);
    expect(await screen.findAllByRole("button", { name: i18n.t(strings.leftoverReview.take, { amount: i18n.t(strings.week.portionOther, { amount: "2" }) }) })).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.leftoverReview.take, { amount: i18n.t(strings.week.portionOther, { amount: "2" }) }) }));
    expect(inventory.consumeInventoryBatchPortion).toHaveBeenCalledWith({ workspaceId: "test", eventId: "plan-portion:2026-12-02:lunch:serve:0", recipeId: "beans", batchId: matched.id, amount: "2", unit: "servings" });
    expect(await screen.findByText(i18n.t(strings.leftoverReview.taken, { amount: i18n.t(strings.week.portionOther, { amount: "2" }) }))).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.leftoverReview.undo) }));
    expect(inventory.undoInventoryBatchPortion).toHaveBeenCalledWith({ workspaceId: "test", eventId: "plan-portion:2026-12-02:lunch:undo:0", recipeId: "beans", batchId: matched.id, amount: "2", unit: "servings" });
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.leftoverReview.take, { amount: i18n.t(strings.week.portionOther, { amount: "2" }) }) }));
    expect(inventory.consumeInventoryBatchPortion).toHaveBeenLastCalledWith(expect.objectContaining({ eventId: "plan-portion:2026-12-02:lunch:serve:1" }));
  });

  it.each([true, false])("blocks serving a measured shortfall, including when editable is %s", async (canRepair) => {
    await i18n.changeLanguage("en");
    const meal = { date: "2026-12-01", slotName: "lunch", recipeId: "tofu", recipeName: "Sesame tofu", leftoverSourceDate: "2026-11-30" };
    const batch = { id: "tofu-batch", recipeId: "tofu", recipeRevision: 1n, availableAmount: "3", yieldAmount: "3", unit: "servings" };
    const back = "/week?workspace=test&start=2026-11-30&date=2026-12-01#prepared-shortfall";
    getPlan.mockResolvedValue({ draft: { currentRevision: 1n, occurrences: [meal], unresolved: [] } });
    getPreparedCoverage.mockResolvedValue({ revision: 1n, groups: [{
      source: { date: "2026-11-30", slotName: "dinner" }, recipeId: meal.recipeId, recipeName: meal.recipeName,
      actual: "3", planned: "4", available: "3", unit: "servings", batchIds: [batch.id],
      reservations: [{ meal, planned: "2", covered: "1", taken: "0", shortfall: "1", canRepair }],
    }] });
    inventory.listInventoryBatches.mockResolvedValue([batch]);
    inventory.listInventoryEvents.mockResolvedValue([]);
    renderWithProviders(<LeftoverReview date={meal.date} slot={meal.slotName} returnPath={back} />);
    expect(await screen.findByText(i18n.t(strings.preparedShortfall.coverage, { covered: "1", planned: "2" }))).toBeVisible();
    const repair = screen.queryByRole("link", { name: i18n.t(strings.preparedShortfall.review) });
    if (canRepair) expect(repair).toHaveAttribute("href", back);
    else expect(repair).toBeNull();
    expect(screen.queryByRole("button", { name: /^Take/ })).toBeNull();
    expect(getPreparedCoverage).toHaveBeenLastCalledWith({ workspaceId: "test", fromDate: meal.date, toDate: meal.date }, { fresh: true });
  });

  it("uses only the reserved amount after resize while preserving the residual", async () => {
    await i18n.changeLanguage("en");
    const meal = { date: "2026-12-01", slotName: "lunch", recipeId: "tofu", recipeName: "Sesame tofu", leftoverSourceDate: "2026-11-30" };
    const batch = { id: "tofu-batch", recipeId: "tofu", recipeRevision: 1n, availableAmount: "3", yieldAmount: "3", unit: "servings" };
    getPlan.mockResolvedValue({ draft: { currentRevision: 2n, occurrences: [meal], unresolved: [{ ...meal, code: "prepared_portion_shortfall", householdQuantity: "1" }] } });
    getPreparedCoverage.mockResolvedValue({ revision: 2n, groups: [{
      source: { date: "2026-11-30", slotName: "dinner" }, recipeId: meal.recipeId, recipeName: meal.recipeName,
      actual: "3", planned: "3", available: "3", unit: "servings", batchIds: [batch.id],
      reservations: [{ meal, planned: "1", covered: "1", taken: "0.1", shortfall: "0" }],
    }] });
    inventory.listInventoryBatches.mockResolvedValue([batch]);
    inventory.listInventoryEvents.mockResolvedValue([]);
    inventory.consumeInventoryBatchPortion.mockResolvedValue(batch);
    const user = userEvent.setup();
    renderWithProviders(<LeftoverReview date={meal.date} slot={meal.slotName} returnPath="/week" />);
    expect(await screen.findByText(i18n.t(strings.preparedShortfall.unresolvedCount, { amount: "1" }))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.leftoverReview.take, { amount: i18n.t(strings.week.portionOther, { amount: "0.9" }) }) }));
    expect(inventory.consumeInventoryBatchPortion).toHaveBeenLastCalledWith(expect.objectContaining({ batchId: batch.id, amount: "0.9" }));
  });
});
