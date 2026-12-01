import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { InventoryEvent } from "../../api/inventory";
import { renderWithProviders } from "../../test-utils";
import { LeftoverReview } from "./LeftoverReview";

const inventory = vi.hoisted(() => ({
  listInventoryBatches: vi.fn(),
  listInventoryEvents: vi.fn(),
  consumeInventoryBatchPortion: vi.fn(),
  undoInventoryBatchPortion: vi.fn(),
}));
const getPlan = vi.hoisted(() => vi.fn());
vi.mock("../../api/inventory", () => inventory);
vi.mock("../../api/planning", () => ({ getPlan }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "test" }) }));

describe("Prepared portions", () => {
  it("uses the actual batch from the pinned source and reverses the same recorded portion", async () => {
    const meal = { date: "2026-12-02", slotName: "lunch", recipeId: "beans", recipeRevision: 2, recipeName: "Smoky beans", quantity: "1", householdQuantity: "2", leftoverSourceDate: "2026-11-30", leftoverSourceSlot: "dinner" };
    getPlan.mockResolvedValue({ draft: { occurrences: [meal] } });
    const matched = { id: "cook-session:planned.2026-11-30.64696e6e6572.matched", recipeId: "beans", recipeRevision: 2n, availableAmount: "3", yieldAmount: "3", unit: "servings" };
    inventory.listInventoryBatches.mockResolvedValue([
      { ...matched, id: "cook-session:planned.2026-11-29.64696e6e6572.other" },
      { ...matched, id: "cook-session:planned.2026-11-30.64696e6e6572.old-revision", recipeRevision: 1n },
      matched,
    ]);
    let events: Partial<InventoryEvent>[] = [];
    inventory.listInventoryEvents.mockImplementation(async () => events);
    inventory.consumeInventoryBatchPortion.mockImplementation(async (input) => {
      events = [{ id: input.eventId, amount: input.amount, unit: input.unit, batchId: input.batchId, recipeId: input.recipeId }];
      return { ...matched, availableAmount: "1" };
    });
    inventory.undoInventoryBatchPortion.mockImplementation(async (input) => {
      events = [...events, { id: input.eventId }];
      return matched;
    });
    const user = userEvent.setup();
    renderWithProviders(<LeftoverReview date={meal.date} slot={meal.slotName} returnPath="/week" />);
    expect(await screen.findAllByRole("button", { name: "Take 2 servings" })).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Take 2 servings" }));
    expect(inventory.consumeInventoryBatchPortion).toHaveBeenCalledWith({ workspaceId: "test", eventId: "plan-portion:2026-12-02:lunch:serve:0", recipeId: "beans", batchId: matched.id, amount: "2", unit: "servings" });
    expect(await screen.findByText("2 servings taken from prepared stock.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Undo portion" }));
    expect(inventory.undoInventoryBatchPortion).toHaveBeenCalledWith({ workspaceId: "test", eventId: "plan-portion:2026-12-02:lunch:undo:0", recipeId: "beans", batchId: matched.id, amount: "2", unit: "servings" });
    await user.click(await screen.findByRole("button", { name: "Take 2 servings" }));
    expect(inventory.consumeInventoryBatchPortion).toHaveBeenLastCalledWith(expect.objectContaining({ eventId: "plan-portion:2026-12-02:lunch:serve:1" }));
  });
});
