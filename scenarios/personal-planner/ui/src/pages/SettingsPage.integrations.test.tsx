import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { ProviderConnectionSchema } from "@vrooli/proto-types/personal-planner/v1/integrations/integrations_pb";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { createFixtureConnection, disconnectConnection, fetchConnections, syncConnection, type ProviderConnection } from "../api/integrations";
import { fetchReminderPreferences, saveReminderPreferences } from "../api/review";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { SettingsPage } from "./SettingsPage";

vi.mock("../api/integrations", () => ({
  fetchConnections: vi.fn(),
  createFixtureConnection: vi.fn(),
  syncConnection: vi.fn(),
  disconnectConnection: vi.fn(),
}));
vi.mock("../api/review", () => ({
  fetchReminderPreferences: vi.fn(),
  saveReminderPreferences: vi.fn(),
}));
vi.mock("../api/workspace", () => ({
  fetchPlanningProfile: vi.fn().mockResolvedValue({ id: "default", timezone: "UTC", weekStart: "monday", dailyCapacityMinutes: 480, reserveMinutes: 60, focusSessionMinutes: 45, revision: 1n }),
  updatePlanningProfile: vi.fn(),
  fetchAvailability: vi.fn().mockResolvedValue({ windows: [], exceptions: [], revision: 1n }),
  replaceAvailability: vi.fn(),
}));

const settings = strings.pages.settings;
const preferences = { enabled: true, quietStartMinutes: 1320, quietEndMinutes: 420, leadMinutes: 60, updatedAt: "" };
const provider = create(ProviderConnectionSchema, {
  id: "google-calendar", provider: "Google Calendar", displayName: "Google Calendar",
  sourceKind: "provider", readOnly: true, revision: 2n,
});

beforeEach(async () => {
  await setLocale("en");
  vi.mocked(fetchConnections).mockResolvedValue([]);
  vi.mocked(fetchReminderPreferences).mockResolvedValue(preferences);
  // Optional independent Settings panels cannot reach outside the fixture.
  vi.stubGlobal("fetch", () => Promise.resolve(new Response(null, { status: 503 })));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function connections() {
  return within(screen.getByRole("region", { name: i18n.t(settings.integrationsHeading) }));
}

it("shows degraded connection loading and failure without asking for an account", async () => {
  let failList: () => void = () => { throw new Error("No calendar request started"); };
  vi.mocked(fetchConnections).mockImplementationOnce(() => new Promise((_, reject) => {
    failList = () => reject(new Error("Calendar unavailable"));
  }));
  vi.mocked(createFixtureConnection).mockRejectedValueOnce(new Error("Sample unavailable"));
  const user = userEvent.setup();
  renderWithProviders(<SettingsPage />);

  expect(connections().getByText(i18n.t(settings.integrationsLoading))).toBeInTheDocument();
  act(() => { failList(); });
  expect(await connections().findByRole("alert")).toHaveTextContent(i18n.t(settings.connectionError));
  expect(connections().queryByRole("button", { name: i18n.t(settings.syncConnection) })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /sign in/i })).not.toBeInTheDocument();
  expect(connections().getByText(i18n.t(settings.integrationBoundary))).toBeInTheDocument();
  await user.click(connections().getByRole("button", { name: i18n.t(settings.fixtureConnection) }));
  await waitFor(() => expect(connections().getAllByRole("alert")).toHaveLength(2));
});

it("retains the last calendar snapshot while a failed refresh is retried", async () => {
  const stale = { ...provider, status: "stale", healthMessage: "Last-known busy time is still reserved.",
    lastSyncAt: timestampFromDate(new Date("2026-12-01T10:00:00Z")), busyMinutes: 60n, importedEventCount: 2 };
  const latest = { ...stale, revision: 3n, status: "synced", healthMessage: "Calendar refreshed.",
    lastSyncAt: timestampFromDate(new Date("2026-12-02T10:00:00Z")), busyMinutes: 90n, importedEventCount: 3 };
  vi.mocked(fetchConnections).mockResolvedValue([stale]);
  let failSync: () => void = () => { throw new Error("No refresh started"); };
  vi.mocked(syncConnection).mockImplementationOnce(() => new Promise<ProviderConnection>((_, reject) => {
    failSync = () => reject(new Error("Provider failed to respond"));
  })).mockResolvedValueOnce(latest);
  const user = userEvent.setup();
  renderWithProviders(<SettingsPage />);

  const sync = await connections().findByRole("button", { name: i18n.t(settings.syncConnection) });
  expect(connections().getByText(i18n.t(settings.connectionReadOnly))).toBeInTheDocument();
  const lastKnown = connections().getByText(/Last synced/).textContent;
  expect(connections().getByText(stale.healthMessage)).toBeInTheDocument();
  expect(connections().getByText(/2 imported events.*60 busy minutes/)).toBeInTheDocument();
  await user.click(sync);
  await waitFor(() => expect(sync).toBeDisabled());
  expect(connections().getByRole("button", { name: i18n.t(settings.disconnectConnection) })).toBeDisabled();
  expect(connections().getByText(/2 imported events.*60 busy minutes/)).toBeInTheDocument();

  act(() => { failSync(); });
  expect(await connections().findByRole("alert")).toHaveTextContent(i18n.t(settings.connectionError));
  expect(connections().getByText(stale.healthMessage)).toBeInTheDocument();

  vi.mocked(fetchConnections).mockResolvedValue([latest]);
  await user.click(sync);
  expect(await connections().findByText(i18n.t(settings.connectionSynced))).toBeInTheDocument();
  expect(connections().getByText(/3 imported events.*90 busy minutes/)).toBeInTheDocument();
  expect(connections().getByText(/Last synced/).textContent).not.toBe(lastKnown);
  expect(connections().queryByRole("alert")).not.toBeInTheDocument();
  expect(syncConnection).toHaveBeenNthCalledWith(1, stale);
  expect(syncConnection).toHaveBeenNthCalledWith(2, stale);
});

it("keeps fixtures disabled and supports disconnect and reconnect for the configured provider", async () => {
  const ready = { ...provider, status: "ready" };
  const disabled = { ...provider, status: "disconnected", revision: 3n };
  const fixture = { ...disabled, id: "sample", displayName: "Sample calendar", sourceKind: "fixture" };
  vi.mocked(fetchConnections).mockResolvedValue([ready, fixture]);
  let confirmDisconnect: () => void = () => { throw new Error("No disconnect started"); };
  vi.mocked(disconnectConnection).mockImplementationOnce(() => new Promise((resolve) => {
    confirmDisconnect = () => resolve(disabled);
  }));
  const user = userEvent.setup();
  renderWithProviders(<SettingsPage />);

  const readyLabel = await connections().findByText(ready.displayName);
  const providerArticle = within(readyLabel.closest("article") ?? readyLabel);
  const fixtureLabel = connections().getByText(fixture.displayName);
  const fixtureArticle = within(fixtureLabel.closest("article") ?? fixtureLabel);
  expect(fixtureArticle.getByText(i18n.t(settings.connectionFixture))).toBeInTheDocument();
  expect(fixtureArticle.getByRole("button", { name: i18n.t(settings.reconnectConnection) })).toBeDisabled();
  const disconnect = providerArticle.getByRole("button", { name: i18n.t(settings.disconnectConnection) });
  expect(disconnect).toBeEnabled();
  await user.click(disconnect);
  await waitFor(() => expect(disconnect).toBeDisabled());
  expect(providerArticle.getByRole("button", { name: i18n.t(settings.syncConnection) })).toBeDisabled();
  vi.mocked(fetchConnections).mockResolvedValue([disabled, fixture]);
  act(() => { confirmDisconnect(); });
  expect(await connections().findByText(i18n.t(settings.connectionDisconnected))).toBeInTheDocument();
  expect(disconnect).toBeDisabled();
  expect(disconnectConnection).toHaveBeenCalledWith(ready);
  expect(syncConnection).not.toHaveBeenCalled();

  const enabled = { ...provider, status: "synced", revision: 4n };
  vi.mocked(fetchConnections).mockResolvedValue([enabled, fixture]);
  vi.mocked(syncConnection).mockResolvedValueOnce(enabled);
  await user.click(providerArticle.getByRole("button", { name: i18n.t(settings.reconnectConnection) }));
  expect(await connections().findByText(i18n.t(settings.connectionSynced))).toBeInTheDocument();
  expect(syncConnection).toHaveBeenLastCalledWith(disabled);
});

it("validates reminder lead time and retries the same overnight quiet hours after a refusal", async () => {
  vi.mocked(saveReminderPreferences)
    .mockRejectedValueOnce(new Error("Preferences refused"))
    .mockResolvedValueOnce({ ...preferences, enabled: false, quietStartMinutes: 1290, quietEndMinutes: 390, leadMinutes: 45 });
  const user = userEvent.setup();
  renderWithProviders(<SettingsPage />);

  const start = await screen.findByLabelText(/^Quiet hours start$/);
  const end = screen.getByLabelText(/^Quiet hours end$/);
  const lead = screen.getByLabelText(/^Lead time/);
  fireEvent.change(start, { target: { value: "21:30" } });
  fireEvent.change(end, { target: { value: "06:30" } });
  await user.click(screen.getByLabelText(/^Show reminders$/));
  await user.clear(lead);
  await user.type(lead, "241");
  expect(lead).toBeInvalid();
  const save = screen.getByRole("button", { name: /Save reminder preferences/ });
  await user.click(save);
  expect(saveReminderPreferences).not.toHaveBeenCalled();

  await user.clear(lead);
  await user.type(lead, "45");
  await user.click(save);
  expect(await screen.findByText(/Reminder preferences could not be saved/)).toBeInTheDocument();
  expect(start).toHaveValue("21:30");
  expect(end).toHaveValue("06:30");
  await user.click(save);
  expect(await screen.findByText(/Reminder preferences saved/)).toBeInTheDocument();
  const expected = { enabled: false, quietStartMinutes: 1290, quietEndMinutes: 390, leadMinutes: 45 };
  expect(saveReminderPreferences).toHaveBeenNthCalledWith(1, expected);
  expect(saveReminderPreferences).toHaveBeenNthCalledWith(2, expected);
});
