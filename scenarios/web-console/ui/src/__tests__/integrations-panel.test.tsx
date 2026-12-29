import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { callbackURI } from "../components/GoogleAccountSetup";
import IntegrationsPanel from "../components/IntegrationsPanel";
import { i18n } from "../i18n";
import type { CapabilitiesResponse, CapabilityState } from "../api/capabilities";
import { type ManagedConnection } from "../api/monetization";
import { clearBusinessAccountData } from "../hooks/useBusinessAccountData";
import { distributionPolicy, policyFor } from "../lib/distribution";
import { APIError } from "../lib/errors";

vi.mock("@vrooli/api-base", () => ({
  resolveApiBase: () => "http://localhost:4200/api/v1",
  buildApiUrl: (path: string) => `http://localhost:4200/api/v1${path}`,
  buildWsUrl: (path: string) => `ws://localhost:4200/api/v1${path}`,
  createScenarioConnectTransport: () => ({}),
}));

const mocks = vi.hoisted(() => ({
  fetchCapabilities: vi.fn(),
  runCapabilityAction: vi.fn(),
  getConnections: vi.fn(),
  getMCPChecks: vi.fn(),
  checkMCPServer: vi.fn(),
  getCommercialContext: vi.fn(),
  getSubscriptionSummary: vi.fn(),
  checkProvider: vi.fn(),
  manageKey: vi.fn(),
  testOpenRouterKey: vi.fn(),
  removeOpenRouterKey: vi.fn(),
  getGoogleClientProfile: vi.fn(),
  putGoogleClientProfile: vi.fn(),
  putGoogleClientSecret: vi.fn(),
  bindGoogleMail: vi.fn(),
  registerGoogleMail: vi.fn(),
  startGoogleAuthorization: vi.fn(),
  listGoogleAuthorizationCandidates: vi.fn(),
  selectGoogleAuthorizationCandidate: vi.fn(),
  fetchScenarioLink: vi.fn(),
  getAccessToken: vi.fn(),
}));

vi.mock("../api/capabilities", () => ({
  fetchCapabilities: mocks.fetchCapabilities,
  runCapabilityAction: mocks.runCapabilityAction,
}));

vi.mock("../api/monetization", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/monetization")>();
  return {
    ...actual,
    getConnections: mocks.getConnections,
    getMCPChecks: mocks.getMCPChecks,
    checkMCPServer: mocks.checkMCPServer,
    getCommercialContext: mocks.getCommercialContext,
    getSubscriptionSummary: mocks.getSubscriptionSummary,
    checkProvider: mocks.checkProvider,
    manageKey: mocks.manageKey,
    testOpenRouterKey: mocks.testOpenRouterKey,
    removeOpenRouterKey: mocks.removeOpenRouterKey,
    getGoogleClientProfile: mocks.getGoogleClientProfile,
    putGoogleClientProfile: mocks.putGoogleClientProfile,
    putGoogleClientSecret: mocks.putGoogleClientSecret,
    bindGoogleMail: mocks.bindGoogleMail,
    registerGoogleMail: mocks.registerGoogleMail,
    startGoogleAuthorization: mocks.startGoogleAuthorization,
    listGoogleAuthorizationCandidates: mocks.listGoogleAuthorizationCandidates,
    selectGoogleAuthorizationCandidate: mocks.selectGoogleAuthorizationCandidate,
  };
});

vi.mock("../api/notifications", () => ({ fetchScenarioLink: mocks.fetchScenarioLink }));
vi.mock("../lib/auth", () => ({ getAccessToken: mocks.getAccessToken }));

function cap(overrides: Partial<CapabilityState> & Pick<CapabilityState, "id">): CapabilityState {
  return {
    name: overrides.id,
    description: "",
    dependencyKind: "resource",
    dependencySlug: overrides.id,
    features: [],
    status: "available",
    ...overrides,
  };
}

const audioTools = cap({
  id: "audio-tools",
  name: "audio-tools",
  description: "All audio capabilities flow through audio-tools via audioports.Remote*.",
  dependencyKind: "scenario",
  uses: [{id:"voice",name:"Voice",description:"Dictation, read-aloud and wake word",group:"powered by other apps"}],
  features: ["voice-input", "voice-streaming"],
  message: "scenario is healthy",
  // The catalogue always carries the remedy; it must not be offered while healthy.
  actionKind: "scenario_start",
  actionLabel: "Start Audio Tools",
  operatorCommand: "vrooli scenario start audio-tools --json",
  checkedAt: "2026-03-17T00:00:00Z",
});
const bridgeOff = cap({
  id: "vrooli-bridge",
  name: "Remote terminals",
  uses: [{id:"remote-terminals",name:"Remote terminals",description:"Open terminals on other machines",group:"powered by other apps"}],
  dependencyKind: "scenario",
  status: "unavailable",
  message: "Bridge URL is not configured",
  reasonCode: "bridge_url_missing",
  actionKind: "scenario_start",
  actionLabel: "Start Bridge",
  operatorCommand: "vrooli scenario start vrooli-bridge --json",
});
const openrouterOff = cap({
  id: "openrouter",
  status: "unavailable",
  message: "OPENROUTER_API_KEY not configured",
  actionKind: "owner_guidance",
  actionLabel: "Review dependency health",
  operatorCommand: "vrooli resource status openrouter --json",
});
const claude = cap({ uses:[{id:"coding-agent",name:"Claude Code",description:"Code with Claude",group:"coding agents"}], installation:{location:"machine",version:"2.1.312",selected:true}, id: "claude", name: "Claude Code", message: "2.1.312 (Claude Code)", actionKind: "operator_command", actionLabel: "Install Claude Code" });
const grokMissing = cap({ uses:[{id:"coding-agent",name:"Grok",description:"Code with Grok",group:"coding agents"}], id: "grok", name: "Grok", status: "unavailable", message: "grok not found", actionKind: "operator_command", actionLabel: "Install Grok" });

const catalogue: CapabilitiesResponse = {
  capabilities: [
    audioTools,
    bridgeOff,
    cap({ uses:[{id:"local-models",name:"Ollama",description:"Local models",group:"AI models"}], id: "ollama", message: "Ollama is running" }),
    openrouterOff,
    cap({ id: "session-backend-standard", message: "available" }),
    cap({ uses:[{id:"persistent",name:"Persistent",description:"Persistent terminals",group:"terminal sessions"}], id: "session-backend-persistent", message: "available" }),
    claude,
    grokMissing,
  ],
  timestamp: "2026-03-17T00:00:00Z",
};

const openrouterAccount: ManagedConnection = {
  id: "conn-1",
  provider: "openrouter",
  connection_name: "OpenRouter",
  account_label: "API key",
  status: "connected",
  scopes: ["models"],
  supported_actions: ["test", "delete"],
};

const summary = () => document.querySelector("[data-rcl-integrations-summary-title]")?.textContent;

function groupNamed(label: string): HTMLElement {
  const heading = screen.getByText(label, { selector: "[data-rcl-settings-group-label]" });
  const group = heading.closest("[data-rcl-settings-group]");
  if (!(group instanceof HTMLElement)) throw new Error(`no group ${label}`);
  return group;
}

afterEach(() => { vi.unstubAllGlobals(); });

beforeEach(async () => {
  vi.stubGlobal("scrollTo", vi.fn());
  delete window.desktop;
  await i18n.changeLanguage("en");
  for (const mock of Object.values(mocks)) mock.mockReset();
  mocks.getSubscriptionSummary.mockResolvedValue({configured:false});
  mocks.getConnections.mockResolvedValue({ connections: [] });
  mocks.fetchScenarioLink.mockResolvedValue("");
  mocks.getAccessToken.mockResolvedValue(null);
});

describe("IntegrationsPanel", () => {
  it("uses only the secure Console origin or local loopback for the callback", () => {
    for (const origin of ["https://console.example.org", "http://127.0.0.1:8000", "http://[::1]:9000"]) {
      expect(callbackURI(origin + "/?code=private#fragment")).toBe(origin + "/api/v1/integrations/google/oauth/callback");
    }
    for (const address of ["http://console.example.org", "http://127.example.org", "https://user@example.org", "file:///tmp/index.html"]) {
      expect(callbackURI(address)).toBe("");
    }
  });

  it.each([
    ["http://localhost:8000", /Sign in in Account settings/, "/settings/account"],
    ["https://remote.example.test", /Connect Gmail · console.example.test/, "https://console.example.test/settings/integrations?setup=gmail"],
  ] as const)("offers the appropriate account recovery link on %s", async (origin, name, href) => {
    vi.stubGlobal("location", new URL(origin));
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.fetchScenarioLink.mockResolvedValue("https://console.example.test/?ignored=value");
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    mocks.getGoogleClientProfile.mockRejectedValueOnce(new APIError(403, { error: "denied" }));
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByRole("button", { name: "Connect Gmail" }));
    expect(await screen.findByRole("link", { name })).toHaveAttribute("href", href);
  });

  it("recovers a failed profile lookup before accepting credentials for a changed origin", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getGoogleClientProfile.mockRejectedValueOnce(new APIError(503, { error: "unavailable" }))
      .mockResolvedValue({
        id: "default", kind: "web", client_id: "fixture", secret_configured: true,
        redirect_uri: "https://old.example.org/api/v1/integrations/google/oauth/callback",
      });
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByRole("button", { name: "Connect Gmail" }));
    const retry = await screen.findByRole("button", { name: "Retry setup" });
    expect(screen.queryByTestId("google-client-secret")).toBeNull();
    fireEvent.click(retry);
    expect(await screen.findByText(/saved app uses another address/)).toBeVisible();
    expect(screen.getByTestId("google-callback-uri")).toHaveTextContent(callbackURI());
    expect(screen.queryByRole("button", { name: "Continue to Google" })).toBeNull();
  });

  it("offers read-only consent again when Google did not grant ongoing access", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getGoogleClientProfile.mockResolvedValue({
      id: "default", kind: "web", client_id: "fixture", redirect_uri: callbackURI(), secret_configured: true,
    });
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    mocks.startGoogleAuthorization.mockResolvedValue({ authorization_url: "https://accounts.google.com/unexpected" });
    window.history.replaceState({}, "", "/?google_oauth=error&reason=reauthorization_required");
    renderWithProviders(<IntegrationsPanel open />);
    expect(await screen.findByText(/Google did not grant ongoing access/)).toBeVisible();
    fireEvent.click(await screen.findByRole("button", { name: "Continue to Google" }));
    await waitFor(() => { expect(mocks.startGoogleAuthorization).toHaveBeenCalledWith({
      profile_id: "default", request_send_access: false, request_modify_access: false, reauthorize: true,
    }); });
    expect(await screen.findByText(/unexpected Google authorization link/)).toBeVisible();
  });

  it("copies Gmail guidance and offers manual selection if clipboard access fails", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    const writeText = vi.fn<(value: string) => Promise<void>>().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("Denied"));
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Copy agent prompt" }));
    expect(writeText).toHaveBeenCalledWith(expect.stringContaining("Never ask me to paste secrets"));
    expect(writeText.mock.calls[0]?.[0]).toContain(callbackURI());
    expect(writeText.mock.calls[0]?.[0]).toMatch(/isolated browser.*Approve one tab.*Share this tab.*View browser.*Take control.*Release control/);
    expect(writeText.mock.calls[0]?.[0]).toContain("https://console.cloud.google.com/auth/clients");
    fireEvent.click(await screen.findByRole("button", { name: "Prompt copied" }));
    expect(await screen.findByRole("textbox", { name: "Copy agent prompt" })).toHaveValue(writeText.mock.calls[0]?.[0]);
  });

  it("offers a clean agent prompt on direct Gmail setup links without copying form or URL secrets", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    mocks.getGoogleClientProfile.mockRejectedValue(new APIError(404, { error: "profile unavailable", code: "not_found", category: "validation" }));
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const path = new URL("/settings/integrations?setup=gmail&code=private-query#private-fragment", window.location.origin);
    vi.stubGlobal("location", path);
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.change(await screen.findByTestId("google-client-secret"), { target: { value: "private-field" } });
    fireEvent.click(screen.getByRole("button", { name: "Copy agent prompt" }));
    expect(await screen.findByRole("button", { name: "Prompt copied" })).toBeVisible();
    expect(writeText.mock.calls[0]?.[0]).toContain(callbackURI());
    expect(writeText.mock.calls[0]?.[0]).not.toMatch(/private-(field|query|fragment)/);
    expect(mocks.putGoogleClientSecret).not.toHaveBeenCalled();
    expect(mocks.startGoogleAuthorization).not.toHaveBeenCalled();
  });

  it("keeps rejected credential values out of setup messages and agent guidance", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    mocks.getGoogleClientProfile.mockRejectedValue(new APIError(404, { error: "profile unavailable" }));
    mocks.putGoogleClientProfile.mockResolvedValue({ id: "default" });
    mocks.putGoogleClientSecret.mockRejectedValue(new APIError(422, { error: "rejected private-field" }));
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Connect Gmail" }));
    fireEvent.change(await screen.findByTestId("google-client-id"), { target: { value: "fixture.apps.googleusercontent.com" } });
    fireEvent.change(screen.getByTestId("google-client-secret"), { target: { value: "private-field" } });
    fireEvent.click(screen.getByRole("button", { name: "Save Google app" }));
    await waitFor(() => { expect(mocks.putGoogleClientSecret).toHaveBeenCalledOnce(); });
    expect(await screen.findByRole("alert")).not.toHaveTextContent("private-field");
    expect(document.body).not.toHaveTextContent("private-field");
    fireEvent.click(screen.getByRole("button", { name: "Copy agent prompt" }));
    expect(await screen.findByRole("button", { name: "Prompt copied" })).toBeVisible();
    expect(writeText.mock.calls[0]?.[0]).not.toContain("private-field");
    expect(mocks.startGoogleAuthorization).not.toHaveBeenCalled();
  });

  it("saves a Google OAuth app in the browser and starts Google consent with the selected scopes", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getGoogleClientProfile.mockRejectedValue(new APIError(404, { error: "profile unavailable", code: "not_found", category: "validation" }));
    mocks.putGoogleClientProfile.mockResolvedValue({
      id: "default", kind: "web", client_id: "client.apps.googleusercontent.com",
      redirect_uri: "http://localhost:3000/api/v1/integrations/google/oauth/callback",
      credential_ref: "vrooli/integration-hub/owners/owner/google-clients/default",
      credential_field: "google-client-secret", secret_configured: false,
    });
    mocks.putGoogleClientSecret.mockResolvedValue({ id: "default", secret_configured: true });
    mocks.startGoogleAuthorization.mockResolvedValue({
      attempt_id: "attempt-1", authorization_url: "https://accounts.google.com/o/oauth2/v2/auth?state=fixture",
      expires_at: "2999-01-01T00:00:00Z",
    });
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [] });
    const assign = vi.fn();
    vi.stubGlobal("location", { origin: "http://localhost:3000", href: "http://localhost:3000/", search: "", assign });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Connect Gmail" }));
    expect(await screen.findByRole("heading", { name: "Connect Gmail" })).toBeInTheDocument();
    expect(screen.getByTestId("google-callback-uri")).toHaveTextContent("http://localhost:3000/api/v1/integrations/google/oauth/callback");
    expect(screen.queryByText(/vrooli credentials provision/)).not.toBeInTheDocument();
    fireEvent.change(screen.getByTestId("google-client-id"), { target: { value: "client.apps.googleusercontent.com" } });
    fireEvent.change(screen.getByTestId("google-client-secret"), { target: { value: "synthetic-client-secret" } });
    fireEvent.click(screen.getByRole("button", { name: "Save Google app" }));

    expect(await screen.findByRole("heading", { name: "Choose Gmail access" })).toBeInTheDocument();
    expect(mocks.putGoogleClientProfile).toHaveBeenCalledWith({
      id: "default", kind: "web", client_id: "client.apps.googleusercontent.com",
      redirect_uri: "http://localhost:3000/api/v1/integrations/google/oauth/callback",
    });
    expect(mocks.putGoogleClientSecret).toHaveBeenCalledWith("default", "synthetic-client-secret");
    expect(screen.queryByDisplayValue("synthetic-client-secret")).not.toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Send email as you" })).not.toBeChecked();
    fireEvent.click(screen.getByRole("checkbox", { name: "Send email as you" }));
    fireEvent.click(screen.getByRole("button", { name: "Continue to Google" }));

    await waitFor(() => { expect(mocks.startGoogleAuthorization).toHaveBeenCalledWith({
      profile_id: "default", request_send_access: true, request_modify_access: false, reauthorize: false,
    }); });
    await waitFor(() => { expect(assign).toHaveBeenCalledWith("https://accounts.google.com/o/oauth2/v2/auth?state=fixture"); });
  });

  it("returns from Google, connects the verified account, and binds it to Vrooli Mail", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getGoogleClientProfile.mockResolvedValue({
      id: "default", kind: "web", client_id: "client.apps.googleusercontent.com",
      redirect_uri: "https://web-console.itsagitime.com/api/v1/integrations/google/oauth/callback",
      credential_ref: "vrooli/integration-hub/owners/owner/google-clients/default",
      credential_field: "google-client-secret", secret_configured: true,
    });
    mocks.listGoogleAuthorizationCandidates.mockResolvedValue({ candidates: [{
      id: "candidate-1", email: "owner@example.test",
      scopes: ["openid", "https://www.googleapis.com/auth/gmail.readonly"], status: "pending_selection",
    }] });
    mocks.selectGoogleAuthorizationCandidate.mockResolvedValue({
      id: "candidate-1", email: "owner@example.test",
      scopes: ["openid", "https://www.googleapis.com/auth/gmail.readonly"], status: "selected", connection_id: "gmail-candidate-1",
    });
    mocks.bindGoogleMail.mockResolvedValue({ connection_id: "gmail-candidate-1", bound: true });
    mocks.registerGoogleMail.mockResolvedValue({
      connection_id: "gmail-candidate-1", account_id: "mail-owner", address: "owner@example.test", binding_id: "mb-owner",
    });
    window.history.replaceState({}, "", "/?google_oauth=connected&candidate_id=candidate-1");
    try {
      renderWithProviders(<IntegrationsPanel open />);
      expect(await screen.findByText("owner@example.test")).toBeInTheDocument();
      expect(screen.getByRole("checkbox", { name: "Also bind this account to Vrooli Mail" })).toBeChecked();
      fireEvent.click(screen.getByRole("button", { name: "Connect this account" }));
      expect(await screen.findByRole("heading", { name: "Gmail account connected" })).toBeInTheDocument();
      expect(screen.getByText("Bound to Vrooli Mail")).toBeInTheDocument();
      expect(screen.getByText("mail-owner")).toBeInTheDocument();
      expect(mocks.selectGoogleAuthorizationCandidate).toHaveBeenCalledWith("candidate-1");
      expect(mocks.bindGoogleMail).toHaveBeenCalledWith("gmail-candidate-1");
      expect(mocks.registerGoogleMail).toHaveBeenCalledWith("gmail-candidate-1");
      expect(window.location.search).toBe("");
    } finally {
      window.history.replaceState({}, "", "/");
    }
  });

  it("does not fetch while the tab is closed", () => {
    renderWithProviders(<IntegrationsPanel open={false} />);
    expect(mocks.fetchCapabilities).not.toHaveBeenCalled();
    expect(mocks.getConnections).not.toHaveBeenCalled();
  });

  it("explains that optional dependency management belongs to the desktop app in browser builds", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByRole("region", { name: "Optional dependencies" })).toHaveTextContent("Manage signed optional dependencies in the Vrooli desktop app.");
    expect(screen.queryByRole("button", { name: "Add to this app" })).not.toBeInTheDocument();
  });

  it("distinguishes an empty optional dependency catalog from a failed catalog read", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    window.desktop = { components: { list: vi.fn().mockResolvedValue({ available: [], installed: [] }), install: vi.fn(), remove: vi.fn() } } as unknown as NonNullable<Window["desktop"]>;
    const { unmount } = renderWithProviders(<IntegrationsPanel open />);
    expect(await screen.findByRole("status")).toHaveTextContent("No optional dependencies are available for this app.");
    unmount();

    const desktopComponents = window.desktop.components as NonNullable<NonNullable<Window["desktop"]>["components"]>;
    const listComponents = desktopComponents.list as ReturnType<typeof vi.fn>;
    listComponents.mockRejectedValue(new Error("catalog unavailable"));
    renderWithProviders(<IntegrationsPanel open />);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The dependency catalog is unavailable.");
    const callsBeforeRetry = listComponents.mock.calls.length;
    fireEvent.click(within(alert).getByRole("button", { name: "Retry" }));
    await waitFor(() => { expect(listComponents).toHaveBeenCalledTimes(callsBeforeRetry + 1); });
  });

  it("shows the first check as in progress", () => {
    mocks.fetchCapabilities.mockReturnValue(new Promise(() => undefined));
    renderWithProviders(<IntegrationsPanel open />);
    expect(summary()).toBe("Checking…");
  });

  it("reacquires the ephemeral account token before loading account-backed integration data", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getAccessToken.mockResolvedValue("reacquired-web-token");
    mocks.getSubscriptionSummary.mockResolvedValue({ configured: true });
    mocks.getCommercialContext.mockResolvedValue({ capabilities: [] });
    renderWithProviders(<IntegrationsPanel open />);

    await waitFor(() => { expect(mocks.getSubscriptionSummary).toHaveBeenCalled(); });
    expect(mocks.getAccessToken).toHaveBeenCalled();
    expect(mocks.getCommercialContext).toHaveBeenCalled();
  });

  it("summarises what is ready and groups everything by what it is for", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);

    await waitFor(() => { expect(summary()).toBe("5 of 9 ready"); });
    expect(within(groupNamed("Powered by other apps")).getByText("Voice")).toBeInTheDocument();
    expect(within(groupNamed("Powered by other apps")).getByText("Remote terminals")).toBeInTheDocument();
    expect(within(groupNamed("AI models")).getByText("Ollama")).toBeInTheDocument();
    expect(within(groupNamed("Terminal sessions")).getByText("Persistent")).toBeInTheDocument();
    expect(within(groupNamed("Coding agents")).getByText("Claude Code")).toBeInTheDocument();
    expect(within(groupNamed("Accounts")).getByText(/No accounts connected yet/)).toBeInTheDocument();
  });

  it("switches between capability and dependency views from the same observation", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Voice")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "By dependency" }));
    expect(within(groupNamed("Scenario")).getByText("Audio tools")).toBeInTheDocument();
    expect(within(groupNamed("Resource")).getByText(/Version 2.1.312/)).toBeInTheDocument();
    expect(screen.queryByText("Voice")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "By capability" }));
    expect(within(groupNamed("Powered by other apps")).getByText("Voice")).toBeInTheDocument();
    expect(mocks.fetchCapabilities).toHaveBeenCalledTimes(1);
  });

  it("describes services in plain words instead of their catalogue text", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Dictation, read-aloud and wake word")).toBeInTheDocument();
    expect(screen.queryByText(/audioports\.Remote/)).not.toBeInTheDocument();
    expect(screen.queryByText("scenario is healthy")).not.toBeInTheDocument();
  });

  it("shows an installed agent's version", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);
    expect(await screen.findByText(/Version 2.1.312/)).toBeInTheDocument();
  });

  it("lists each broken service with its fix, and offers no fix it cannot run", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Remote terminals isn't working")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start Bridge" })).toBeInTheDocument();
    expect(screen.getByText("Openrouter isn't working")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review dependency health" })).not.toBeInTheDocument();
    expect(screen.getByText(/No automated recovery is available here.*vrooli resource status openrouter --json/)).toBeInTheDocument();
  });

  it("does not offer to start a service that is already running", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);
    await screen.findByText("Voice");
    expect(screen.queryByRole("button", { name: "Start Audio Tools" })).not.toBeInTheDocument();
  });

  it("starts Integration Hub from the connected-accounts integration row", async () => {
    const unavailable = cap({
      id: "integration-hub", name: "Connected accounts", description: "Manage provider accounts",
      dependencyKind: "scenario", dependencySlug: "integration-hub", uses: [{
        id: "connected-accounts", name: "Connected accounts", description: "Connect provider accounts and manage their access", group: "accounts",
      }], status: "unavailable", message: "scenario is not available: integration-hub",
      actionKind: "scenario_start", actionLabel: "Start Integration Hub", operatorCommand: "vrooli scenario start integration-hub --json",
    });
    const running = { ...catalogue, capabilities: [{ ...unavailable, status: "available" as const, actionKind: undefined, actionLabel: undefined, operatorCommand: undefined }] };
    mocks.fetchCapabilities.mockResolvedValueOnce({ ...catalogue, capabilities: [unavailable] }).mockResolvedValue(running);
    mocks.runCapabilityAction.mockResolvedValue({
      success: true, status: "healthy", message: "", capabilityId: "integration-hub", actionKind: "scenario_start",
      capabilities: running.capabilities, timestamp: catalogue.timestamp,
    });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Start Integration Hub" }));

    await waitFor(() => { expect(mocks.runCapabilityAction).toHaveBeenCalledWith("integration-hub", "scenario_start"); });
    await waitFor(() => { expect(screen.queryByText("Connected accounts isn't working")).not.toBeInTheDocument(); });
  });

  it("starts a stopped service and shows the result", async () => {
    const running = { ...catalogue, capabilities: catalogue.capabilities.map((c) => (c.id === "vrooli-bridge" ? { ...c, status: "available" as const, message: "Bridge is ready" } : c)), timestamp: "2026-03-17T00:01:00Z" };
    mocks.fetchCapabilities.mockResolvedValueOnce(catalogue).mockResolvedValue(running);
    mocks.runCapabilityAction.mockResolvedValue({
      success: true,
      status: "healthy",
      message: "",
      capabilityId: "vrooli-bridge",
      actionKind: "scenario_start",
      capabilities: running.capabilities,
      timestamp: running.timestamp,
    });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Start Bridge" }));

    await waitFor(() => { expect(mocks.runCapabilityAction).toHaveBeenCalledWith("vrooli-bridge", "scenario_start"); });
    await waitFor(() => { expect(screen.queryByText("Remote terminals isn't working")).not.toBeInTheDocument(); });
    expect(within(groupNamed("Powered by other apps")).getByText("Done.")).toBeInTheDocument();
  });

  it("explains a failed start", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.runCapabilityAction.mockRejectedValue(new Error("wait timed out"));
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Start Bridge" }));
    expect(await screen.findByText("That didn't work: wait timed out")).toBeInTheDocument();
  });

  it("explains an unsuccessful result the service reports", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.runCapabilityAction.mockResolvedValue({
      success: false,
      status: "failed",
      message: "scenario did not become healthy",
      capabilityId: "vrooli-bridge",
      actionKind: "scenario_start",
      capabilities: catalogue.capabilities,
      timestamp: catalogue.timestamp,
    });
    renderWithProviders(<IntegrationsPanel open />);

    fireEvent.click(await screen.findByRole("button", { name: "Start Bridge" }));
    expect(await screen.findByText("That didn't work: scenario did not become healthy")).toBeInTheDocument();
  });

  it("installs a coding agent that is missing", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.runCapabilityAction.mockResolvedValue({
      success: true,
      status: "installed",
      message: "",
      capabilityId: "grok",
      actionKind: "operator_command",
      capabilities: catalogue.capabilities,
      timestamp: catalogue.timestamp,
    });
    renderWithProviders(<IntegrationsPanel open />);

    const agents = await waitFor(() => groupNamed("Coding agents"));
    expect(within(agents).getByText("Code with Grok")).toBeInTheDocument();
    fireEvent.click(within(agents).getByRole("button", { name: "Install Grok" }));
    await waitFor(() => { expect(mocks.runCapabilityAction).toHaveBeenCalledWith("grok", "operator_command"); });
  });

  it("opens a service's detail view with what it adds and its technical details", async () => {
    mocks.fetchCapabilities.mockResolvedValue({
      ...catalogue,
      capabilities: [{ ...audioTools, featureStatus: { "voice-input": "available", "voice-streaming": "unavailable" } }],
    });
    mocks.fetchScenarioLink.mockResolvedValue("https://audio-tools.example.test");
    renderWithProviders(<IntegrationsPanel open header={<h2>Integrations</h2>} />);

    fireEvent.click(await screen.findByRole("button", { name: "Voice" }));

    const detail = within(document.querySelector<HTMLElement>("[data-rcl-integrations-view='detail']") ?? document.body);
    expect(detail.getByRole("heading", { name: "Voice" })).toHaveFocus();
    expect(detail.getByText("Provided by Audio tools")).toBeInTheDocument();
    expect(detail.getByText("Voice input")).toBeInTheDocument();
    expect(detail.getByText("Unavailable")).toBeInTheDocument();
    expect(detail.getByText("Technical details")).toBeInTheDocument();
    expect(detail.getByText("scenario:audio-tools")).toBeInTheDocument();
    expect(await screen.findByTestId("integration-open-audio-tools")).toHaveAttribute("href", "https://audio-tools.example.test");
    expect(screen.getByRole("heading", { name: "Integrations", hidden: true })).not.toBeVisible();

    fireEvent.click(detail.getByRole("button", { name: "Integrations" }));
    expect(screen.getByRole("button", { name: "Voice" })).toHaveFocus();
  });

  it("counts a service with some features down as limited, not broken", async () => {
    mocks.fetchCapabilities.mockResolvedValue({
      ...catalogue,
      capabilities: [{ ...audioTools, featureStatus: { "voice-input": "available", "voice-streaming": "unavailable" } }],
    });
    renderWithProviders(<IntegrationsPanel open />);

    await waitFor(() => { expect(summary()).toBe("0 of 2 ready"); });
    expect(screen.getByText("Limited")).toBeInTheDocument();
    // Naming what is missing, rather than pointing at a card that cannot be opened.
    fireEvent.click(screen.getByRole("button", {name:"Voice"}));
    expect(screen.getByText("Voice streaming")).toBeInTheDocument();
    expect(screen.getByText("Unavailable")).toBeInTheDocument();
    // Audio Tools is running; starting it again would not bring the features back.
    expect(screen.queryByRole("button", { name: "Start Audio Tools" })).not.toBeInTheDocument();
  });

  it("shows a connected account and its controls on its detail view", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [openrouterAccount] });
    renderWithProviders(<IntegrationsPanel open />);

    const accounts = await waitFor(() => {
      const group = groupNamed("Accounts");
      within(group).getByText("Connected");
      return group;
    });
    fireEvent.click(within(accounts).getByRole("button", { name: "OpenRouter" }));
    expect(screen.getByRole("button", { name: "Test connection" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove" })).toBeInTheDocument();
    expect(screen.getByText("models")).toBeInTheDocument();
  });

  it("loads saved MCP checks on expansion and contacts only a selected public server", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    const row = { id: "firecrawl", endpoint: "https://example.org/mcp", tools: ["firecrawl_search"] };
    mocks.getMCPChecks.mockResolvedValue({ schema_version: 1, total: 1, rows: [{ ...row, state: "not_probed" }] });
    mocks.checkMCPServer.mockResolvedValueOnce([{ ...row, state: "changed", checked_at: "2026-12-12T00:00:00Z" }]);
    renderWithProviders(<IntegrationsPanel open />);
    expect(mocks.getMCPChecks).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Public MCP servers"));
    expect(await screen.findByText("Not checked")).toBeVisible();
    expect(mocks.checkMCPServer).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Expected tools (1)"));
    expect(screen.getByText("firecrawl_search")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Check firecrawl" }));
    expect(await screen.findByText(/Tool list changed/)).toBeVisible();
    expect(mocks.checkMCPServer.mock.calls[0]?.[0]).toBe("firecrawl");
    mocks.checkMCPServer.mockRejectedValueOnce(new Error("private-detail"));
    fireEvent.click(screen.getByRole("button", { name: "Check firecrawl" }));
    expect(await screen.findByText(/Could not refresh the check/)).toBeVisible();
    expect(screen.getByText(/Tool list changed/)).toBeVisible();
    expect(screen.queryByText(/private-detail/)).toBeNull();
    expect(mocks.checkMCPServer).toHaveBeenCalledTimes(2);
  });

  it("limits concurrency, merges only the requested row and retries only outstanding issues", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    const rows = ["firecrawl", "exa", "deepwiki"].map((id) => ({
      id, endpoint: "https://example.org/mcp", tools: [], state: "not_probed",
    }));
    mocks.getMCPChecks.mockResolvedValue({ schema_version: 1, total: rows.length, rows });
    // Each response carries older snapshots for other servers.
    const response = (id: string) => rows.map((row) => row.id === id ? { ...row, state: "protocol_ok" } : row);
    let finish!: (value: unknown) => void;
    let fail!: (error: Error) => void;
    mocks.checkMCPServer
      .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }))
      .mockImplementationOnce(() => new Promise((_, reject) => { fail = reject; }))
      .mockImplementation((id: string) => Promise.resolve(response(id)));
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(screen.getByText("Public MCP servers"));
    fireEvent.click(await screen.findByText("Check all servers"));
    await waitFor(() => { expect(mocks.checkMCPServer).toHaveBeenCalledTimes(2); });
    expect(screen.getByText("Check all servers").closest("button")).toBeDisabled();
    fail(new Error("private provider diagnostic"));
    await waitFor(() => { expect(mocks.checkMCPServer).toHaveBeenCalledTimes(3); });
    finish(response("firecrawl"));
    expect(await screen.findByText("2 of 3 verified")).toBeVisible();
    expect(screen.queryByText(/private provider/)).toBeNull();
    fireEvent.click(screen.getByText("Recheck issues"));
    expect(await screen.findByText("3 of 3 verified")).toBeVisible();
    expect(mocks.checkMCPServer.mock.calls.map(([id]) => String(id))).toEqual(["firecrawl", "exa", "deepwiki", "exa"]);
    expect(screen.queryByText(/Could not refresh/)).toBeNull();
  });

  it("stops queued checks and clears prior results if the owner session expires", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    const rows = ["firecrawl", "exa", "deepwiki"].map((id) => ({
      id, endpoint: "https://example.org/mcp", tools: [], state: "protocol_ok",
    }));
    mocks.getMCPChecks.mockResolvedValue({ schema_version: 1, total: rows.length, rows });
    mocks.checkMCPServer.mockRejectedValue(new APIError(403, { code: "permission_denied", message: "Denied", category: "authorization" }));
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(screen.getByText("Public MCP servers"));
    fireEvent.click(await screen.findByText("Check all servers"));
    expect(await screen.findByText(/Sign in with the owner account/)).toBeVisible();
    expect(mocks.checkMCPServer).toHaveBeenCalledTimes(2);
    expect(screen.queryByText("3 of 3 verified")).toBeNull();
    expect(screen.queryByText("Check all servers")).toBeNull();
    mocks.getMCPChecks.mockResolvedValue({ schema_version: 1, total: 1, rows: [{ ...rows[0], state: "not_probed" }] });
    fireEvent.click(screen.getByText("Reload saved checks"));
    expect(await screen.findByText("Not checked")).toBeVisible();
  });

  it("requires the signed owner for saved public MCP checks", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getMCPChecks.mockRejectedValueOnce(new APIError(403, { code: "permission_denied", message: "Denied", category: "authorization" }));
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(screen.getByText("Public MCP servers"));
    expect(await screen.findByText(/Sign in with the owner account/)).toBeVisible();
    expect(screen.queryByRole("button", { name: "Check firecrawl" })).toBeNull();
  });

  it("clears the key on submission and never turns duplicate creation into replacement", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [], key_connectors: [{ id: "firecrawl", name: "Firecrawl", scope: "search", purpose: "Web search and scraping", provider_check: "https://api.firecrawl.dev/v2/team/credit-usage" }] });
    mocks.manageKey.mockRejectedValueOnce(new APIError(409, { code: "already_exists", message: "Duplicate", category: "validation" }));
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByRole("button", { name: "Add API key" }));
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "firecrawl" } });
    expect(screen.getByText("Web search and scraping")).toBeVisible();
    expect(screen.getByText("Requested scope: search")).toBeVisible();
    expect(screen.getByText("A reviewed provider health check is available after saving.")).toBeVisible();
    fireEvent.change(screen.getByLabelText("Connection ID"), { target: { value: "research" } });
    const input = screen.getByLabelText("API key");
    fireEvent.change(input, { target: { value: "fixture" } });
    fireEvent.click(screen.getByRole("button", { name: "Add API key" }));
    expect(input).toHaveValue("");
    expect(await screen.findByText(/already in use/)).toBeInTheDocument();
    expect(mocks.manageKey).toHaveBeenCalledTimes(1);
    expect(mocks.manageKey).toHaveBeenCalledWith("create", "firecrawl", "research", "fixture");
  });

  it("explains when a connector has no supported provider acceptance check", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [], key_connectors: [{ id: "jina", name: "Jina AI", scope: "search", purpose: "Web search and research", provider_check_note: "The public model-list endpoint does not verify credentials." }] });
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByRole("button", { name: "Add API key" }));
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "jina" } });
    expect(screen.getByText("Web search and research")).toBeVisible();
    expect(screen.getByText("Requested scope: search")).toBeVisible();
    expect(screen.getByText("This connector has no reviewed provider check; the Hub can verify storage only.")).toBeVisible();
    expect(screen.getByText("The public model-list endpoint does not verify credentials.")).toBeVisible();
  });

  it.each(["probe", "rotate", "delete"] as const)("targets only the selected account for %s", async (action) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [{
      id: "research", provider: "Firecrawl", connection_name: "Research", connector_id: "firecrawl",
      status: "connected", supported_actions: ["rotate", "probe", "delete"],
    }] });
    mocks.manageKey.mockResolvedValue(undefined);
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByText("Research"));
    if (action === "probe") {
      fireEvent.click(screen.getByText("Check storage"));
    } else if (action === "rotate") {
      fireEvent.click(screen.getByText("Replace key"));
      fireEvent.change(screen.getByLabelText("API key"), { target: { value: "replacement" } });
      fireEvent.click(screen.getByText("Replace key"));
    } else {
      fireEvent.click(screen.getByText("Remove"));
      const dialog = await screen.findByRole("alertdialog");
      expect(dialog).toHaveTextContent("research");
      expect(mocks.manageKey).not.toHaveBeenCalled();
      fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    }
    expect(await screen.findByText("Connection updated.")).toBeInTheDocument();
    expect(mocks.manageKey.mock.calls).toEqual([
      [action, "firecrawl", "research", action === "rotate" ? "replacement" : undefined],
    ]);
    expect(mocks.removeOpenRouterKey).not.toHaveBeenCalled();
  });

  it("preselects Browserbase only for a first-time setup link and never creates a key on load", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({connections:[],key_connectors:[{id:"browserbase",name:"Browserbase",key_page:"https://www.browserbase.com/settings"}]});
    window.history.replaceState({}, "", "/settings/integrations?setup=browserbase");
    renderWithProviders(<IntegrationsPanel open />);
    expect(await screen.findByRole("combobox", { name:"Provider" })).toHaveValue("browserbase");
    expect(screen.getByRole("link",{name:"Open Browserbase settings"})).toHaveAttribute("href","https://www.browserbase.com/settings");
    expect(screen.getByLabelText("API key")).toHaveValue("");
    expect(screen.getByLabelText("Connection ID")).toHaveValue("");
    expect(mocks.manageKey).not.toHaveBeenCalled();
  });

  it.each(["enable-browserbase", "disable-browserbase"])("requires an explicit local grant for %s", async (action) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [{
      id: "cloud-work", provider: "Browserbase", connection_name: "Cloud project", connector_id: "browserbase",
      status: "connected", supported_actions: [action],
    }] });
    mocks.manageKey.mockResolvedValue(undefined);
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByText("Cloud project"));
    expect(screen.getByText(action === "enable-browserbase" ? /may incur charges/ : /project ID and a time limit/)).toHaveTextContent("cloud-work");
    expect(mocks.manageKey).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", {name: action === "enable-browserbase" ? "Allow local Device Control" : "Stop Device Control access"}));
    expect(await screen.findByText("Connection updated.")).toBeInTheDocument();
    expect(mocks.manageKey.mock.calls).toEqual([[action, "browserbase", "cloud-work", undefined]]);
  });

  it.each(["enable-search", "disable-search"])("requires explicit %s for the selected key", async (action) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [{
      id: "papers", provider: "Exa", connection_name: "Research", connector_id: "exa",
      status: "connected", supported_actions: [action],
    }] });
    mocks.manageKey.mockResolvedValue(undefined);
    renderWithProviders(<IntegrationsPanel open />);
    fireEvent.click(await screen.findByText("Research"));
    expect(screen.getByText(/may charge for each search/)).toHaveTextContent("papers");
    expect(mocks.manageKey).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(action === "enable-search" ? "Enable Web Search" : "Disable Web Search"));
    expect(await screen.findByText("Connection updated.")).toBeInTheDocument();
    expect(mocks.manageKey.mock.calls).toEqual([[action, "exa", "papers", undefined]]);
  });

  it("keeps stored keys separate from live verification and checks only the selected account", async () => {
    const account: ManagedConnection = {
      id: "research", provider: "Firecrawl", connection_name: "Research",
      connector_id: "firecrawl", status: "connected", provider_state: "unchecked", freshness: "fresh",
      provider_checked_at: "2026-12-13T12:30:00Z",
      provider_check: "https://api.firecrawl.dev/v2/team/credit-usage",
    };
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [account] });
    mocks.checkProvider.mockResolvedValue({state: "accepted"});
    const { queryClient } = renderWithProviders(<IntegrationsPanel open />);
    expect(await screen.findByText("Key saved")).toBeInTheDocument();
    expect(screen.getByText(/Provider checked/)).toBeInTheDocument();
    expect(screen.getByText(/Check with the provider to confirm/)).toBeVisible();
    fireEvent.click(within(groupNamed("Accounts")).getByRole("button", {name: "Research"}));
    expect(screen.getByText(/api.firecrawl.dev/)).toBeInTheDocument();
    expect(screen.queryByRole("button", {name:"Remove"})).toBeNull();
    expect(mocks.checkProvider).not.toHaveBeenCalled();
    mocks.getConnections.mockResolvedValue({ connections: [{...account,provider_state:"accepted"}] });
    fireEvent.click(screen.getByRole("button", {name:"Check provider"}));
    expect(await screen.findByText("Provider accepted the metadata request.")).toBeInTheDocument();
    expect(mocks.checkProvider).toHaveBeenCalledWith("research","firecrawl");

    // Another session can rotate the same account while this detail stays open.
    mocks.getConnections.mockResolvedValue({ connections: [account] });
    await queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
    await waitFor(() => {
      expect(screen.queryByText("Provider accepted the metadata request.")).toBeNull();
    });
    expect(mocks.checkProvider).toHaveBeenCalledTimes(1);
  });

  it.each(["stale", "never", undefined])("requires a storage check when freshness is %s despite provider acceptance", async (freshness) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [{
      id: "research", connector_id: "firecrawl", provider: "Firecrawl", connection_name: "Research",
      status: "connected", provider_state: "accepted", freshness, supported_actions: ["probe"],
      next_action: "Metadata request accepted",
    }] });
    renderWithProviders(<IntegrationsPanel open />);
    await waitFor(() => { expect(within(groupNamed("Accounts")).getByText("Needs attention")).toBeInTheDocument(); });
    fireEvent.click(within(groupNamed("Accounts")).getByRole("button", { name: "Research" }));
    expect(screen.getAllByText(/confirm the saved key is still available/)[0]).toBeVisible();
    fireEvent.click(screen.getByText("Technical details"));
    expect(screen.getByText("Metadata request accepted")).toBeVisible();
    expect(screen.getByRole("button", { name: "Check storage" })).toBeEnabled();
    expect(mocks.manageKey).not.toHaveBeenCalled();
  });

  it("shows rejected provider credentials as needing attention even when storage is connected", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({connections:[{
      id:"second", provider:"OpenRouter", connection_name:"Secondary",
      connector_id:"openrouter", status:"connected", freshness:"fresh", provider_state:"rejected", next_action:"Rotate this key",
    }]});
    renderWithProviders(<IntegrationsPanel open />);
    await waitFor(() => { expect(within(groupNamed("Accounts")).getByText("Needs attention")).toBeInTheDocument(); });
    fireEvent.click(within(groupNamed("Accounts")).getByRole("button",{name:"Secondary"}));
    expect(screen.getAllByText("Rotate this key").length).toBeGreaterThan(0);
    expect(screen.queryByRole("button",{name:"Remove"})).toBeNull();
  });

  it.each([
    ["rejected", "The provider rejected this key. Replace it with a valid key."],
    ["permission_denied", "The key was recognized, but it lacks permission for this check."],
    ["billing_required", "The provider requires billing setup for this account."],
    ["rate_limited", "The provider is rate limiting checks. Try again later."],
    ["quota_exhausted", "The provider reports no remaining quota or credits."],
    ["unavailable", "The provider could not be reached. Try again later."],
    ["unexpected_response", "The provider returned an unexpected response. Review its API status."],
  ])("explains provider health state %s", async (provider_state, message) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [{
      id: "research", provider: "Firecrawl", connection_name: "Research", connector_id: "firecrawl",
      status: "connected", freshness: "fresh", provider_state,
      provider_check: "https://api.firecrawl.dev/v2/team/credit-usage",
    }] });
    renderWithProviders(<IntegrationsPanel open />);
    const accounts = await waitFor(() => {
      const group = groupNamed("Accounts");
      within(group).getByRole("button", { name: "Research" });
      return group;
    });
    fireEvent.click(within(accounts).getByRole("button", { name: "Research" }));
    expect(await screen.findByText(message)).toBeInTheDocument();
  });

  async function openAccount() {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockResolvedValue({ connections: [openrouterAccount] });
    renderWithProviders(<IntegrationsPanel open />);
    const accounts = await waitFor(() => {
      const group = groupNamed("Accounts");
      within(group).getByText("Connected");
      return group;
    });
    fireEvent.click(within(accounts).getByRole("button", { name: "OpenRouter" }));
  }

  it("tests an account's key and reports the result", async () => {
    mocks.testOpenRouterKey.mockResolvedValueOnce({ valid: true, source: "vault", checked_at: "now" }).mockResolvedValueOnce({ valid: false, source: "vault", checked_at: "now" }).mockRejectedValueOnce(new Error("down"));
    await openAccount();

    fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText("Connection verified.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText("Connection test failed.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText("Connection test unavailable.")).toBeInTheDocument();
  });

  it("removes an account's key only after confirmation", async () => {
    mocks.removeOpenRouterKey.mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("denied"));
    await openAccount();

    async function answer(label: string) {
      fireEvent.click(screen.getByRole("button", { name: "Remove" }));
      const dialog = await screen.findByRole("alertdialog");
      fireEvent.click(within(dialog).getByRole("button", { name: label }));
      await waitFor(() => { expect(screen.queryByRole("alertdialog")).toBeNull(); });
    }
    await answer("Cancel");
    expect(mocks.removeOpenRouterKey).not.toHaveBeenCalled();
    await answer("Remove");
    expect(await screen.findByText("Connection removed.")).toBeInTheDocument();
    await answer("Remove");
    expect(await screen.findByText("Connection could not be removed.")).toBeInTheDocument();
    expect(mocks.removeOpenRouterKey).toHaveBeenCalledTimes(2);
  });

  it("flags an account that needs attention with its next step", async () => {
    mocks.fetchCapabilities.mockResolvedValue({ ...catalogue, capabilities: [] });
    mocks.getConnections.mockResolvedValue({ connections: [{ ...openrouterAccount, status: "expired", next_action: "Paste a new key." }] });
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("OpenRouter needs attention")).toBeInTheDocument();
    expect(screen.getByText("Paste a new key.")).toBeInTheDocument();
    expect(screen.getByText("Expired")).toBeInTheDocument();
  });

  it("keeps checking services when accounts cannot be loaded", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockRejectedValue(new Error("integration-hub down"));
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Accounts can't be loaded right now. Everything else here is still checked.")).toBeInTheDocument();
    expect(screen.getByText("Voice")).toBeInTheDocument();
  });

  it.each([401, 403])("asks for owner sign-in on %i without claiming there are no accounts", async (status) => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getConnections.mockRejectedValue(new APIError(status, { code: "unauthorized", message: "Unauthenticated", category: "authorization" }));
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Sign in with the owner account to manage connections.")).toBeInTheDocument();
    expect(screen.queryByText("Accounts can't be loaded right now. Everything else here is still checked.")).not.toBeInTheDocument();
    expect(screen.getByText("Voice")).toBeInTheDocument();
  });

  it("reports a failed check and keeps accounts visible", async () => {
    mocks.fetchCapabilities.mockRejectedValue(new Error("boom"));
    mocks.getConnections.mockResolvedValue({ connections: [openrouterAccount] });
    renderWithProviders(<IntegrationsPanel open />);

    await waitFor(() => { expect(summary()).toBe("Couldn't check what's connected"); });
    expect(screen.getByText("Failed to load integrations: boom")).toBeInTheDocument();
    expect(await screen.findByText("OpenRouter")).toBeInTheDocument();
  });

  it("checks again on request", async () => {
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    renderWithProviders(<IntegrationsPanel open />);
    const again = await screen.findByRole("button", { name: "Check again" });
    const before = mocks.fetchCapabilities.mock.calls.length;
    fireEvent.click(again);
    await waitFor(() => { expect(mocks.fetchCapabilities.mock.calls.length).toBeGreaterThan(before); });
  });

  it("puts a capability it has no place for under Other, and shows it as checking until it is", async () => {
    mocks.fetchCapabilities.mockResolvedValue({ ...catalogue, capabilities: [cap({ id: "future-capability", name: "future-capability", status: "unknown" })] });
    renderWithProviders(<IntegrationsPanel open />);

    const other = await waitFor(() => groupNamed("Other"));
    expect(within(other).getByText("Future capability")).toBeInTheDocument();
    expect(within(other).getByText("Unknown")).toBeInTheDocument();
  });

  const offer = {
      stale: false,
      stale_after: "2999-01-01T00:00:00Z",
      content: [
        {
          content_id: "rec-1",
          placement: "integrations",
          title: "Use hosted models",
          description: "Add credits to use cloud models without a key.",
          priority: "normal",
          eligible: true,
          cta_label: "See plans",
          cta_destination: "/account",
          expires_at: "2999-01-01T00:00:00Z",
          dismissible: true,
        },
      ],
    };

  it.each(["apple-store", "google-play", "microsoft-store", "unknown"])(
    "keeps signed-in access without requesting web promotions in %s", async channel => {
      const previous = { ...distributionPolicy };
      Object.assign(distributionPolicy, policyFor(channel));
      try {
        mocks.getAccessToken.mockResolvedValue("signed-in");
        mocks.fetchCapabilities.mockResolvedValue(catalogue);
        mocks.getCommercialContext.mockResolvedValue(offer);
        renderWithProviders(<IntegrationsPanel open />);
        await waitFor(() => { expect(mocks.getSubscriptionSummary).toHaveBeenCalled(); });
        expect(mocks.getCommercialContext).not.toHaveBeenCalled();
        expect(screen.queryByTestId("commercial-context")).toBeNull();
      } finally {
        Object.assign(distributionPolicy, previous);
      }
    },
  );

  it("does not cache credentials or reuse promotions when a different account opens the panel", async () => {
    mocks.getAccessToken.mockResolvedValue("private-first-bearer");
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getCommercialContext.mockResolvedValue(offer);
    const { queryClient, rerender } = renderWithProviders(<IntegrationsPanel open />);
    await screen.findByText("Use hosted models");
    const entries = queryClient.getQueryCache().getAll().map(q => [q.queryKey, q.state.data]);
    expect(JSON.stringify(entries)).not.toContain("private-first-bearer");
    rerender(<IntegrationsPanel open={false} />);
    mocks.getAccessToken.mockResolvedValue("second-account");
    mocks.getCommercialContext.mockResolvedValue({ ...offer, content: [] });
    rerender(<IntegrationsPanel open />);
    expect(screen.queryByText("Use hosted models")).toBeNull();
    await waitFor(() => { expect(mocks.getSubscriptionSummary).toHaveBeenCalledTimes(2); });
    expect(screen.queryByText("Use hosted models")).toBeNull();
  });

  it.each([{ stale: true }, { stale_after: "2020-01-01T00:00:00Z" }, { stale_after: "unknown" }])(
    "does not promote outdated terms %j", async status => {
      mocks.getAccessToken.mockResolvedValue("signed-in");
      mocks.fetchCapabilities.mockResolvedValue(catalogue);
      mocks.getCommercialContext.mockResolvedValue({ ...offer, ...status });
      const { queryClient } = renderWithProviders(<IntegrationsPanel open />);
      await waitFor(() => { expect(queryClient.isFetching()).toBe(0); });
      expect(mocks.getCommercialContext).toHaveBeenCalled();
      expect(screen.queryByText("Use hosted models")).toBeNull();
    },
  );

  it("withdraws open promotions immediately on sign-out", async () => {
    mocks.getAccessToken.mockResolvedValue("signed-in");
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getCommercialContext.mockResolvedValue(offer);
    const { queryClient } = renderWithProviders(<IntegrationsPanel open />);
    await screen.findByText("Use hosted models");
    mocks.getAccessToken.mockResolvedValue(null);
    act(() => { clearBusinessAccountData(queryClient); });
    await waitFor(() => { expect(screen.queryByText("Use hosted models")).toBeNull(); });
  });

  it("retires an offer when its eligibility expires while the panel is open", async () => {
    mocks.getAccessToken.mockResolvedValue("signed-in");
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getCommercialContext.mockImplementation(() => Promise.resolve({
      ...offer,
      content: [{ ...offer.content[0], expires_at: new Date(Date.now() + 500).toISOString() }],
    }));
    renderWithProviders(<IntegrationsPanel open />);
    await screen.findByText("Use hosted models");
    await waitFor(() => { expect(screen.queryByText("Use hosted models")).toBeNull(); }, { timeout: 2000 });
  });

  it("shows an account recommendation and lets it be dismissed", async () => {
    mocks.getAccessToken.mockResolvedValue("token");
    mocks.fetchCapabilities.mockResolvedValue(catalogue);
    mocks.getCommercialContext.mockResolvedValue(offer);
    renderWithProviders(<IntegrationsPanel open />);

    expect(await screen.findByText("Use hosted models")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText("Use hosted models")).not.toBeInTheDocument();
  });
});

it("loads remote access on demand and offers recovery when the manager is unavailable", async () => {
  vi.stubGlobal("location",new URL("http://localhost:21233"));
  mocks.fetchCapabilities.mockResolvedValue(catalogue);
  const api = await import("../api/client");
  const endpoint = vi.spyOn(api,"authenticatedRestFetch").mockResolvedValue(new Response(null,{status:503}));
  try {
    renderWithProviders(<IntegrationsPanel open />);
    expect(endpoint).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Remote access"));
    expect(await screen.findByText(/Check that Tunnel Manager is running/)).toBeVisible();
    expect(within(screen.getByRole("region",{name:"Remote access"})).getByRole("button",{name:"Check again"})).toBeEnabled();
    expect(endpoint).toHaveBeenCalledWith("/api/v1/phone-access",undefined);
  } finally {endpoint.mockRestore();}
});
