import { strings } from "../consts/strings";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { ReviewSettings } from "./ReviewSettings";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("saves multiple review sessions while preserving the reminder preference", async () => {
  const settings = { enabled: true, notifications: false, minutesPerItem: 10, sessions: 1, maxMinutes: 30 };
  const fetcher = vi.fn((_url: string, init: RequestInit) =>
    Promise.resolve(Response.json({ settings: typeof init.body === "string" ? JSON.parse(init.body) as typeof settings : settings,
      status: { pending: 10, state: "placed", reminder: "planner" } })));
  vi.stubGlobal("fetch", fetcher);
  renderWithProviders(<ReviewSettings />);
  fireEvent.change(await screen.findByLabelText(strings.reviewSchedule.sessions), { target: { value: "2" } });
  fireEvent.click(screen.getByRole("button", { name: strings.reviewSchedule.save }));
  expect(await screen.findByText(strings.reviewSchedule.saved)).toBeVisible();
  expect(fetcher).toHaveBeenCalledWith(expect.stringContaining("/review-settings"), expect.objectContaining({
    method: "PUT", body: JSON.stringify({ ...settings, sessions: 2 }),
  }));
});
