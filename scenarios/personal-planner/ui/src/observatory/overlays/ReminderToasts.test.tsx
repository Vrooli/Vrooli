import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { ToastProvider } from "../state/toast";
import { ReminderToasts } from "./ReminderToasts";

const rpc = vi.hoisted(() => ({ listDueReminders: vi.fn() }));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const later = new Date(Date.now() + 3_600_000).toISOString();
const reminder = { id: "r1", category: "app-time", title: "Meal prep starts at 17:30", body: "Nutrition Planner · 45 min", openPath: "/calendar", expiresAt: later };

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/"]}>
        <ToastProvider>
          <ReminderToasts />
          <Routes><Route path="/" element={<p>home</p>} /><Route path="/calendar" element={<p data-testid="calendar-page" />} /></Routes>
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => { window.localStorage.clear(); rpc.listDueReminders.mockReset(); });
afterEach(cleanup);

describe("reminders while Planner is open", () => {
  it("shows a due reminder by name and opens its page", async () => {
    rpc.listDueReminders.mockResolvedValue({ reminders: [reminder] });
    mount();
    expect(await screen.findByText(reminder.title)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: strings.observatory.reminderToast.open }));
    expect(await screen.findByTestId("calendar-page")).toBeTruthy();
  });

  it("does not show the same reminder again after a reload", async () => {
    rpc.listDueReminders.mockResolvedValue({ reminders: [reminder] });
    mount();
    await screen.findByText(reminder.title);
    cleanup();
    mount();
    await vi.waitFor(() => expect(rpc.listDueReminders).toHaveBeenCalledTimes(2));
    expect(screen.queryByText(reminder.title)).toBeNull();
  });
});
