import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { ToastProvider } from "../../state/toast";
import { RemindersPane } from "./RemindersPane";

const rpc = vi.hoisted(() => ({ getReminderDelivery: vi.fn(), setReminderDelivery: vi.fn() }));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

vi.mock("../../../api/review", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../../api/review")>(),
  fetchReminderPreferences: vi.fn().mockResolvedValue({ enabled: true, quietStartMinutes: 1320, quietEndMinutes: 420, leadMinutes: 5, updatedAt: "" }),
}));

const copy = strings.observatory.settings.reminders;
const delivery = (kinds: string[], available = true) => ({
  delivery: { settings: { kinds, reviewMinute: 1020, transitionMinutes: 15, weeklyReviewWeekday: 1, weeklyReviewMinute: 540 }, revision: 3n, available, status: "accepted" },
});

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><ToastProvider><RemindersPane /></ToastProvider></QueryClientProvider>);
}

beforeEach(() => {
  rpc.getReminderDelivery.mockReset();
  rpc.setReminderDelivery.mockReset();
  rpc.setReminderDelivery.mockImplementation(({ settings }: { settings: object }) => Promise.resolve({ delivery: { ...delivery([]).delivery, settings, revision: 4n } }));
});
afterEach(cleanup);

describe("weekly review nudge", () => {
  it("shows the saved day and time, and moving the day sends the ISO weekday with the revision", async () => {
    rpc.getReminderDelivery.mockResolvedValue(delivery(["review", "weekly_review"]));
    mount();
    const day = await screen.findByLabelText<HTMLSelectElement>(copy.weeklyDay);
    await waitFor(() => expect(day.value).toBe("0"));
    expect(screen.getByLabelText<HTMLSelectElement>(copy.weeklyTime).value).toBe("540");
    fireEvent.change(day, { target: { value: "2" } });
    await waitFor(() => expect(rpc.setReminderDelivery).toHaveBeenCalledTimes(1));
    expect(rpc.setReminderDelivery.mock.calls[0]?.[0]).toMatchObject({
      expectedRevision: 3n,
      settings: { kinds: ["review", "weekly_review"], reviewMinute: 1020, weeklyReviewWeekday: 3, weeklyReviewMinute: 540 },
    });
  });

  it("Off drops the weekly kind and keeps the others", async () => {
    rpc.getReminderDelivery.mockResolvedValue(delivery(["review", "weekly_review"]));
    mount();
    const day = await screen.findByLabelText<HTMLSelectElement>(copy.weeklyDay);
    await waitFor(() => expect(day.value).toBe("0"));
    fireEvent.change(day, { target: { value: "off" } });
    await waitFor(() => expect(rpc.setReminderDelivery).toHaveBeenCalledTimes(1));
    expect(rpc.setReminderDelivery.mock.calls[0]?.[0]).toMatchObject({ settings: { kinds: ["review"] } });
  });

  it("stays disabled when the delivery service is missing or the owner is not linked", async () => {
    rpc.getReminderDelivery.mockResolvedValue(delivery(["weekly_review"], false));
    mount();
    const day = await screen.findByLabelText<HTMLSelectElement>(copy.weeklyDay);
    expect(day.disabled).toBe(true);
    expect(screen.getByLabelText<HTMLSelectElement>(copy.weeklyTime).disabled).toBe(true);
  });
});
