import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";

import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { renderWithProviders } from "../test-utils";

const ensureWorkspace = vi.hoisted(() => vi.fn());
const fetchDiagnostics = vi.hoisted(() => vi.fn());
const getArtworkSettings = vi.hoisted(() => vi.fn());
const getMealPreferences = vi.hoisted(() => vi.fn());
vi.mock("../api/workspace", () => ({ ensureWorkspace }));
vi.mock("../api/diagnostics", () => ({ fetchDiagnostics }));
vi.mock("../api/preferences", () => ({ getMealPreferences }));
vi.mock("../api/artwork", async (load) => ({ ...await load<typeof import("../api/artwork")>(), getArtworkSettings }));

import { SettingsPage } from "./SettingsPage";

describe("Settings data health", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ensureWorkspace.mockResolvedValue({ id: "w1" });
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [] });
    getArtworkSettings.mockResolvedValue({ localGenerationEnabled: false, localModelReady: false, capabilityDetail: "Image Tools readiness could not be checked.", jobs: [] });
  });

  it("shows an empty actionable state", async () => {
    fetchDiagnostics.mockResolvedValue({ workspaceId: "w1", generatedAt: "", schemaVersion: 0, databaseOk: true, providers: [], imageGeneration: { capability: "unknown", reason: "service missing", permission: "off", dispatchAllowed: false, quoteAvailable: false }, findings: [] });
    renderWithProviders(<SettingsPage />, { routerEntries: ["/settings#data"] });
    await waitFor(() => expect(screen.getByText(strings.dataHealth.noFindings)).toBeInTheDocument());
    await userEvent.click(screen.getByRole("link", { name: new RegExp(i18n.t(strings.pages.settings.photos)) }));
    expect(await screen.findByText(strings.artwork.off)).toBeInTheDocument();
    expect(screen.getByText(/readiness could not be checked/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.artwork.getQuote })).toBeNull();
    expect(screen.queryByText(strings.pages.settings.workspaceHeading)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.pages.settings.activeWorkspace })).not.toBeInTheDocument();
  });

  it("shows findings and provider states", async () => {
    const finding = { code: "old_prices", severity: "info", count: 2, message: "Old prices", action: "Review prices" };
    const provider = { name: "ai_gateway", state: "not_configured", reason: "manual fallback" };
    const findingLabel = `${finding.message} (${finding.count})`;
    fetchDiagnostics.mockResolvedValue({ workspaceId: "w1", generatedAt: "", schemaVersion: 0, databaseOk: true, providers: [provider], imageGeneration: { capability: "available", reason: "local capability available; quote unavailable", permission: "off", dispatchAllowed: false, quoteAvailable: false }, findings: [finding] });
    renderWithProviders(<SettingsPage />, { routerEntries: ["/settings#data"] });
    expect(await screen.findByText(findingLabel)).toBeInTheDocument();
    expect(screen.getByText(provider.name)).toBeInTheDocument();
    expect(screen.getByText(/not_configured/)).toBeInTheDocument();
  });

  it("reports data-health loading failures", async () => {
    fetchDiagnostics.mockRejectedValue(new Error("diagnostics unavailable"));
    renderWithProviders(<SettingsPage />, { routerEntries: ["/settings#data"] });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("diagnostics unavailable"));
  });

  it("inspects the active workspace's saved rotation break and its return date", async () => {
    await i18n.changeLanguage("en");
    const copy = strings.mealPreferences;
    fetchDiagnostics.mockResolvedValue({ workspaceId: "w1", generatedAt: "", schemaVersion: 0, databaseOk: true, providers: [], findings: [] });
    getMealPreferences.mockResolvedValue({ cooldownDays: 21, meals: [
      { recipeId: "r1", recipeName: "Chickpea bowl", excluded: false, learnedSignal: "less_often", cooldownUntil: "2026-12-03" },
    ] });
    renderWithProviders(<SettingsPage />);

    const panel = within(await screen.findByRole("region", { name: i18n.t(copy.settingsTitle) }));
    expect(await panel.findByRole("spinbutton", { name: i18n.t(copy.breakDays) })).toHaveValue(21);
    const meal = panel.getByRole("listitem");
    expect(meal).toHaveTextContent("Chickpea bowl");
    expect(meal).toHaveTextContent(i18n.t(copy.lessOften));
    expect(meal).toHaveTextContent(i18n.t(copy.backOn, { date: "Dec 3, 2026" }));
    expect(getMealPreferences.mock.calls).toEqual([["w1"]]);
  });
});
