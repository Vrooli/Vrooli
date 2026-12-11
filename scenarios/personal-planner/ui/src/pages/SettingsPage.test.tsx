import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { PlanningProfileSchema, type AvailabilityWindow } from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";

import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { fetchAvailability, fetchPlanningProfile, replaceAvailability, updatePlanningProfile } from "../api/workspace";
import { SettingsPage } from "./SettingsPage";


vi.mock("../api/workspace", () => ({
  fetchPlanningProfile: vi.fn(),
  updatePlanningProfile: vi.fn(),
  fetchAvailability: vi.fn(),
  replaceAvailability: vi.fn(),
}));

import { fetchReminderPreferences, saveReminderPreferences } from "../api/review";
vi.mock("../api/review", () => ({
  fetchReminderPreferences: vi.fn().mockResolvedValue({ enabled: true, quietStartMinutes: 1320, quietEndMinutes: 420, leadMinutes: 60, updatedAt: "" }),
  saveReminderPreferences: vi.fn().mockImplementation(async (input) => ({ ...input, updatedAt: "saved" })),
}));

vi.mock("../api/integrations", () => ({
  fetchConnections: vi.fn().mockResolvedValue([]),
  createFixtureConnection: vi.fn().mockResolvedValue({ id: "fixture-1", provider: "fixture", displayName: "Observatory sample calendar", sourceKind: "fixture", status: "connected", healthMessage: "Synthetic read-only adapter", readOnly: true, calendarCount: 0, importedEventCount: 0, busyMinutes: 0, revision: 1n, lastSyncAt: undefined }),
  syncConnection: vi.fn().mockResolvedValue({ id: "fixture-1", provider: "fixture", displayName: "Observatory sample calendar", sourceKind: "fixture", status: "synced", healthMessage: "Synthetic read-only adapter", readOnly: true, calendarCount: 1, importedEventCount: 3, busyMinutes: 120, revision: 2n, lastSyncAt: undefined }),
  disconnectConnection: vi.fn().mockResolvedValue({ id: "fixture-1", provider: "fixture", displayName: "Observatory sample calendar", sourceKind: "fixture", status: "disconnected", healthMessage: "Synthetic read-only adapter", readOnly: true, calendarCount: 0, importedEventCount: 0, busyMinutes: 0, revision: 2n, lastSyncAt: undefined }),
}));

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  vi.unstubAllGlobals();
});

describe("SettingsPage", () => {
  let changeSavedProfileElsewhere: () => void;
  beforeEach(async () => {
    await setLocale("en");
    vi.clearAllMocks();
    let profile = create(PlanningProfileSchema, { id: "default", timezone: "UTC", weekStart: "monday", dailyCapacityMinutes: 480, reserveMinutes: 60, focusSessionMinutes: 45, revision: 1n });
    let windows: AvailabilityWindow[] = [];
    vi.mocked(fetchPlanningProfile).mockImplementation(() => Promise.resolve(profile));
    vi.mocked(fetchAvailability).mockImplementation(() => Promise.resolve({ windows, exceptions: [], revision: profile.revision }));
    vi.mocked(updatePlanningProfile).mockImplementation((current, input) => {
      if (profile.revision !== current.revision) return Promise.reject(new ConnectError("Planning profile changed", Code.Aborted));
      profile = { ...profile, ...input, revision: profile.revision + 1n };
      return Promise.resolve(profile);
    });
    vi.mocked(replaceAvailability).mockImplementation((input) => {
      if (profile.revision !== input.expectedRevision) return Promise.reject(new ConnectError("Planning profile changed", Code.Aborted));
      profile = { ...profile, revision: profile.revision + 1n };
      windows = input.windows;
      return Promise.resolve({ windows, exceptions: input.exceptions, revision: profile.revision });
    });
    changeSavedProfileElsewhere = () => { profile = { ...profile, timezone: "Pacific/Auckland", revision: profile.revision + 1n }; };
  });

  it("states the included core and deferred commercial hypothesis honestly", () => {
    renderWithProviders(<SettingsPage />);

    expect(screen.getByText("Shape the Observatory around your day—appearance, capacity, availability, and connections.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Calibrate your instrument." })).toBeInTheDocument();
    expect(screen.getByText(/Nothing essential is hidden behind an upgrade/)).toBeInTheDocument();
    expect(screen.getByText(/No billing is active/)).toBeInTheDocument();
  });

  it("keeps dense preference and availability controls on the shared field contract", async () => {
    renderWithProviders(<SettingsPage />);

    expect(await screen.findByLabelText("Timezone")).toBeInTheDocument();
    expect(screen.getAllByTestId("forms.form-field").length).toBeGreaterThan(14);
    expect(screen.getByRole("radio", { name: "Day" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Night" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Auto" })).toBeInTheDocument();
    expect(screen.getByLabelText("1 start")).toHaveAttribute("data-rcl-form-field-control");
    expect(screen.getByLabelText("1 end")).toHaveAttribute("data-rcl-form-field-control");
  });

  it("loads and saves the explicit planning profile", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);

    const timezone = await screen.findByLabelText("Timezone");
    await waitFor(() => expect(timezone).toHaveValue("UTC"));
    await user.click(screen.getByLabelText("Art-free mode"));
    await user.clear(timezone);
    await user.type(timezone, "America/New_York");
    await user.click(screen.getByRole("button", { name: "Week starts" }));
    await user.click(await screen.findByRole("option", { name: "Sunday" }));
    await user.clear(screen.getByLabelText("Daily capacity (minutes)"));
    await user.type(screen.getByLabelText("Daily capacity (minutes)"), "420");
    await user.clear(screen.getByLabelText("Protected reserve (minutes)"));
    await user.type(screen.getByLabelText("Protected reserve (minutes)"), "60");
    await user.clear(screen.getByLabelText("Preferred focus session (minutes)"));
    await user.type(screen.getByLabelText("Preferred focus session (minutes)"), "50");
    const mondayEnd = await screen.findByLabelText(/^1 end$/);
    fireEvent.change(mondayEnd, { target: { value: "16:30" } });
    await user.click(screen.getByRole("button", { name: "Save planning profile" }));

    await waitFor(() => expect(updatePlanningProfile).toHaveBeenCalledWith(expect.objectContaining({ timezone: "UTC", revision: 1n }), expect.objectContaining({ timezone: "America/New_York", weekStart: "sunday", dailyCapacityMinutes: 420, reserveMinutes: 60, focusSessionMinutes: 50 })));
    await screen.findByText(en.pages.settings.planningSaved);
    expect(fetchPlanningProfile).toHaveBeenCalled();

    expect(mondayEnd).toHaveValue("16:30");
    fireEvent.change(timezone, { target: { value: "Europe/Paris" } });
    await user.click(screen.getByRole("button", { name: "Save availability" }));
    await screen.findByText(en.pages.settings.availabilitySaved);
    expect(replaceAvailability).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: 2n, windows: expect.arrayContaining([expect.objectContaining({ weekday: 1, endMinute: 990 })]) }));
    expect(timezone).toHaveValue("Europe/Paris");
    await user.click(screen.getByRole("button", { name: "Save planning profile" }));
    await waitFor(() => expect(updatePlanningProfile).toHaveBeenLastCalledWith(expect.objectContaining({ revision: 3n }), expect.objectContaining({ timezone: "Europe/Paris" })));
  });

  it("keeps the profile draft after a revision conflict and waits for an explicit retry", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);
    const timezone = await screen.findByRole("textbox", { name: en.pages.settings.timezone });
    fireEvent.change(timezone, { target: { value: "Europe/Paris" } });
    changeSavedProfileElsewhere();

    await user.click(screen.getByRole("button", { name: en.pages.settings.savePlanning }));
    expect(await screen.findByText(en.pages.settings.planningConflict)).toHaveAttribute("role", "alert");
    expect(timezone).toHaveValue("Europe/Paris");
    expect(updatePlanningProfile).toHaveBeenCalledTimes(1);

    await user.click(screen.getByRole("button", { name: en.pages.settings.savePlanning }));
    await screen.findByText(en.pages.settings.planningSaved);
    expect(updatePlanningProfile).toHaveBeenLastCalledWith(expect.objectContaining({ revision: 2n, timezone: "Pacific/Auckland" }), expect.objectContaining({ timezone: "Europe/Paris" }));
  });

  it("keeps provider setup honest while exposing the synthetic adapter boundary", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);

    expect(await screen.findByText("No calendar is connected. Manual planning stays complete.")).toBeInTheDocument();
    expect(screen.getByText(/Ask your installation owner to set up read-only Google Calendar access/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add sample calendar" }));
    await waitFor(() => expect(screen.getByText("Sample calendar added.")).toBeInTheDocument());
  });

  it("saves durable reminder quiet hours and lead time", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);

    expect(await screen.findByLabelText("Quiet hours start")).toHaveValue("22:00");
    await user.clear(screen.getByLabelText("Lead time (minutes)"));
    await user.type(screen.getByLabelText("Lead time (minutes)"), "30");
    await user.click(screen.getByRole("button", { name: "Save reminder preferences" }));

    await waitFor(() => expect(saveReminderPreferences).toHaveBeenCalledWith({ enabled: true, quietStartMinutes: 1320, quietEndMinutes: 420, leadMinutes: 30 }));
    expect(await screen.findByText("Reminder preferences saved.")).toBeInTheDocument();
    expect(fetchReminderPreferences).toHaveBeenCalled();
  });

  it("uses a mobile settings drill-in instead of a wall of sections", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    renderWithProviders(<SettingsPage />);
    expect(await screen.findByRole("navigation", { name: "Settings sections" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Planning profile" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("region", { name: "Planning profile" })).toHaveClass("settings-mobile-hidden");
    await user.click(screen.getByRole("button", { name: "Planning profile" }));
    expect(await screen.findByLabelText("Timezone")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Planning profile" })).not.toHaveClass("settings-mobile-hidden");
    expect(screen.getByRole("button", { name: "Planning profile" })).toHaveAttribute("aria-pressed", "true");
  });

  it("moves focus from the desktop settings navigation to the chosen section", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);
    const button = screen.getByRole("button", { name: "Planning profile" });
    const section = screen.getByRole("region", { name: "Planning profile" });
    await user.click(button);
    expect(section.querySelector("#settings-planning")).toHaveFocus();
    expect(await screen.findByLabelText("Timezone")).toBeInTheDocument();
  });
});
