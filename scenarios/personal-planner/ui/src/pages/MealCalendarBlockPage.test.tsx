import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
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

const existing = {
  id: "calendar-79", title: "Cook tofu", subject: "Nooch", notes: "Nooch plan revision 3",
  timezone: "America/New_York", availability: "busy", all_day: false,
  start_at: "2026-11-03T22:00:00.000Z", end_at: "2026-11-03T22:30:00.000Z", revision: 1,
};

function showBlock() {
  return renderWithProviders(<MealCalendarBlockPage />, {
    routerEntries: ["/plan/meal-block#workspace=demo-workspace&date=2026-11-02&slot=dinner&kind=cook&title=Cook+tofu&revision=3&minutes=30"],
  });
}

describe("Nooch meal calendar block", () => {
  beforeEach(() => vi.resetAllMocks());

  it("reconciles a lost create response by the original task key", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValueOnce(null).mockResolvedValueOnce(null).mockResolvedValueOnce(existing);
    api.createCalendarEvent.mockRejectedValueOnce(new Error("response lost"));
    const user = userEvent.setup();
    showBlock();
    const submit = await screen.findByRole("button", { name: "Add to calendar" });
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Start time"), { target: { value: "17:00" } });
    await user.click(submit);
    expect(await screen.findByRole("alert")).toHaveTextContent("could not be confirmed");
    expect(submit).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Check calendar status" }));
    expect(await screen.findByRole("heading", { name: "Scheduled meal block" })).toBeInTheDocument();
    expect(screen.getByText(/Review the meal and any leftover dependencies/)).toBeInTheDocument();
    expect(api.createCalendarEvent).toHaveBeenCalledTimes(1);
    const key = "nooch.demo-workspace~2026-11-02~dinner~cook";
    expect(api.createCalendarEvent).toHaveBeenCalledWith(expect.objectContaining({ title: "Cook tofu" }), key);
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

  it("reports revoked access without rendering a form that can write", async () => {
    api.lookupCalendarEventByIdempotencyKey.mockRejectedValueOnce(new api.CalendarEventRequestError(401));
    showBlock();
    expect(await screen.findByRole("heading", { name: "Calendar unavailable" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add to calendar" })).not.toBeInTheDocument();
    expect(api.createCalendarEvent).not.toHaveBeenCalled();
  });
});
