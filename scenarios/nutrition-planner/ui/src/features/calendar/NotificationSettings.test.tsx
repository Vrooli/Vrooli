import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { NotificationSettings } from "./NotificationSettings";

const requestURL = (input: RequestInfo | URL) => typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
function requestText(body: BodyInit | null | undefined) {
  if (typeof body === "string") return body;
  return ArrayBuffer.isView(body) ? new TextDecoder().decode(body) : "null";
}
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
const settings = (mealsEnabled: boolean) => ({
  timezone: zone,
  categories: [
    { key: "meal-prep", enabled: true, leadMinutes: 10 },
    { key: "cooking", enabled: true, leadMinutes: 10 },
    { key: "meals", enabled: mealsEnabled, leadMinutes: 0 },
  ],
  delivery: { state: "refused", lastError: "401 Unauthorized" },
  planner: { state: "unreachable" },
});

afterEach(() => vi.unstubAllGlobals());

it("shows each reminder category, who reminds, and saves a change", async () => {
  await setLocale("en");
  const bodies: unknown[] = [];
  const network = vi.fn((input: RequestInfo | URL, init?: RequestInit) => Promise.resolve(reply(input, init)));
  function reply(input: RequestInfo | URL, init?: RequestInit) {
    const url = requestURL(input);
    if (url.endsWith("TimingService/UpdateReminderSettings")) {
      bodies.push(JSON.parse(requestText(init?.body)));
      return Response.json(settings(true));
    }
    if (url.endsWith("TimingService/GetReminderSettings")) return Response.json(settings(false));
    if (url.endsWith("TimingService/GetMealTiming")) {
      return Response.json({ timezone: zone, windows: [{ activity: "eat", slotName: "dinner", dayGroup: "weekday", startMinute: 1090, endMinute: 1130, strength: 0.7, samples: 9, basis: "learned" }] });
    }
    return new Response(null, { status: 503 });
  }
  vi.stubGlobal("fetch", network);
  renderWithProviders(<NotificationSettings workspaceId="ws" />);

  const meals = await screen.findByRole("checkbox", { name: i18n.t(strings.mealReminders.categories.meals.label) });
  expect(meals).not.toBeChecked();
  expect(screen.getByRole("checkbox", { name: i18n.t(strings.mealReminders.categories.cooking.label) })).toBeChecked();
  expect(screen.getByTestId(selectors.mealTiming.settings)).toHaveTextContent(i18n.t(strings.mealReminders.planner.unreachable));
  expect(screen.getByTestId(selectors.mealTiming.settings)).toHaveTextContent(i18n.t(strings.mealReminders.delivery.refused));
  expect(screen.getByText(/from 9 records/)).toBeInTheDocument();

  fireEvent.click(meals);
  await waitFor(() => expect(screen.getByRole("checkbox", { name: i18n.t(strings.mealReminders.categories.meals.label) })).toBeChecked());
  expect(bodies).toEqual([expect.objectContaining({
    workspaceId: "ws",
    categories: expect.arrayContaining([{ key: "meals", enabled: true }]),
  })]);
});

it("refreshes the connection in Settings after retrying a failed planner sync", async () => {
  await setLocale("en");
  let connected = false;
  vi.stubGlobal("fetch", (input: RequestInfo | URL) => {
    const url = requestURL(input);
    if (url.endsWith("TimingService/SyncPlannerBlocks")) connected = true;
    if (url.endsWith("TimingService/GetReminderSettings")) {
      return Promise.resolve(Response.json({ ...settings(false), planner: { state: connected ? "connected" : "unreachable" } }));
    }
    return Promise.resolve(Response.json({}));
  });
  renderWithProviders(<NotificationSettings workspaceId="ws" />);
  fireEvent.click(await screen.findByTestId(selectors.mealTiming.retry));
  expect(await screen.findByText(i18n.t(strings.mealReminders.planner.connected))).toBeVisible();
  expect(screen.queryByTestId(selectors.mealTiming.retry)).toBeNull();
});
