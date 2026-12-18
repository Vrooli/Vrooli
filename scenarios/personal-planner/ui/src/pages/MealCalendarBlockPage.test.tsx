import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { MealCalendarBlockPage } from "./MealCalendarBlockPage";
import { renderWithProviders } from "../test-utils";

const api = vi.hoisted(() => ({
  lookupCalendarEventByIdempotencyKey: vi.fn(),
  createCalendarEvent: vi.fn(),
  updateCalendarEvent: vi.fn(),
  setCalendarEventCanceled: vi.fn(),
  CalendarEventRequestError: class CalendarEventRequestError extends Error { constructor(readonly status: number) { super("calendar rejected the request"); } },
}));
vi.mock("../api/calendar", () => api);

const origin = {
  workspace_id: "demo-workspace", planned_date: "2026-11-02", slot: "dinner", purpose: "cook",
  plan_revision: "3", recipe_id: "tofu", recipe_revision: "2", method_id: "stovetop", timezone: "America/New_York",
};
const existing = {
  id: "calendar-79", title: "Cook tofu", subject: "Nooch", notes: "Nooch plan revision 3",
  timezone: "America/New_York", availability: "busy", all_day: false, meal_origin: origin,
  start_at: "2026-11-03T22:00:00.000Z", end_at: "2026-11-03T22:30:00.000Z", revision: 1,
};

function showBlock(extra = "") {
  return renderWithProviders(<MealCalendarBlockPage />, {
    routerEntries: ["/plan/meal-block#workspace=demo-workspace&date=2026-11-02&slot=dinner&kind=cook&title=Cook+tofu&revision=3&minutes=30&recipe=tofu&recipeRevision=2&method=stovetop&timezone=America%2FNew_York" + extra],
  });
}

const nutritionOrigin = {
  contract_version: 1 as const, workspace_id: "demo-workspace", source_event_id: "cook:2026-11-01:dinner",
  event_kind: "cook" as const, plan_revision: "3", recipe_id: "tofu", recipe_revision: "2",
};
const acceptedNutritionEvent = { ...existing, id: "nutrition-calendar-3", start_at: "2026-11-01T05:30:00.000Z", end_at: "2026-11-01T06:00:00.000Z", meal_origin: undefined, nutrition_origin: { ...nutritionOrigin, source_event_id: "cook:2026-11-01:dinner" } };

function showTypedBlock(extra = "") {
  return renderWithProviders(<MealCalendarBlockPage />, {
    routerEntries: ["/plan/meal-block#contract=nutrition.v1&workspace=demo-workspace&date=2026-11-01&slot=dinner&kind=cook&title=Cook+tofu&revision=3&minutes=30&recipe=tofu&recipeRevision=2&method=stovetop&timezone=America%2FNew_York&sourceEvent=cook%3A2026-11-01%3Adinner" + extra],
  });
}

describe("Nooch meal calendar block", () => {
  beforeEach(async () => { vi.resetAllMocks(); await setLocale("en"); });

  it("reconciles a lost create response by the original task key", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(null).mockResolvedValueOnce(null).mockResolvedValueOnce(existing);
    api.createCalendarEvent.mockRejectedValueOnce(new Error("response lost"));
    const user = userEvent.setup();
    showBlock();
    const submit = await screen.findByRole("button", { name: "Add to calendar" });
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText(i18n.t(strings.mealCalendar.time)), { target: { value: "17:00" } });
    await user.click(submit);
    expect(await screen.findByRole("alert")).toHaveTextContent("could not be confirmed");
    expect(submit).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Check calendar status" }));
    expect(await screen.findByRole("heading", { name: "Scheduled meal block" })).toBeInTheDocument();
    expect(screen.getByText(/Review the meal and any leftover dependencies/)).toBeInTheDocument();
    expect(api.createCalendarEvent).toHaveBeenCalledTimes(1);
    const key = "nooch.demo-workspace~2026-11-02~dinner~cook";
    expect(api.createCalendarEvent).toHaveBeenCalledWith(expect.objectContaining({ title: "Cook tofu", timezone: "America/New_York" }), key, origin);
    expect(api.lookupCalendarEventByIdempotencyKey).toHaveBeenLastCalledWith(key);
  });

  it("confirms a move across meal dates and observes a subsequent cancellation", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(existing).mockResolvedValueOnce({ ...existing, revision: 3, canceled: true });
    api.updateCalendarEvent.mockResolvedValueOnce({ ...existing, revision: 2 });
    api.setCalendarEventCanceled.mockResolvedValueOnce(undefined);
    const user = userEvent.setup();
    showBlock();
    const submit = await screen.findByRole("button", { name: "Save calendar time" });
    await user.click(submit);
    expect(await screen.findByRole("alert")).toHaveTextContent("Confirm");
    expect(api.updateCalendarEvent).not.toHaveBeenCalled();
    await user.click(screen.getByRole("checkbox", { name: /Move only calendar time/ }));
    await user.click(submit);
    await waitFor(() => expect(api.updateCalendarEvent).toHaveBeenCalledWith(existing.id, expect.objectContaining({ start_at: existing.start_at }), 1));
    await user.click(await screen.findByRole("button", { name: "Unschedule calendar block" }));
    expect(await screen.findByRole("heading", { name: "Meal block unscheduled" })).toBeInTheDocument();
    expect(api.setCalendarEventCanceled).toHaveBeenCalledWith(expect.objectContaining({ id: existing.id, revision: 2 }), true);
    expect(screen.getByRole("button", { name: "Restore calendar block" })).toBeEnabled();
  });

  it("removes cached mutation controls when access is revoked, then restores the same event after reconnection", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(existing)
      .mockRejectedValueOnce(new api.CalendarEventRequestError(403))
      .mockResolvedValueOnce(existing);
    const user = userEvent.setup();
    showBlock();
    await screen.findByRole("button", { name: "Save calendar time" });
    await user.click(screen.getByRole("button", { name: "Check calendar status" }));
    expect(await screen.findByRole("heading", { name: "Calendar unavailable" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save calendar time" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Unschedule calendar block" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Check calendar status" }));
    expect(await screen.findByRole("heading", { name: "Scheduled meal block" })).toBeInTheDocument();
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
    expect(api.updateCalendarEvent).not.toHaveBeenCalled();
  });

  it("shows a different recipe source as a conflict without mutating either record", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce({
      ...existing, meal_origin: { ...origin, recipe_revision: "1" },
    });
    showBlock();
    expect(await screen.findByRole("heading", { name: "Calendar block needs review" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open full calendar" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Save calendar time" })).not.toBeInTheDocument();
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
    expect(api.updateCalendarEvent).not.toHaveBeenCalled();
  });

  it("reports revoked access without rendering a form that can write", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockRejectedValueOnce(new api.CalendarEventRequestError(401));
    showBlock();
    expect(await screen.findByRole("heading", { name: "Calendar unavailable" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add to calendar" })).not.toBeInTheDocument();
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
  });

  it("creates typed prep/cook provenance after explicit local time and DST review, then reopens the accepted event", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(null).mockResolvedValueOnce(null);
    api.createCalendarEvent.mockResolvedValueOnce(acceptedNutritionEvent);
    const user = userEvent.setup();
    showTypedBlock();
    const submit = await screen.findByRole("button", { name: "Add to calendar" });
    expect(screen.getByLabelText(i18n.t(strings.mealCalendar.time))).toHaveValue("");
    fireEvent.change(screen.getByLabelText(i18n.t(strings.mealCalendar.time)), { target: { value: "01:30" } });
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.mealCalendar.fold) }));
    await user.click(await screen.findByRole("option", { name: "Earlier occurrence" }));
    await user.click(submit);
    await waitFor(() => expect(api.createCalendarEvent).toHaveBeenCalledWith(
      expect.objectContaining({ start_at: "2026-11-01T05:30:00.000Z", end_at: "2026-11-01T06:00:00.000Z" }),
      expect.stringMatching(/^nutrition\.v1\./),
      undefined, nutritionOrigin,
    ));
    expect(await screen.findByRole("heading", { name: "Scheduled meal block" })).toBeInTheDocument();
    expect(api.updateCalendarEvent).not.toHaveBeenCalled();
  });

  it("reopens a typed source event and lets its owner update and cancel it without changing provenance", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(acceptedNutritionEvent)
      .mockResolvedValueOnce({ ...acceptedNutritionEvent, revision: 3, canceled: true });
    api.updateCalendarEvent.mockResolvedValueOnce({ ...acceptedNutritionEvent, revision: 2 });
    api.setCalendarEventCanceled.mockResolvedValueOnce(undefined);
    const user = userEvent.setup();
    showTypedBlock();
    await screen.findByRole("button", { name: "Save calendar time" });
    expect(screen.getByText(/Nutrition Planner source demo-workspace\/cook:2026-11-01:dinner/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save calendar time" }));
    await waitFor(() => expect(api.updateCalendarEvent).toHaveBeenCalledWith(acceptedNutritionEvent.id, expect.objectContaining({ start_at: acceptedNutritionEvent.start_at }), 1));
    await user.click(await screen.findByRole("button", { name: "Unschedule calendar block" }));
    expect(api.setCalendarEventCanceled).toHaveBeenCalledWith(expect.objectContaining({ id: acceptedNutritionEvent.id, revision: 2 }), true);
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
  });
});
