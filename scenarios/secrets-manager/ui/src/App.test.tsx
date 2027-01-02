import { selectors } from "./consts/selectors";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { normalizeRouterBasename } from "./app/routerUtils";
import { PasswordManagerApp } from "./PasswordManagerApp";
import { ThemeProvider } from "./theme/ThemeProvider";
import { useTheme } from "./theme/ThemeContext";
import { renderWithProviders } from "./test-utils";

const api = vi.hoisted(() => ({
  status: vi.fn(),
  setToken: vi.fn(),
  code: vi.fn(),
  restoreVersion: vi.fn(),
  createExport: vi.fn(),
  redeem: vi.fn(),
  enrollmentStatus: vi.fn(),
  start: vi.fn(),
  items: vi.fn(),
  unlock: vi.fn(),
  lock: vi.fn(),
  create: vi.fn(),
  reveal: vi.fn(),
  trash: vi.fn(),
  restore: vi.fn(),
  update: vi.fn(),
  setItemWho: vi.fn(),
  recovery: vi.fn(),
  preview: vi.fn(),
  commit: vi.fn(),
  generate: vi.fn(),
  audit: vi.fn(),
  history: vi.fn(),
  grants: vi.fn(),
  createGrant: vi.fn(),
  effectiveAccess: vi.fn(),
  revokeGrant: vi.fn(),
  assurance: vi.fn(),
  requests: vi.fn(),
  approve: vi.fn(),
  giveBack: vi.fn(),
  deny: vi.fn(),
  sources: vi.fn(),
  source: vi.fn(),
  exportAudit: vi.fn(),
  sourceHealth: vi.fn(),
  login: vi.fn(),
  authorization: vi.fn(),
  setAuthorization: vi.fn(),
  accessSummary: vi.fn(),
  exitEveryone: vi.fn(),
  agents: vi.fn(),
  nameAgent: vi.fn(),
  stopAgent: vi.fn(),
  checkup: vi.fn(),
}));

vi.mock("./lib/passwordManagerApi", () => ({
  rotatePassword: async () => ({ available: false }),
  listAgentRules: async () => ({ rules: [] }),
  getVaultStatus: api.status,
  hasPersonalSession: () => false,
  registerPasswordPrompt: vi.fn(),
  getSharedItems: async () => [{id:"shared",name:"Team calendar",type:"login",who:"every_agent"}],
  getSharedCredentialInventory: async () => ({ credentials: [] }),
  getTotpCode: api.code,
  restoreVersion: api.restoreVersion,
  createVaultExport: api.createExport,
  redeemVaultExport: api.redeem,
  getEnrollmentStatus: api.enrollmentStatus,
  startPersonalVault: api.start,
  listVaultItems: api.items,
  unlockVault: api.unlock,
  lockVault: api.lock,
  createVaultItem: api.create,
  revealVaultItem: api.reveal,
  trashVaultItem: api.trash,
  restoreVaultItem: api.restore,
  updateVaultItem: api.update,
  setItemWho: api.setItemWho,
  getRecoveryStatus: api.recovery,
  previewVaultImport: api.preview,
  commitVaultImport: api.commit,
  generatePassword: api.generate,
  getAudit: api.audit,
  listVaultItemHistory: api.history,
  listGrants: api.grants,
  createGrant: api.createGrant,
  getGrantEffectiveAccess: api.effectiveAccess,
  revokeGrant: api.revokeGrant,
  issueAssurance: api.assurance,
  listAccessRequests: api.requests,
  approveAccessRequest: api.approve,
  giveBack: api.giveBack,
  denyAccessRequest: api.deny,
  listSources: api.sources,
  getSourceHealth: api.sourceHealth,
  exportAudit: api.exportAudit,
  createSource: api.source,
  setConfiguredOwnerToken: api.setToken,
  getAuthorizationSettings: api.authorization,
  setAuthorizationMode: api.setAuthorization,
  getAccessSummary: api.accessSummary,
  exitEveryoneOut: api.exitEveryone,
  listAgents: api.agents,
  nameAgent: api.nameAgent,
  stopAgent: api.stopAgent,
  getCheckup: api.checkup,
  loginWithAuthenticator: api.login,
}));

function defaults() {
  const fixtureSecretValue = "fixture-value-" + "123";
  api.status.mockResolvedValue({
    vault_id: "personal",
    status: "unlocked",
    key_available: true,
    supports_recovery: true,
  });
  api.enrollmentStatus.mockResolvedValue({
    workspace_id: "local",
    bootstrap_configured: false,
    enrolled: true,
    member_configured: true,
    owner_token_configured: true,
    passphrase_configured: true,
    key_available: true,
    role_model: ["owner", "admin", "member", "viewer"],
  });
  api.start.mockResolvedValue({status:"unlocked"});
  api.items.mockResolvedValue({
    items: [
      {
        id: "item-1",
        vault_id: "personal",
        type: "login",
        name: "GitHub",
        username: "alice",
        uri: "https://github.com",
        tags: [],
        favorite: true,
        trashed: false,
        revision: 1,
      },
    ],
  });
  api.unlock.mockResolvedValue({ status: "unlocked" });
  api.lock.mockResolvedValue({ status: "locked" });
  api.create.mockResolvedValue({});
  api.reveal.mockResolvedValue({ fields: { password: fixtureSecretValue } });
  api.trash.mockResolvedValue({});
  api.restore.mockResolvedValue({});
  api.update.mockResolvedValue({});
  api.setItemWho.mockResolvedValue({
    id: "item-1",
    vault_id: "personal",
    type: "login",
    name: "GitHub",
    tags: [],
    favorite: true,
    trashed: false,
    revision: 1,
    who: "some_agents",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  });
  api.recovery.mockResolvedValue({
    key_available: true,
    backup_status: "not_configured",
    restore_status: "not_run",
    recovery_epoch: 1,
    evidence_owner: "data-backup-manager",
    recovery_ready: false,
  });
  api.preview.mockResolvedValue({
    version: 1,
    format: "native",
    item_count: 1,
    duplicate_candidates: [],
    unsupported_items: [],
    requires_duplicate_policy: false,
  });
  api.commit.mockResolvedValue({ created: 1, skipped: 0, renamed: 0, source_vault_id: "personal" });
  api.generate.mockResolvedValue({ password: "Generated-123!" });
  api.audit.mockResolvedValue({ events: [] });
  api.history.mockResolvedValue({ history: [] });
  api.grants.mockResolvedValue({ grants: [] });
  api.createGrant.mockResolvedValue({});
  api.requests.mockResolvedValue({ requests: [] });
  api.approve.mockResolvedValue({});
  api.deny.mockResolvedValue({});
  api.assurance.mockResolvedValue({ assurance_token: "assurance-token" });
  api.effectiveAccess.mockResolvedValue({
    grant_id: "grant-1",
    workspace_id: "local",
    actor: "local-owner",
    item_id: "item-1",
    operation: "use",
    decision: "allow",
    reason: "scope permits use",
    selector_mode: "current_snapshot",
    future_members: false,
    raw_read_permitted: false,
  });
  api.revokeGrant.mockResolvedValue({
    grant_id: "grant-1",
    status: "revoked",
    remote_purge: "not_applicable",
  });
  api.sources.mockResolvedValue({ sources: [] });
  api.source.mockResolvedValue({});
  api.authorization.mockResolvedValue({
    mode: "strict",
    source: "default",
    open_mode_available: true,
    modes: ["strict", "open"],
  });
  api.setAuthorization.mockResolvedValue({
    mode: "open",
    source: "settings",
    open_mode_available: true,
    modes: ["strict", "open"],
  });
  api.accessSummary.mockResolvedValue({ pending_asks: 1, active_grants: 2, open_sessions: 3 });
  api.exitEveryone.mockResolvedValue({ revoked_grants: 2, closed_sessions: 3 });
  api.agents.mockResolvedValue({ agents: [] });
  api.nameAgent.mockResolvedValue({});
  api.stopAgent.mockResolvedValue({});
  api.checkup.mockResolvedValue({
    scanned: 1,
    reused_passwords: [],
    old_passwords: [],
    generated_at: "2026-01-01T00:00:00Z",
  });
}

function ThemeProbe() {
  const { choice, setTheme } = useTheme();
  return <button onClick={() => setTheme("dark")}>{choice}</button>;
}

describe("PasswordManagerApp", () => {
  afterEach(() => {
    cleanup();
    window.history.replaceState({}, "", "/");
    window.localStorage.clear();
    vi.clearAllMocks();
  });
  // The design's landing is Home; most journeys start in the vault, so the
  // shared harness opens there and the landing is asserted on its own.
  beforeEach(() => {
    window.history.replaceState({}, "", "/vault");
  });

  it("normalizes router bases and persists theme choices", async () => {
    expect(normalizeRouterBasename("")).toBe("/");
    expect(normalizeRouterBasename(".")).toBe("/");
    expect(normalizeRouterBasename("/secrets-manager///")).toBe("/secrets-manager");

    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      value: () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
    });
    renderWithProviders(
      <ThemeProvider>
        <ThemeProbe />
      </ThemeProvider>,
    );
    await waitFor(() => expect(document.documentElement.dataset.theme).toBe("dark"));
    fireEvent.click(screen.getByRole("button", { name: "system" }));
    expect(window.localStorage.getItem("secrets-manager.theme")).toBe("dark");
    expect(document.documentElement.style.colorScheme).toBe("dark");
  });

  it("resolves stored themes and a light system preference", async () => {
    window.localStorage.setItem("secrets-manager.theme", "light");
    renderWithProviders(
      <ThemeProvider>
        <ThemeProbe />
      </ThemeProvider>,
    );
    expect(screen.getByRole("button", { name: "light" })).toBeInTheDocument();
    await waitFor(() => expect(document.documentElement.dataset.theme).toBe("light"));

    cleanup();
    window.localStorage.clear();
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      value: () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
    });
    renderWithProviders(
      <ThemeProvider>
        <ThemeProbe />
      </ThemeProvider>,
    );
    expect(screen.getByRole("button", { name: "system" })).toBeInTheDocument();
    await waitFor(() => expect(document.documentElement.dataset.theme).toBe("light"));
  });

  it("keeps ordinary inventory metadata separate from reveal", async () => {
    defaults();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    expect(screen.queryByText("fixture-value-123")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("vault-item-item-1"));
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: /show saved fields/i }));
    });
    await waitFor(() => expect(screen.getByText(/fixture-value-123/)).toBeInTheDocument());
    expect(api.reveal).toHaveBeenCalledWith("item-1", [], "personal", "");
  });

  it("shows the star on Passwords and folds doors that don't match the search", async () => {
    defaults();
    renderWithProviders(<App />);
    await screen.findByTestId("vault-item-item-1");
    expect(screen.getByTestId("password-count")).toBeInTheDocument();
    expect(screen.getAllByTestId("vault-item-item-1").length).toBeGreaterThan(0);

    fireEvent.change(screen.getByLabelText("Search passwords"), { target: { value: "zzz" } });
    await waitFor(() =>
      expect(screen.getByTestId("password-empty")).toHaveTextContent("No door matches the search"),
    );
  });

  // [REQ:SEC-PASSER-001]
  it("turns passers-by off from Settings, How it looks", async () => {
    defaults();
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Settings" }));
    const toggle = await screen.findByTestId("passers-toggle");
    expect(toggle).toHaveTextContent("Turn passers-by off");
    expect(screen.getByTestId("passers-seen")).toHaveTextContent("0 of 10 met");
    fireEvent.click(toggle);
    expect(screen.getByTestId("passers-toggle")).toHaveTextContent("Turn passers-by on");
  });

  it("uses the supplied page when a direct path is outside the page map", async () => {
    defaults();
    renderWithProviders(<PasswordManagerApp initialPage="settings" />, { initialEntries: ["/unknown"] });
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "Settings", level: 1 })).toBeInTheDocument(),
    );
  });

  // [REQ:SEC-UI-AUTH-001]
  it("changes the authorization mode from settings", async () => {
    defaults();
    renderWithProviders(<PasswordManagerApp initialPage="settings" />, { initialEntries: ["/settings"] });
    await waitFor(() => expect(api.authorization).toHaveBeenCalled());
    // Strict is in force, so its button is disabled and Open is offered.
    await waitFor(() => expect(screen.getByTestId("authorization-strict")).toBeDisabled());
    expect(screen.getByTestId("authorization-open")).toBeEnabled();
    fireEvent.click(screen.getByTestId("authorization-open"));
    await waitFor(() => expect(api.setAuthorization).toHaveBeenCalledWith("open"));
  });

  // [REQ:SEC-UI-ACCESS-001]
  it("sends everyone out from access", async () => {
    defaults();
    renderWithProviders(<PasswordManagerApp initialPage="access" />, { initialEntries: ["/access"] });
    await waitFor(() => expect(api.accessSummary).toHaveBeenCalled());
    fireEvent.click(await screen.findByTestId("everyone-out"));
    await waitFor(() => expect(api.exitEveryone).toHaveBeenCalled());
  });

  it("offers Always instead of the retired permanent grant", async () => {
    defaults();
    renderWithProviders(<PasswordManagerApp initialPage="access" />, { initialEntries: ["/access"] });
    await waitFor(() => expect(screen.getByText("Let someone in")).toBeInTheDocument());
    // A hundred-year grant is gone; the only open-ended choice is Always, which
    // ends after 30 quiet days.
    expect(screen.queryByRole("option", { name: /permanent/i })).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Principal ID"), { target: { value: "agent-echo" } });
    fireEvent.change(screen.getByLabelText("Login or key"), { target: { value: "item-1" } });
    fireEvent.change(screen.getByLabelText("Duration"), { target: { value: "always" } });
    fireEvent.click(screen.getByRole("button", { name: "Allow access" }));
    await waitFor(() =>
      expect(api.createGrant).toHaveBeenCalledWith(expect.objectContaining({ rolling: true })),
    );
  });

  it("turns the dial on a login from Only you to Some agents", async () => {
    defaults();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("vault-item-item-1"));
    expect(await screen.findByTestId("item-who")).toBeInTheDocument();
    expect(screen.getByText(/An agent asking for this is told no such login exists/)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("who-some_agents"));
    await waitFor(() => expect(api.setItemWho).toHaveBeenCalledWith("item-1", "some_agents"));
  });

  // [REQ:SEC-DOOR-001]
  it("shows at your door on every page and answers from the top bar", async () => {
    defaults();
    renderWithProviders(<App />);
    const door = await screen.findByTestId("at-your-door");
    expect(door).toHaveTextContent("1 at your door");
    fireEvent.click(door);
    await waitFor(() => expect(screen.getByText("Let someone in")).toBeInTheDocument());
  });

  // [REQ:SEC-DOOR-002]
  it("shows a names-free lock surface with Everyone out", async () => {
    defaults();
    api.status.mockReset();
    api.status.mockResolvedValue({
      vault_id: "personal",
      status: "locked",
      key_available: true,
      supports_recovery: true,
    });
    api.requests.mockResolvedValue({
      requests: [
        {
          id: "request-1",
          requested_by: "agent-echo",
          item_id: "item-1",
          operation: "use",
          request_digest: "d",
          status: "pending",
          created_at: "2026-01-01T00:00:00Z",
        },
      ],
    });
    renderWithProviders(<App />);
    expect(api.items).not.toHaveBeenCalled();
    await screen.findByTestId("locked-everyone-out");
    expect(screen.getByTestId("locked-counts")).toHaveTextContent("1 waiting");
    // No names while locked.
    expect(screen.queryByText("agent-echo")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("locked-everyone-out"));
    await waitFor(() => expect(api.exitEveryone).toHaveBeenCalled());
  });

  it("plays last night from the activity timeline", async () => {
    defaults();
    const previous = new Date();
    previous.setDate(previous.getDate() - 1);
    previous.setHours(20, 0, 0, 0);
    api.audit.mockResolvedValue({
      events: [
        {
          id: "e1",
          actor_id: "agent-echo",
          action: "item.reveal",
          item_id: "item-1",
          outcome: "success",
          created_at: previous.toISOString(),
        },
      ],
    });
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Timeline" }));
    fireEvent.click(await screen.findByTestId("play-last-night"));
    expect(await screen.findByRole("dialog", { name: "Last night, played" })).toBeInTheDocument();
    expect(screen.getByText(/went to/)).toHaveTextContent("agent-echo went to GitHub");
  });

  it("shows the agents page from the navigation", async () => {
    defaults();
    api.grants.mockResolvedValue({
      grants: [
        {
          id: "g1",
          item_id: "item-1",
          principal_type: "agent",
          principal_id: "agent-echo",
          selector_mode: "current_snapshot",
          members: [],
          operations: ["use"],
          status: "active",
          expires_at: new Date(Date.now() + 3600000).toISOString(),
        },
      ],
    });
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Agents" }));
    const echo = await screen.findByTestId("agent-agent-echo");
    expect(echo).toHaveTextContent("GitHub");
  });

  // [REQ:SEC-HOME-001]
  it("opens Home to show who needs you", async () => {
    defaults();
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Home" }));
    expect(await screen.findByTestId("home-headline")).toHaveTextContent("at your door");
  });

  // [REQ:SEC-UX-002]
  // [REQ:SEC-UI-CUT-001]
  // [REQ:SEC-HOME-001]
  it("lands on Home at the root address and keeps the vault at /vault", async () => {
    defaults();
    window.history.replaceState({}, "", "/");
    renderWithProviders(<App />);
    expect(await screen.findByTestId("home-headline")).toBeInTheDocument();
    // Home is the landing; the vault is one step away and keeps its own address.
    fireEvent.click(await screen.findByRole("button", { name: "Passwords" }));
    expect(await screen.findByRole("heading", { name: "Passwords" })).toBeInTheDocument();
    expect(window.location.pathname).toBe("/vault");
  });

  it("shows what to put right on Checkup", async () => {
    defaults();
    api.checkup.mockResolvedValue({
      scanned: 1,
      reused_passwords: [],
      old_passwords: ["item-1"],
      generated_at: "2026-01-01T00:00:00Z",
    });
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Checkup" }));
    const chore = await screen.findByTestId("chore-old");
    expect(chore).toHaveTextContent("over a year old");
    expect(chore).toHaveTextContent("GitHub");
  });

  // [REQ:SEC-FIND-001]
  it("opens Find from anywhere and selects a saved login", async () => {
    defaults();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());

    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    await screen.findByRole("dialog", { name: "Find" });

    const field = screen.getByRole("textbox", { name: "Find" });
    fireEvent.change(field, { target: { value: "GitHub" } });
    await act(async () => {
      fireEvent.keyDown(field, { key: "Enter" });
    });
    expect(screen.queryByRole("dialog", { name: "Find" })).not.toBeInTheDocument();
  });

  it("clears revealed values when the vault is locked", async () => {
    defaults();
    api.status.mockReset();
    api.status
      .mockResolvedValueOnce({
        vault_id: "personal",
        status: "unlocked",
        key_available: true,
        supports_recovery: true,
      })
      .mockResolvedValue({
        vault_id: "personal",
        status: "locked",
        key_available: true,
        supports_recovery: true,
      });
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("vault-item-item-1"));
    fireEvent.click(screen.getByRole("button", { name: /show saved fields/i }));
    await waitFor(() => expect(screen.getByText(/fixture-value-123/)).toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: /lock now/i }));
    expect(await screen.findByText("Team calendar")).toBeVisible();
    expect(screen.queryByText(/fixture-value-123/)).not.toBeInTheDocument();
    expect(screen.queryByTestId("vault-unlock")).toBeNull();
  });

  // [REQ:SEC-UX-002]
  it("shows the lock boundary and opens a new item form", async () => {
    defaults();
    api.status.mockResolvedValue({
      vault_id: "personal",
      status: "locked",
      key_available: true,
      supports_recovery: true,
    });
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByLabelText("Add"));
    await waitFor(() => expect(screen.getByRole("heading", { name: "Unlock your vault" })).toBeInTheDocument());
    expect(screen.getByRole("button", { name: /^unlock$/i })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /new item/i })).not.toBeInTheDocument();
    api.status.mockResolvedValue({ status: "unlocked" });
    fireEvent.click(screen.getByRole("button", { name: /^unlock$/i }));
    expect(await screen.findByText("Add a login or key")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /save encrypted item/i })).toBeInTheDocument();
  });

  it("keeps required validation and Enter submission on the RCL-owned create form", async () => {
    defaults();
    const user = userEvent.setup();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: /new item/i }));

    const name = screen.getByLabelText("Name");
    await user.keyboard("{Enter}");
    expect(api.create).not.toHaveBeenCalled();

    await user.type(name, "SSH key{Enter}");
    await waitFor(() =>
      expect(api.create).toHaveBeenCalledWith({
        type: "login",
        name: "SSH key",
        username: "",
        uri: "",
        fields: { password: "", notes: "" },
      }),
    );
  });

  // [REQ:SEC-CARD-001]
  it("shows a card as yours and locks its dial", async () => {
    defaults();
    api.items.mockResolvedValue({
      items: [
        {
          id: "card-1",
          vault_id: "personal",
          type: "card",
          name: "Visa",
          who: "only_me",
          acts_for_you: true,
          tags: [],
          favorite: false,
          trashed: false,
          revision: 1,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
      ],
    });
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByTestId("vault-item-card-1"));
    expect(await screen.findByText("Hidden — reveal to see it")).toBeInTheDocument();
    expect(screen.getByTestId("who-some_agents")).toBeDisabled();
    expect(screen.getByTestId("who-every_agent")).toBeDisabled();
    expect(screen.getByTestId("who-only_me")).not.toBeDisabled();
    const fields = { number: "4242424242424242", cvc: "123", expiry: "12/29", cardholder: "Robin Harbor" };
    api.reveal.mockResolvedValueOnce({ fields });
    expect(screen.queryByText(/4242424242424242/)).not.toBeInTheDocument();
    const writeText = vi.fn().mockResolvedValue(undefined);
    const previous = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    try {
      fireEvent.click(screen.getByTestId("vault-reveal"));
      for (const [field, value] of Object.entries(fields)) {
        fireEvent.click(await screen.findByText("Copy " + field));
        expect(writeText).toHaveBeenLastCalledWith(value);
      }
      expect(writeText).toHaveBeenCalledTimes(4);
    } finally {
      if (previous) Object.defineProperty(navigator, "clipboard", previous);
      else Reflect.deleteProperty(navigator, "clipboard");
    }
  });

  it("offers sign-in without reporting an outage or reading protected counts on HTTP 401", async () => {
    defaults();
    api.status.mockRejectedValue(Object.assign(new Error("Identity required"), { status: 401 }));
    renderWithProviders(<App />);
    expect(await screen.findByText("Team calendar")).toBeVisible();
    expect(screen.queryByText("Sign in to your vault")).toBeNull();
    fireEvent.click(screen.getByLabelText("Agents"));
    fireEvent.click(await screen.findByText("Manage agent rules"));
    expect(await screen.findByText("Sign in to your vault")).toBeVisible();
    fireEvent.click(screen.getByText("Cancel"));
    expect(await screen.findByText("Team calendar")).toBeVisible();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByTestId("locked-counts")).toBeNull();
    expect(api.accessSummary).not.toHaveBeenCalled();
    expect(screen.getByRole("main")).toHaveAttribute("data-experience-state", "ready");
    expect(api.items).not.toHaveBeenCalled();
    expect(api.requests).not.toHaveBeenCalled();
  });

  it("distinguishes an outage from sign-in and recovers on retry", async () => {
    defaults();
    api.status.mockRejectedValueOnce(new Error("Connection lost"));
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("Try again"));
    expect(await screen.findByTestId("vault-item-item-1")).toBeVisible();
    expect(api.enrollmentStatus).not.toHaveBeenCalled();
  });

  function personalEntry(personal_entry: "create" | "unlock" | "resume" | "open") {
    defaults();
    api.status.mockRejectedValueOnce(Object.assign(new Error("Sign in"), {status:401}));
    api.enrollmentStatus.mockResolvedValue({personal_entry, key_available:true, owner_token_configured:true});
    api.status.mockResolvedValue({status:"unlocked",passphrase_configured:personal_entry!=="resume"});
    api.accessSummary.mockResolvedValue({pending_asks:0, active_grants:0, open_sessions:0});
    api.requests.mockResolvedValue({requests:[]});
    api.items.mockResolvedValue({items:[]});
  }

  it("offers just a password or a skip, and opens the walkthrough after setting a password", async () => {
    personalEntry("create");
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("View private passwords"));
    const field = await screen.findByLabelText("New vault password");
    expect(screen.queryByText(/terminal|setup code|owner code|command|connect browser/i)).toBeNull();
    expect(screen.getByText("Skip for now")).toBeVisible();
    fireEvent.change(field, {target:{value:"short"}});
    fireEvent.click(screen.getByText("Set password"));
    expect(await screen.findByRole("alert")).toHaveTextContent("12");
    expect(api.start).not.toHaveBeenCalled();
    fireEvent.change(field, {target:{value:"fixture password"}});
    fireEvent.click(screen.getByText("Set password"));
    expect(await screen.findByText("Start walkthrough")).toBeVisible();
    expect(api.start).toHaveBeenCalledWith({action:"create",passphrase:"fixture password"});
    expect(api.unlock).not.toHaveBeenCalled();
  });

  it("skips without submitting a typed password and allows adding it in Settings", async () => {
    personalEntry("create");
    api.status.mockResolvedValue({status:"unlocked",passphrase_configured:false});
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("View private passwords"));
    fireEvent.change(await screen.findByLabelText("New vault password"), {target:{value:"discard me"}});
    fireEvent.click(screen.getByText("Skip for now"));
    expect(await screen.findByText("Start walkthrough")).toBeVisible();
    expect(api.start).toHaveBeenCalledWith({action:"skip"});
    fireEvent.click(screen.getByText("Skip tour"));
    fireEvent.click(await screen.findByLabelText("Settings"));
    fireEvent.change(await screen.findByLabelText("New vault password"), {target:{value:"another password"}});
    api.status.mockResolvedValue({status:"unlocked",passphrase_configured:true});
    fireEvent.click(screen.getByText("Set password"));
    expect(await screen.findByLabelText("Lock now")).toBeVisible();
    expect(api.start).toHaveBeenLastCalledWith({action:"create",passphrase:"another password"});
  });

  it("unlocks a returning user with only the vault password", async () => {
    personalEntry("unlock");
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("View private passwords"));
    const field = await screen.findByLabelText("Vault password");
    expect(screen.queryByText("Skip for now")).toBeNull();
    fireEvent.change(field, {target:{value:"existing password"}});
    fireEvent.click(screen.getByTestId("vault-unlock"));
    expect(await screen.findByLabelText("Lock now")).toBeVisible();
    expect(api.start).toHaveBeenCalledWith({action:"unlock",passphrase:"existing password"});
  });

  it("automatically opens a trusted returning browser without a password prompt", async () => {
    personalEntry("open");
    window.history.replaceState({}, "", "/");
    localStorage.setItem("pher-walkthrough-v1", "done");
    renderWithProviders(<App />);
    expect(await screen.findByLabelText("Lock now")).toBeVisible();
    expect(api.start).toHaveBeenCalledWith({action:"open"});
    expect(screen.queryByLabelText("Vault password")).toBeNull();
    expect(screen.queryByText("Start walkthrough")).toBeNull();
  });

  it("resumes only when the server recognizes this browser", async () => {
    personalEntry("resume");
    renderWithProviders(<App />);
    expect(await screen.findByLabelText("Set vault password")).toBeVisible();
    expect(api.start).toHaveBeenCalledWith({action:"skip"});
  });

  it("can practice offline without accessing any vault data", async () => {
    defaults();
    api.status.mockRejectedValue(new Error("Connection lost"));
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("Take the tour"));
    expect(await screen.findByText("Start walkthrough")).toBeVisible();
    expect(api.start).not.toHaveBeenCalled();
    expect(api.items).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Skip tour"));
    expect(await screen.findByText("Try again")).toBeVisible();
  });

  it("requires the original key before offering sign-in", async () => {
    defaults();
    api.status.mockRejectedValue(Object.assign(new Error("Sign in"), { status: 401 }));
    api.enrollmentStatus.mockResolvedValue({ key_available: false, owner_token_configured: true });
    renderWithProviders(<App />);
    expect(await screen.findByText("Your vault key is missing")).toBeVisible();
    expect(screen.queryByLabelText("Owner access code")).toBeNull();
  });

  it("shows authentication failures inside the sign in dialog", async () => {
    defaults();
    api.status.mockRejectedValue(Object.assign(new Error("Sign in"), { status: 401 }));
    api.enrollmentStatus.mockResolvedValue({ member_configured: true });
    api.items.mockRejectedValue(new Error("owner authentication required"));
    api.audit.mockRejectedValue(new Error("owner authentication required"));
    api.login.mockRejectedValue(new Error("invalid credentials"));
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("View private passwords"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    fireEvent.change(screen.getByLabelText("Email"), { target: { value: "owner@example.com" } });
    fireEvent.change(screen.getByLabelText(/^Password\b/), { target: { value: "wrong-password" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("invalid credentials"));

    api.login.mockRejectedValue("unstructured login failure");
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Sign in failed."));
  });

  it("reports recovery evidence separately from backup readiness", async () => {
    defaults();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Recovery" }));
    await waitFor(() => expect(screen.getByText("Authority key available")).toBeInTheDocument());
    expect(screen.getByText(/Backup: not_configured · Restore: not_run/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /preview import/i })).toBeInTheDocument();
  });

  it("surfaces tampered audit evidence in activity", async () => {
    defaults();
    api.audit.mockResolvedValue({
      integrity: "tampered",
      events: [
        {
          id: "event-1",
          actor_id: "owner",
          action: "item.reveal",
          outcome: "success",
          integrity_status: "tampered",
          created_at: "2026-09-06T00:00:00Z",
        },
      ],
    });
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Timeline" }));
    expect(await screen.findByText("Evidence tampered")).toBeInTheDocument();
  });

  // Both long journeys walk most of the app: ~1s alone, several times that on a
  // loaded host running every suite in parallel; the default 5s budget is too
  // tight, so each gets an explicit budget.
  it("covers access, source, settings, recovery, and edit journeys", async () => {
    defaults();
    api.requests.mockResolvedValue({
      requests: [
        {
          id: "request-1",
          grant_id: "grant-1",
          item_id: "item-1",
          operation: "use",
          request_digest: "digest-1",
          status: "pending",
          requested_by: "agent-1",
          created_at: "2026-12-24T20:00:00Z",
          reason: "finish the release",
          places: [{ item_id: "item-1", operation: "use" }],
        },
      ],
    });
    api.grants.mockResolvedValue({
      grants: [
        {
          id: "grant-1",
          item_id: "item-1",
          principal_type: "agent",
          principal_id: "agent-1",
          selector_mode: "current_snapshot",
          operations: ["use"],
          status: "active",
          expires_at: "2026-09-07T00:00:00Z",
        },
      ],
    });
    api.sources.mockResolvedValue({
      sources: [{ id: "source-1", kind: "native", label: "Local", status: "configured", capabilities: {} }],
    });
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Access" }));
    await waitFor(() => expect(screen.getByText("Let someone in")).toBeInTheDocument());
    fireEvent.change(screen.getByLabelText("Principal ID"), { target: { value: "agent-2" } });
    fireEvent.change(screen.getByLabelText("Login or key"), { target: { value: "item-1" } });
    fireEvent.click(screen.getByRole("button", { name: "Allow access" }));
    await waitFor(() => expect(api.grants).toHaveBeenCalled());
    fireEvent.click(screen.getByRole("button", { name: "Let in" }));
    await waitFor(() =>
      expect(api.approve).toHaveBeenCalledWith("request-1", "digest-1", "assurance-token", "job"),
    );
    fireEvent.click(screen.getByRole("button", { name: "Keep out" }));
    await waitFor(() => expect(api.deny).toHaveBeenCalledWith("request-1", "digest-1"));
    fireEvent.change(screen.getByLabelText("Membership mode"), { target: { value: "dynamic" } });
    expect(screen.getByText(/Future members matching this principal/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Explain effective access" }));
    await waitFor(() => expect(api.effectiveAccess).toHaveBeenCalledWith("grant-1", "item-1", "use"));
    fireEvent.click(screen.getByRole("button", { name: /revoke and inspect residuals/i }));
    await waitFor(() => expect(api.revokeGrant).toHaveBeenCalledWith("grant-1"));

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Sources" }));
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "Sources", level: 2 })).toBeInTheDocument(),
    );
    fireEvent.change(screen.getByLabelText("Label"), { target: { value: "Backup authority" } });
    fireEvent.submit(screen.getByRole("button", { name: "Register source" }));
    expect(api.source).toHaveBeenCalledWith({
      kind: "native",
      label: "Backup authority",
      endpoint: undefined,
      bootstrap_ref: undefined,
    });

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Connect browser" }));
    fireEvent.change(screen.getByLabelText(/^Owner access code/), { target: { value: "owner-token" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Add item" })).not.toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: "Recovery" }));
    await waitFor(() => expect(screen.getByText("Recovery and bin")).toBeInTheDocument());
    fireEvent.change(screen.getByLabelText("Native export JSON"), { target: { value: "bundle" } });
    fireEvent.click(screen.getByRole("button", { name: "Preview import" }));
    await waitFor(() => expect(api.preview).toHaveBeenCalledWith("bundle"));
    fireEvent.click(screen.getByRole("button", { name: "Commit import" }));
    await waitFor(() => expect(api.commit).toHaveBeenCalledWith("bundle", "skip"));

    fireEvent.click(screen.getByRole("button", { name: "Passwords" }));
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("vault-item-item-1"));
    fireEvent.click(screen.getByRole("button", { name: /edit/i }));
    await waitFor(() => expect(screen.getByRole("dialog", { name: "Edit saved item" })).toBeInTheDocument());
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "GitHub updated" } });
    fireEvent.click(screen.getByRole("button", { name: "Save revision" }));
    await waitFor(() => expect(api.update).toHaveBeenCalled());
  }, 35_000);

  it("covers protected actions and provider controls without exposing values", async () => {
    defaults();
    api.login.mockResolvedValue({ access_token: "session-token" });
    api.sources.mockResolvedValue({
      sources: [
        {
          id: "source-1",
          kind: "onepassword",
          label: "Backup",
          status: "configured",
          endpoint: "https://vault.example",
          capabilities: { read: true },
        },
      ],
    });
    api.sourceHealth.mockResolvedValue({
      id: "source-1",
      kind: "onepassword",
      label: "Backup",
      status: "healthy",
      capabilities: { read: true },
    });
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: /new item/i }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Generated login" } });
    fireEvent.change(screen.getByLabelText("Website origin"), { target: { value: "https://example.com" } });
    fireEvent.change(screen.getByLabelText("Username"), { target: { value: "owner@example.com" } });
    fireEvent.change(screen.getByLabelText("Private notes"), { target: { value: "private" } });
    fireEvent.click(screen.getByRole("button", { name: "Generate" }));
    fireEvent.click(screen.getByRole("button", { name: "Save encrypted item" }));
    await waitFor(() => expect(api.create).toHaveBeenCalled());

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    const loginDialog = screen.getByRole("dialog", { name: "Sign in" });
    fireEvent.change(within(loginDialog).getByLabelText("Email"), { target: { value: "owner@example.com" } });
    fireEvent.change(within(loginDialog).getByLabelText(/^Password/), { target: { value: "password" } });
    fireEvent.click(within(loginDialog).getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(api.login).toHaveBeenCalledWith("owner@example.com", "password"));

    fireEvent.click(screen.getByRole("button", { name: "Access" }));
    await waitFor(() => expect(screen.getByText("Let someone in")).toBeInTheDocument());
    fireEvent.change(screen.getByLabelText("Principal type"), { target: { value: "human" } });
    fireEvent.change(screen.getByLabelText("Principal ID"), { target: { value: "human-1" } });
    fireEvent.change(screen.getByLabelText("Login or key"), { target: { value: "item-1" } });
    fireEvent.change(screen.getByLabelText("Membership mode"), { target: { value: "dynamic" } });
    fireEvent.change(screen.getByLabelText("Allowed operation"), { target: { value: "reveal" } });
    fireEvent.change(screen.getByLabelText("Destination or origin"), {
      target: { value: "https://example.com" },
    });
    fireEvent.change(screen.getByLabelText("Duration"), { target: { value: "1" } });
    fireEvent.click(screen.getByRole("button", { name: "Allow access" }));
    await waitFor(() => expect(api.grants).toHaveBeenCalled());

    fireEvent.click(screen.getByRole("button", { name: "Timeline" }));
    fireEvent.change(screen.getByLabelText("Filter activity"), { target: { value: "owner" } });
    fireEvent.change(screen.getByLabelText("Filter activity result"), { target: { value: "success" } });

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Sources" }));
    await waitFor(() => expect(screen.getByText("Backup")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Check health and capabilities" }));
    await waitFor(() => expect(api.sourceHealth).toHaveBeenCalledWith("source-1"));
  }, 35_000);

  // [REQ:SEC-UI-CUT-001]
  it("keeps direct page routes and mobile list detail return context aligned", async () => {
    defaults();
    renderWithProviders(<App />);
    await waitFor(() => expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("vault-item-item-1"));
    expect(screen.getByRole("button", { name: /back to passwords/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /back to passwords/i }));
    expect(screen.getByTestId("vault-item-item-1")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Recovery" }));
    await waitFor(() => expect(window.location.pathname).toBe("/recovery"));
    expect(screen.getByRole("heading", { name: "Recovery and bin", level: 2 })).toBeInTheDocument();
  });
});
describe("Browser workflow selectors", () => {
  afterEach(() => {
    cleanup();
    window.history.replaceState({}, "", "/");
    window.localStorage.clear();
    vi.clearAllMocks();
  });

  for (const page of [
    "home",
    "vault",
    "agents",
    "access",
    "activity",
    "checkup",
    "settings",
    "sources",
    "recovery",
  ]) {
    for (const status of ["locked", "unlocked"]) {
      it(`resolves the ${page} workflow against the ${status} screen`, async () => {
        defaults();
        api.status.mockResolvedValue({ vault_id: "personal", status, key_available: true });
        window.history.replaceState({}, "", page === "home" ? "/" : "/" + page);
        renderWithProviders(<App />);
        const route = selectors["route." + page];
        const ready = selectors["ready." + page];
        if (!route || !ready) throw new Error("Missing browser selectors for " + page);
        await waitFor(() => expect(document.querySelector(ready)).toBeInTheDocument());
        expect(document.querySelector(route)).toContainElement(document.querySelector(ready));
        const workspace = screen.getByRole("main");
        expect(workspace).toHaveAttribute("data-experience-surface", "routed-page");
        expect(workspace).toHaveAttribute("data-experience-state", "ready");
        if (status === "locked") {
          expect(screen.getByTestId("locked-counts")).toBeInTheDocument();
          expect(screen.getByTestId("locked-everyone-out")).toBeInTheDocument();
          expect(api.items).not.toHaveBeenCalled();
          expect(api.requests).not.toHaveBeenCalled();
          expect(workspace.querySelector(".sheet.locked")).toBeInTheDocument();
        } else {
          expect(document.querySelector(ready)?.closest("main [data-experience-surface]")).toBeTruthy();
        }
        expect(api.reveal).not.toHaveBeenCalled();
      });
    }
  }
});
describe("Daily use", () => {
  function openAsk(extra: Record<string, unknown>) {
    api.requests.mockResolvedValue({
      requests: [
        { id: "review", request_digest: "exact", requested_by: "Echo", status: "pending", ...extra },
      ],
    });
    window.history.replaceState({}, "", "/access");
    renderWithProviders(<App />);
  }
  it("distinguishes explicit signup from providing a missing password", async () => {
    openAsk({ kind: "missing_login", origin: "https://example.test" });
    fireEvent.change(await screen.findByLabelText("Existing password"), { target: { value: "discard" } });
    click("Open a new account");
    expect(screen.queryByLabelText("Existing password")).toBeNull();
    click("One visit");
    click("Save and let in");
    await waitFor(() =>
      expect(api.approve).toHaveBeenCalledWith("review", "exact", "assurance-token", "once", {
        vault_id: "personal",
        login_new_account: true,
      }),
    );
    expect(api.assurance).toHaveBeenCalledWith("approve-access-request:review:once:new_account", "exact", "");
  });
  it("shows the exact counterparty and amount before authorizing once", async () => {
    openAsk({
      kind: "money",
      proposal: {
        amount: "4.25",
        currency: "USD",
        counterparty: "Corner shop",
        purpose: "Lunch",
        reference: "order 12",
      },
    });
    expect(await screen.findByText("4.25 USD")).toBeVisible();
    expect(screen.getByText("Corner shop")).toBeVisible();
    click("Authorize once");
    await waitFor(() =>
      expect(api.approve).toHaveBeenCalledWith("review", "exact", "assurance-token", "job"),
    );
  });
  it("returns a manual handoff without authorizing a new job", async () => {
    openAsk({ kind: "hands", status: "owner_turn", session_id: "visit" });
    fireEvent.click(await screen.findByText("Give back"));
    await waitFor(() => expect(api.giveBack).toHaveBeenCalledWith("review", "exact", ""));
    expect(api.approve).not.toHaveBeenCalled();
  });
  beforeEach(() => {
    defaults();
    window.history.replaceState({}, "", "/vault");
  });
  afterEach(() => {
    cleanup();
    window.history.replaceState({}, "", "/");
    localStorage.clear();
    vi.clearAllMocks();
    vi.restoreAllMocks();
  });
  const open = async () => {
    renderWithProviders(<App />);
    return screen.findByTestId("vault-item-item-1");
  };
  const click = (name: string) => fireEvent.click(screen.getByText(name));
  const enter = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });

  // [REQ:SEC-CARD-001]
  it("keeps the card address with the card, never a previous login", async () => {
    await open();
    fireEvent.click(screen.getByLabelText("Add"));
    enter("Name", "Travel");
    enter("Sign-in code setup key (optional)", "discard-me");
    enter("Item type", "card");
    enter("Website for filling (optional)", "https://shop.example");
    enter("Name on card", "Invented person");
    enter("Expiry", "12/31");
    fireEvent.change(screen.getByPlaceholderText("4242 4242 4242 4242"), {
      target: { value: "4242 4242 4242 4242" },
    });
    fireEvent.change(screen.getByPlaceholderText("123"), { target: { value: "789" } });
    click("Save encrypted item");
    await waitFor(() =>
      expect(api.create).toHaveBeenCalledWith({
        type: "card",
        name: "Travel",
        uri: "https://shop.example",
        fields: {
          cardholder: "Invented person",
          expiry: "12/31",
          number: "4242424242424242",
          cvc: "789",
          notes: "",
        },
      }),
    );
  });
  it("keeps the form open when a passkey reference has an invalid site", async () => {
    api.create.mockRejectedValueOnce(new Error("HTTPS required"));
    await open();
    click("New item");
    enter("Name", "Mail");
    enter("Item type", "passkey");
    enter("Website origin", "http://mail.test");
    fireEvent.change(screen.getByPlaceholderText("Paste or generate a value"), {
      target: { value: "reference" },
    });
    click("Save encrypted item");
    expect(await screen.findByRole("alert")).toHaveTextContent("HTTPS required");
    expect(screen.getByLabelText("Name")).toHaveValue("Mail");
    click("Cancel");
    expect(screen.queryByLabelText("Name")).toBeNull();
  });
  it("can edit ordinary fields and replace a password, preserving unknown fields", async () => {
    api.reveal.mockResolvedValue({ fields: { password: "old", notes: "note", other: "retain" } });
    fireEvent.click(await open());
    click("Edit");
    await screen.findByText("Save revision");
    enter("Username", "new");
    enter("Origin", "https://new.test");
    enter("Notes", "new note");
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "temporary" } });
    click("Make a new one");
    await waitFor(() => expect(screen.getByLabelText("Password")).toHaveValue("Generated-123!"));
    await act(async () => {
      click("Save revision");
    });
    expect(api.update).toHaveBeenCalledWith(
      "item-1",
      1,
      expect.objectContaining({
        username: "new",
        uri: "https://new.test",
        fields: { password: "Generated-123!", notes: "new note", other: "retain" },
      }),
    );
  });
  it("copies only the chosen field, obtains a fresh code, then removes the item from view", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    api.code.mockResolvedValue({ code: "123456", expires_at: new Date(Date.now() + 30000).toISOString() });
    const generated = crypto.randomUUID();
    api.reveal.mockResolvedValue({ fields: { totp: "EXAMPLE", password: generated } });
    fireEvent.click(await open());
    click("Copy username");
    expect(writeText).toHaveBeenLastCalledWith("alice");
    click("Show saved fields");
    fireEvent.click(await screen.findByText("Copy password"));
    expect(writeText).toHaveBeenLastCalledWith(generated);
    click("Copy authenticator link");
    expect(writeText).toHaveBeenLastCalledWith(expect.stringContaining("otpauth://totp/"));
    click("Show TOTP code");
    fireEvent.click(await screen.findByText("Copy code"));
    expect(writeText).toHaveBeenLastCalledWith("123456");
    click("Move to bin");
    await waitFor(() => expect(screen.queryByText("123456")).toBeNull());
    expect(api.trash).toHaveBeenCalledWith("item-1");
  });
  it("asks before restoring and binds a version restore to the current revision", async () => {
    api.history.mockResolvedValue({ history: [{ version: 2, id: "record", changed_at: "2026-12-24" }] });
    const decision = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(await open());
    fireEvent.click(await screen.findByText("Restore version 2"));
    expect(api.restoreVersion).not.toHaveBeenCalled();
    await act(async () => {
      click("Restore version 2");
    });
    expect(api.restoreVersion).toHaveBeenCalledWith("item-1", 2, 1);
    expect(decision).toHaveBeenCalledTimes(2);
  });
  it("opens the right ask from a login and chooses a single visit", async () => {
    api.agents.mockResolvedValue({
      agents: [{ id: "id", principal_id: "planet:pike", name: "Pike", status: "named" }],
    });
    api.requests.mockResolvedValue({
      requests: [
        {
          id: "r",
          request_digest: "bound",
          item_id: "item-1",
          status: "pending",
          operation: "use",
          requested_by: "planet:pike",
        },
      ],
    });
    fireEvent.click(await open());
    fireEvent.click(await screen.findByText(/Pike is asking · Answer/));
    fireEvent.click(await screen.findByText("One visit"));
    click("Let in");
    await waitFor(() => expect(api.approve).toHaveBeenCalledWith("r", "bound", "assurance-token", "once"));
    expect(api.assurance).toHaveBeenCalledWith("approve-access-request:r:once", "bound", "");
  });
  it("filters by kind, opens the bin and restores a removed item", async () => {
    await open();
    enter("Filter item type", "card");
    expect(screen.getByTestId("password-empty")).toBeVisible();
    api.items.mockResolvedValue({
      items: [{ name: "Mail", id: "old", trashed: true, type: "login", revision: 1 }],
    });
    click("Bin and import");
    const restoreItem = await screen.findByText("Restore");
    await act(async () => {
      fireEvent.click(restoreItem);
    });
    expect(api.restore).toHaveBeenCalledWith("old");
    enter("Duplicate policy", "rename");
    expect(screen.getByLabelText("Duplicate policy")).toHaveValue("rename");
  });
  it("changes picture style and checks an event from history", async () => {
    api.audit.mockResolvedValue({
      events: [
        {
          id: "visit",
          actor_id: "Agent",
          item_id: "item-1",
          action: "item.reveal",
          outcome: "success",
          created_at: "2026-12-25T03:00:00Z",
          destination: "https://mail.test",
        },
      ],
    });
    await open();
    fireEvent.click(screen.getByLabelText("Settings"));
    click("Use plain picture");
    expect(screen.getByTestId("plain-picture")).toBeInTheDocument();
    click("View history");
    fireEvent.click(await screen.findByTestId("play-event-visit"));
    expect(screen.getByRole("dialog")).toBeVisible();
    fireEvent.click(screen.getByLabelText("Close replay"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  // [REQ:SEC-UI-AUTH-001]
  it("restores strict mode from the persistent open warning", async () => {
    api.authorization.mockResolvedValue({ mode: "open", open_mode_available: true });
    api.setAuthorization.mockResolvedValue({ mode: "strict" });
    await open();
    fireEvent.click(screen.getByText(/Open for testing · Anyone/));
    await waitFor(() => expect(screen.getByTestId("authorization-open")).toBeDisabled());
    await act(async () => {
      fireEvent.click(screen.getByTestId("authorization-strict"));
    });
    expect(api.setAuthorization).toHaveBeenCalledWith("strict");
  });
  it("uses Find to open Sources, then collects an endpoint only when applicable", async () => {
    await open();
    fireEvent.click(screen.getByTestId("nav-find"));
    await act(async () => {
      fireEvent.click(screen.getByTestId("find-page-sources"));
    });
    enter("Source type", "onepassword");
    enter("HTTPS endpoint", "https://vault.test");
    expect(screen.getByLabelText("HTTPS endpoint")).toHaveValue("https://vault.test");
  });
  it("opens the selected chore directly in the saved login", async () => {
    api.checkup.mockResolvedValue({ scanned: 1, old_passwords: ["item-1"], reused_passwords: [] });
    await open();
    fireEvent.click(screen.getByLabelText("Checkup"));
    const choreItem = await screen.findByTestId("chore-item-item-1");
    await act(async () => {
      fireEvent.click(choreItem);
    });
    expect(screen.getByTestId("vault-reveal")).toBeInTheDocument();
  });
  it("retries a failed unlock without keeping the last attempted passphrase", async () => {
    api.status.mockResolvedValue({ status: "locked", passphrase_configured: true });
    api.unlock.mockRejectedValueOnce(new Error("Try again"));
    renderWithProviders(<App />);
    fireEvent.click(await screen.findByText("View private passwords"));
    await screen.findByTestId("vault-unlock");
    enter("Vault password", "example");
    fireEvent.click(screen.getByTestId("vault-unlock"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Try again");
    expect(screen.getByLabelText("Vault password")).toHaveValue("");
    click("Retry");
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });
});
