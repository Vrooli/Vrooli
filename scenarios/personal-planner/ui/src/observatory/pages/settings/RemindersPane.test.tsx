import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import {
  ReminderDeliveryState, ReminderGroup, ReminderTiming,
} from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { ToastProvider } from "../../state/toast";
import { RemindersPane } from "./RemindersPane";

const rpc = vi.hoisted(() => ({ getReminderSettings: vi.fn(), setReminderSettings: vi.fn() }));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

// Tests run without catalogs, so labels read as their keys (interpolated names included).
const copy = strings.observatory.settings.reminders;
const categories = [
  { key: "calendar-events", group: ReminderGroup.CALENDAR, timing: ReminderTiming.LEAD, displayName: "Calendar events", description: "", workingHours: false, leadChoices: [0, 5, 10, 15] },
  { key: "app-time", group: ReminderGroup.APPS, timing: ReminderTiming.LEAD, displayName: "Time apps asked for", description: "", workingHours: false, leadChoices: [0, 5, 10] },
  { key: "goal-dates", group: ReminderGroup.GOALS, timing: ReminderTiming.DAY, displayName: "Goals and milestones due", description: "", workingHours: true, leadChoices: [] },
  { key: "weekly-review", group: ReminderGroup.REVIEWS, timing: ReminderTiming.WEEKLY, displayName: "Weekly review", description: "", workingHours: false, leadChoices: [] },
];
const choices = [
  { category: "calendar-events", on: true, phone: false, leadMinutes: 10, minute: 0, weekday: 0 },
  { category: "app-time", on: true, phone: false, leadMinutes: 10, minute: 0, weekday: 0 },
  { category: "goal-dates", on: true, phone: false, leadMinutes: 0, minute: 0, weekday: 0 },
  { category: "weekly-review", on: true, phone: false, leadMinutes: 0, minute: 540, weekday: 1 },
];
const view = (state: ReminderDeliveryState, phoneAllowed: boolean) => ({
  view: {
    settings: { enabled: true, quietStartMinute: 1320, quietEndMinute: 420, choices, mutedAppIds: [] },
    categories, apps: [{ appId: "nutrition-planner", displayName: "Nutrition Planner", on: true }],
    delivery: { state, lastAcceptedAt: "", phoneAllowed }, revision: 3n,
  },
});

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><ToastProvider><RemindersPane /></ToastProvider></QueryClientProvider>);
}
const sent = () => rpc.setReminderSettings.mock.calls[0]?.[0] as { expectedRevision: bigint; settings: { choices: typeof choices; mutedAppIds: string[] } };
const sentChoice = (key: string) => sent().settings.choices.find((c) => c.category === key);

beforeEach(() => {
  rpc.getReminderSettings.mockReset();
  rpc.setReminderSettings.mockReset();
  rpc.setReminderSettings.mockResolvedValue(view(ReminderDeliveryState.READY, true));
});
afterEach(cleanup);

describe("Settings → Reminders", () => {
  it("draws one row per server category under its group, translated", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.NOT_LINKED, false));
    mount();
    expect(await screen.findByText(copy.categories.calendarEvents.name)).toBeTruthy();
    for (const label of [copy.groups.calendar, copy.groups.apps, copy.groups.goals, copy.groups.reviews, copy.groups.quiet]) expect(screen.getByText(label)).toBeTruthy();
    expect(screen.queryByText(copy.groups.focus)).toBeNull();
    expect(screen.getByText(new RegExp(copy.workingHours.replace(".", "\\.")))).toBeTruthy();
  });

  it("is honest about phone delivery: no Phone option and no green badge when unlinked", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.NOT_LINKED, false));
    mount();
    expect(await screen.findByText(copy.state.notLinked)).toBeTruthy();
    expect(screen.getByText(copy.badge.off)).toBeTruthy();
    expect(screen.queryByText(copy.badge.ready)).toBeNull();
    expect(screen.queryAllByRole("radio", { name: copy.mode.phone })).toHaveLength(0);
  });

  it("shows a sender that lacks its grant as not delivering, while still letting a linked owner choose Phone", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.SENDER_NOT_AUTHORIZED, true));
    mount();
    expect(await screen.findByText(copy.state.senderNotAuthorized)).toBeTruthy();
    const [group] = screen.getAllByRole("radiogroup", { name: copy.mode.label });
    fireEvent.click(within(group!).getByRole("radio", { name: copy.mode.phone }));
    await waitFor(() => expect(rpc.setReminderSettings).toHaveBeenCalledTimes(1));
    expect(sent().expectedRevision).toBe(3n);
    expect(sentChoice("calendar-events")).toMatchObject({ on: true, phone: true, leadMinutes: 10 });
    expect(sentChoice("goal-dates")).toMatchObject({ on: true, phone: false });
  });

  it("opens the lead time only for lead categories and saves the chosen lead", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.READY, true));
    mount();
    const [toggle] = await screen.findAllByRole("button", { name: copy.details });
    // Calendar events and app time have leads; goal dates and the weekly review do not.
    expect(screen.getAllByRole("button", { name: copy.details })).toHaveLength(2);
    fireEvent.click(toggle!);
    fireEvent.change(screen.getByLabelText(copy.leadFor), { target: { value: "15" } });
    await waitFor(() => expect(rpc.setReminderSettings).toHaveBeenCalledTimes(1));
    expect(sentChoice("calendar-events")?.leadMinutes).toBe(15);
  });

  it("sends the weekly review day as an ISO weekday and keeps lead minutes out of non-lead categories", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.READY, true));
    mount();
    const day = await screen.findByLabelText<HTMLSelectElement>(copy.dayFor);
    expect(day.value).toBe("0");
    fireEvent.change(day, { target: { value: "2" } });
    await waitFor(() => expect(rpc.setReminderSettings).toHaveBeenCalledTimes(1));
    expect(sentChoice("weekly-review")).toMatchObject({ weekday: 3, minute: 540, leadMinutes: 0 });
  });

  it("mutes one app's reminders", async () => {
    rpc.getReminderSettings.mockResolvedValue(view(ReminderDeliveryState.READY, true));
    mount();
    fireEvent.click(await screen.findByRole("switch", { name: copy.appOn }));
    await waitFor(() => expect(rpc.setReminderSettings).toHaveBeenCalledTimes(1));
    expect(sent().settings.mutedAppIds).toEqual(["nutrition-planner"]);
  });
});
