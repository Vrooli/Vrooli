import { recordActivity, deleteActivity } from "../api/activity";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { recordIntake, setMealIntake } from "../api/nutrition";
import { recordInventoryEvent } from "../api/inventory";
import { parseCapture, parseMovement } from "./capture";
import { QuickCapture } from "./QuickCapture";

vi.mock("../api/activity", () => ({ recordActivity: vi.fn(), deleteActivity: vi.fn(), listActivities: () => Promise.resolve([{ id: "a", description: "Lunch walk", energyKcal: "130" }]) }));
vi.mock("../api/workspace", () => ({ ensureWorkspace: () => Promise.resolve({ id: "w" }) }));
vi.mock("../api/nutrition", () => ({ recordIntake: vi.fn(), setMealIntake: vi.fn(), getCoverage: () => Promise.resolve([]) }));
vi.mock("../api/planning", () => ({ getPlan: ({ fromDate }: { fromDate: string }) => Promise.resolve({ draft: { currentRevision: 4n,
  occurrences: [{ date: fromDate, recipeId: "r", recipeRevision: 2, recipeName: "Rice", slotName: "Lunch", quantity: "2" }] } }) }));
vi.mock("../api/inventory", () => ({ recordInventoryEvent: vi.fn(), listInventoryEvents: () => Promise.resolve([
  { id: "event", lotId: "lot", itemId: "tofu", storage: "fridge", kind: "assertion" },
]) }));
beforeEach(() => setLocale("en"));
afterEach(() => { cleanup(); vi.clearAllMocks(); });

it("keeps exercise separate from food", () => {
  expect(parseCapture("ran 350 kcal").kind).toBe("activity");
  expect(parseCapture("banana, 100 cal")).toEqual({ kind: "intake", amount: "100", label: "banana" });
  expect(parseCapture("ran out of rice").kind).toBe("stock");
});

it("previews a shortcut before logging energy", async () => {
  const close = vi.fn();
  const user = userEvent.setup();
  renderWithProviders(<QuickCapture onClose={close} />);
  await user.click(screen.getByRole("button", { name: "350 kcal" }));
  expect(recordIntake).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Log it" }));
  await waitFor(() => expect(close).toHaveBeenCalled());
  expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w", nutrientId: "energy_kcal", amount: "350", unit: "kcal" }));
});

it("pins the planned meal and checks for an existing intake", async () => {
  renderWithProviders(<QuickCapture onClose={vi.fn()} />);
  await userEvent.click(await screen.findByRole("button", { name: /I ate the Rice/ }));
  await waitFor(() => expect(setMealIntake).toHaveBeenCalledWith(expect.objectContaining({
    recipeRevision: 2n, expectedPlanRevision: 4n, slotName: "Lunch", quantity: "2", expectedIntake: {},
  })));
});

it("marks the existing lot out with its original storage", async () => {
  renderWithProviders(<QuickCapture onClose={vi.fn()} />);
  await userEvent.click(screen.getByRole("button", { name: /out of tofu/ }));
  await userEvent.click(screen.getByRole("button", { name: "Update kitchen" }));
  await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({
    itemId: "tofu", storage: "fridge", lotId: "lot", amountMode: "out", stockDraftBase: { latestEventId: "event", matchingEventIds: [] },
  })));
});

it("logs a run without estimating calories from distance", async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  renderWithProviders(<QuickCapture onClose={close} />);
  await user.click(screen.getByRole("button", { name: /ran 7 miles/ }));
  await user.click(screen.getByRole("button", { name: "Log movement" }));
  await waitFor(() => expect(close).toHaveBeenCalled());
  expect(recordActivity).toHaveBeenCalledWith(expect.objectContaining({ description: "ran 7 miles", energyKcal: undefined }));
  expect(recordIntake).not.toHaveBeenCalled();
});

it("keeps the movement sheet open to review records and remove them", async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  renderWithProviders(<QuickCapture movement onClose={close} />);
  await user.click(screen.getByRole("button", { name: "30 min cycle" }));
  await user.type(screen.getByRole("textbox"), " 152 kcal");
  await user.click(screen.getByRole("button", { name: "Log movement" }));
  await waitFor(() => expect(recordActivity).toHaveBeenCalledWith(expect.objectContaining({ description: "30 min cycle", energyKcal: "152" })));
  expect(close).not.toHaveBeenCalled();
  await user.click(await screen.findByRole("button", { name: "Remove Lunch walk" }));
  await waitFor(() => expect(deleteActivity).toHaveBeenCalledWith("w", "a"));
  expect(recordIntake).not.toHaveBeenCalled();
});

it("accepts a calorie-only movement entry and refuses ambiguous or invalid amounts", () => {
  expect(parseMovement("480")).toMatchObject({ energyKcal: "480", valid: true });
  expect(parseMovement("walk 10 km")).toMatchObject({ energyKcal: undefined, valid: true });
  for (const input of ["ran -20 kcal", "100 calories 20 cal", "1234567", "cycle 4.0001 kcal"]) {
    expect(parseMovement(input).valid).toBe(false);
  }
});
