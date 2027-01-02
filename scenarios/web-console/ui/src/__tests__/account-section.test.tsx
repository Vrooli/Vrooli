import { checkAccountState, checkSignedOutBindings } from "./accountExperience";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../test-utils";

vi.mock("../api/monetization", () => ({
  getBusinessAccountUsage: vi.fn(),
  getBusinessAccounts: vi.fn(),
  getSubscriptionSession: vi.fn(),
  getSubscriptionSummary: vi.fn(),
  getSubscriptionPlans: vi.fn(),
  provisionOpenRouterKey: vi.fn(),
  provisionSubscriptionSession: vi.fn(),
  removeOpenRouterKey: vi.fn(),
  testOpenRouterKey: vi.fn(),
}));

vi.mock("../lib/auth", () => ({
  canStartMachineSignIn: vi.fn().mockReturnValue(true),
  completeWebAuthCallback: vi.fn().mockResolvedValue(undefined),
  getAccessToken: vi.fn().mockResolvedValue(null),
  startSignIn: vi.fn().mockResolvedValue(undefined),
  signOut: vi.fn().mockResolvedValue(undefined),
}));

vi.mock("../api/machineConnect", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/machineConnect")>(),
  machineConnect: vi.fn(async () => ({ status: "disconnected" })),
}));

import { canStartMachineSignIn, startSignIn, signOut } from "../lib/auth";
import { machineConnect, parseMachineConnectView, type MachineConnectAction, type MachineConnectView } from "../api/machineConnect";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { APIError } from "../lib/errors";
import {
  getBusinessAccountUsage,
  getBusinessAccounts,
  getSubscriptionSession,
  getSubscriptionSummary,
  getSubscriptionPlans,
  provisionOpenRouterKey,
  provisionSubscriptionSession,
  removeOpenRouterKey,
  testOpenRouterKey,
} from "../api/monetization";
import { useAuthStore } from "../stores/authStore";
import { policyFor, distributionPolicy } from "../lib/distribution";
import AccountSection from "../components/settings/AccountSection";

const sessionMock = vi.mocked(getSubscriptionSession);
const summaryMock = vi.mocked(getSubscriptionSummary);
const saveKeyMock = vi.mocked(provisionOpenRouterKey);
const testKeyMock = vi.mocked(testOpenRouterKey);
const removeKeyMock = vi.mocked(removeOpenRouterKey);
const provisionSessionMock = vi.mocked(provisionSubscriptionSession);
const businessAccountsMock = vi.mocked(getBusinessAccounts);
const businessAccountUsageMock = vi.mocked(getBusinessAccountUsage);
// Keep the reactive store in the test so the action and displayed error
// follow the same path as an actual authentication failure.
beforeEach(() => {
  vi.clearAllMocks();
  useAuthStore.setState(useAuthStore.getInitialState());
});

describe("AccountSection", () => {
  beforeEach(() => {
    sessionMock.mockResolvedValue({ configured: false, canImportMachineToken: true });
    summaryMock.mockResolvedValue({ configured: false, plan_tier: "free" });
    businessAccountsMock.mockResolvedValue({ accounts: [] });
    businessAccountUsageMock.mockResolvedValue({ business_account_id: "", billing_period: "", tier: "free", limits: {}, usage: {}, reserved: {}, remaining: {}, display_credits: {} });
  });

  it("does not offer loopback sign-in from a tunnel and keeps machine access explicit", async () => {
    vi.mocked(canStartMachineSignIn).mockReturnValue(false);
    try {
      render(<AccountSection />);
      await waitFor(() => { expect(screen.getByRole("button", { name: "Refresh machine status" })).toBeEnabled(); });
      expect(screen.queryByText("Sign in or create account")).toBeNull();
      expect(screen.getByTestId("account-key-card")).toBeInTheDocument();
      expect(screen.queryByTestId("account-refresh-token")).toBeNull();
      expect(screen.queryByText("Connect machine")).toBeNull();
      expect(provisionSessionMock).not.toHaveBeenCalled();
      expect(startSignIn).not.toHaveBeenCalled();
    } finally {
      vi.mocked(canStartMachineSignIn).mockReturnValue(true);
    }
  });

  it("keeps sign-in available without advertising unverified machine setup", async () => {
    sessionMock.mockResolvedValue({ configured: false });
    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Sign in or create account")).toBeEnabled(); });
    expect(screen.queryByText("Connect with an administrator token instead")).toBeNull();
  });

  it("explains the signed-out local-first experience", async () => {
    render(<AccountSection />);

    await waitFor(() => { expect(screen.getByText("Your Vrooli account")).toBeInTheDocument(); });
    checkAccountState("signed-out");
    // The BAS flow opens the provider-key disclosure before asserting its input.
    fireEvent.click(screen.getByTestId("account-key-disclosure"));
    checkSignedOutBindings();
    expect(screen.queryByTestId("account-refresh-token")).toBeNull();
    expect(screen.getByText(/local models and your own keys always work here/)).toBeInTheDocument();
    expect(screen.getByRole("img", { name: /This machine works on its own/ })).toBeInTheDocument();
    // One primary action; billing needs an account first, so it is not offered yet.
    expect(screen.queryByText("Manage billing")).toBeNull();
    expect(screen.getByRole("region", { name: "Subscription and access" })).toBeInTheDocument();
  });

  it("shows usage facts for the selected business account", async () => {
    sessionMock.mockResolvedValue({ configured: true, provider_state: "available" });
    summaryMock.mockResolvedValue({ configured: true, status: "active", plan_tier: "pro", credits: 20 });
    businessAccountsMock.mockResolvedValue({ accounts: [
      { id: "acct-one", display_name: "Studio", role: "owner", created_at: "now" },
      { id: "acct-two", display_name: "Research", role: "member", created_at: "now" },
    ] });
    businessAccountUsageMock.mockImplementation((accountID) => Promise.resolve({
      business_account_id: accountID, billing_period: "2026-10", tier: "pro", limits: { ai_credits: 100 },
      usage: { ai_credits: accountID === "acct-one" ? 20 : 5 }, reserved: { ai_credits: 10 },
      remaining: { ai_credits: accountID === "acct-one" ? 70 : 85 }, display_credits: {},
    }));

    render(<AccountSection />);
    await screen.findByTestId("business-account-usage-summary");
    expect(within(screen.getByTestId("business-account-usage-summary")).getByText("Studio")).toBeInTheDocument();
    expect(businessAccountUsageMock).toHaveBeenCalledWith("acct-one");

    fireEvent.change(screen.getByTestId("business-account-select"), { target: { value: "acct-two" } });
    await waitFor(() => { expect(businessAccountUsageMock).toHaveBeenLastCalledWith("acct-two"); });
    await waitFor(() => { expect(within(screen.getByTestId("business-account-usage-summary")).getByText("Research")).toBeInTheDocument(); });
  });

  it("renders connected plan and credits", async () => {
    sessionMock.mockResolvedValue({ configured: true });
    summaryMock.mockResolvedValue({
      configured: true,
      status: "active",
      plan_tier: "pro",
      credits: { remaining: 72, limit: 100 },
      not_after: "2026-12-31T00:00:00Z",
    });

    render(<AccountSection />);

    await waitFor(() => { expect(screen.getByText("Vrooli account connected")).toBeInTheDocument(); });
    checkAccountState("signed-in");
    expect(screen.getAllByText("Pro").length).toBeGreaterThan(0);
    expect(screen.getByText("72")).toBeInTheDocument();
    expect(screen.getByText("Active")).toBeInTheDocument();
  });

  it("saves and verifies a write-only OpenRouter key", async () => {
    testKeyMock.mockResolvedValue({ valid: true, source: "openrouter", checked_at: "2026-09-02T12:00:00Z" });
    render(<AccountSection />);

    await waitFor(() => { expect(screen.getByLabelText("OpenRouter API key")).toBeInTheDocument(); });
    fireEvent.change(screen.getByLabelText("OpenRouter API key"), { target: { value: "sk-or-test" } });
    fireEvent.click(screen.getByText("Save", { selector: "button" }));
    await waitFor(() => { expect(saveKeyMock).toHaveBeenCalledWith("sk-or-test"); });

    fireEvent.click(screen.getByText("Test key"));
    await waitFor(() => { expect(screen.getByText(/Verified/)).toBeInTheDocument(); });
  });

  it("removes a stored OpenRouter key and reports it", async () => {
    removeKeyMock.mockResolvedValue(undefined as never);
    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Remove key")).toBeInTheDocument(); });
    fireEvent.click(screen.getByText("Remove key"));
    await waitFor(() => { expect(removeKeyMock).toHaveBeenCalledTimes(1); });
    await waitFor(() => { expect(screen.getByText(/OpenRouter key removed/)).toBeInTheDocument(); });
  });

  it("compares plans locally and keeps the hosted billing destination explicit", async () => {
    vi.mocked(getSubscriptionPlans).mockResolvedValueOnce([
      { scope:"bundle",appCount:3,name:"Full suite",tier:"solo",cents:4000,currency:"USD",period:"month",monthlyCredits:50,creditLabel:"credits",intro:false },
      { scope:"app",reviewPath:"/checkout?price_id=price_exact",name:"Test monthly",tier:"solo",cents:1250,currency:"USD",period:"month",monthlyCredits:50,creditLabel:"credits",intro:false },
      { scope:"app",name:"Test yearly",tier:"solo",cents:11000,currency:"USD",period:"year",monthlyCredits:50,creditLabel:"credits",intro:false },
    ]);
    const openSpy = vi.fn();
    vi.stubGlobal("open", openSpy);
    try {
      render(<AccountSection />);
      fireEvent.click(await screen.findByText("Compare plans"));
      expect(await screen.findByText("Test monthly")).toBeVisible();
      expect(screen.getByText("Web Console only")).toBeVisible();
      expect(screen.getByText("Full suite")).not.toBeVisible();
      fireEvent.click(screen.getByText("Include more apps"));
      expect(screen.getByText("Full suite")).toBeVisible();
      expect(screen.getByRole("link",{name:"Review Test monthly"})).toHaveAttribute("href",expect.stringContaining("/checkout?price_id=price_exact"));
      expect(screen.getByText(/12.50.*month/)).toBeVisible();
      fireEvent.click(screen.getByRole("tab", { name:"Yearly" }));
      expect(screen.getByText(/9.17.*month/)).toBeVisible();
      expect(screen.getByText(/110.00 billed yearly/)).toBeVisible();
      expect(screen.getByText("Test yearly")).toBeVisible();
      expect(screen.queryByText("Test monthly")).toBeNull();
      expect(openSpy).not.toHaveBeenCalled();
      expect(screen.getByRole("link",{name:"Review plans on Vrooli"})).toHaveAttribute("href",expect.stringMatching(/\/pricing$/));
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it.each([
    ["apple-store", "https://apps.apple.com/account/subscriptions"],
    ["google-play", "https://play.google.com/store/account/subscriptions"],
    ["microsoft-store", "https://account.microsoft.com/services"],
    ["unknown", ""],
  ] as const)("limits %s billing to its own manager", async (channel, url) => {
    const previous = { ...distributionPolicy };
    Object.assign(distributionPolicy, policyFor(channel));
    try {
      render(<AccountSection />);
      if (url) {
        expect(await screen.findByRole("link", { name: /Manage subscriptions with/ })).toHaveAttribute("href", url);
      } else {
        expect(await screen.findByText("Subscription changes are unavailable in this edition.")).toBeVisible();
      }
      expect(screen.queryByText("Manage billing")).toBeNull();
      expect(screen.queryByText("Compare plans")).toBeNull();
    } finally {
      Object.assign(distributionPolicy, previous);
    }
  });

  it("provisions a session from a pasted refresh token", async () => {
    provisionSessionMock.mockResolvedValue(undefined as never);
    render(<AccountSection />);
    fireEvent.click(await screen.findByText("Connect with an administrator token instead"));
    expect(screen.getByTestId("account-refresh-token")).toContainElement(screen.getByLabelText("Device-scoped refresh token"));
    const connect = screen.getByRole("button", { name: "Connect machine" });
    expect(connect).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Device-scoped refresh token"), { target: { value: "  refresh-xyz  " } });
    await waitFor(() => { expect(connect).toBeEnabled(); });
    sessionMock.mockResolvedValue({ configured: true });
    fireEvent.click(connect);
    expect(startSignIn).not.toHaveBeenCalled();
    await waitFor(() => { expect(provisionSessionMock).toHaveBeenCalledWith("refresh-xyz"); });
    await waitFor(() => { expect(screen.getByText(/Subscription connected securely/)).toBeInTheDocument(); });
  });

  it("waits for confirmed session state before claiming a machine connection", async () => {
    provisionSessionMock.mockResolvedValue(undefined as never);
    render(<AccountSection />);
    fireEvent.click(await screen.findByText("Connect with an administrator token instead"));
    fireEvent.change(screen.getByLabelText("Device-scoped refresh token"), { target: { value: "fixture" } });
    fireEvent.click(screen.getByText("Connect machine"));
    expect(await screen.findByText(/Machine connection is unconfirmed/)).toBeVisible();
    expect(screen.queryByText(/Subscription connected securely/)).toBeNull();
  });

  it("never submits a machine credential through ordinary sign-in", async () => {
    render(<AccountSection />);
    const setup = await screen.findByText("Connect with an administrator token instead");
    fireEvent.click(setup);
    fireEvent.change(screen.getByLabelText("Device-scoped refresh token"), { target: { value: "fixture" } });
    fireEvent.click(screen.getByText("Sign in or create account"));
    await waitFor(() => { expect(startSignIn).toHaveBeenCalledOnce(); });
    expect(provisionSessionMock).not.toHaveBeenCalled();
    expect(screen.queryByTestId("account-refresh-token")).toBeNull();
  });

  it("discards canceled machine credentials and keeps failed imports private", async () => {
    provisionSessionMock.mockRejectedValueOnce(new Error("secret-fixture"));
    render(<AccountSection />);
    const setup = await screen.findByText("Connect with an administrator token instead");
    fireEvent.click(setup);
    const fill = () => fireEvent.change(screen.getByLabelText("Device-scoped refresh token"), { target: { value: "secret-fixture" } });
    fill();
    fireEvent.click(setup);
    fireEvent.click(setup);
    expect(screen.getByLabelText("Device-scoped refresh token")).toHaveValue("");
    fill();
    fireEvent.click(screen.getByText("Connect machine"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not connect");
    expect(screen.getByLabelText("Device-scoped refresh token")).toHaveValue("");
    expect(document.body.textContent).not.toContain("secret-fixture");
  });

  it("shows structured sign-in failure details and its request reference", async () => {
    vi.mocked(startSignIn).mockRejectedValueOnce(new APIError(503, {
      message: "Identity provider is unavailable",
      code: "oauth_unavailable",
      category: "dependency",
    }, "request-auth-12"));

    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Sign in or create account")).toBeInTheDocument(); });
    fireEvent.click(screen.getByText("Sign in or create account"));

    expect(await screen.findByText(/Identity provider is unavailable/)).toBeInTheDocument();
    const detail = screen.getByText(/request request-auth-12/);
    expect(detail).toBeInTheDocument();
    expect(detail.compareDocumentPosition(screen.getByText("Connect with an administrator token instead")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("delegates successful sign-out to the auth store", async () => {
    sessionMock.mockResolvedValue({ configured: true });
    summaryMock.mockResolvedValue({ configured: true, status: "active", plan_tier: "pro" });
    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Sign out")).toBeInTheDocument(); });
    fireEvent.click(screen.getByText("Sign out"));
    await waitFor(() => { expect(signOut).toHaveBeenCalledTimes(1); });
    await waitFor(() => { expect(screen.getByText(/Signed out/)).toBeInTheDocument(); });
  });

  it("keeps a refused sign-out visible instead of showing success", async () => {
    vi.mocked(signOut).mockRejectedValueOnce(new APIError(503, {
      message: "Sign-out could not be confirmed",
      code: "dependency_unavailable",
      category: "dependency",
    }, "request-auth-28"));
    sessionMock.mockResolvedValue({ configured: true });
    summaryMock.mockResolvedValue({ configured: true, status: "active", plan_tier: "pro" });

    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Sign out")).toBeInTheDocument(); });
    fireEvent.click(screen.getByText("Sign out"));

    expect(await screen.findByText(/Sign-out could not be confirmed/)).toBeInTheDocument();
    expect(screen.getByText(/request-auth-28/)).toBeInTheDocument();
    expect(screen.queryByText(/Signed out/)).toBeNull();
  });
});


describe("shared account status presentation", () => {
  it("keeps local use available and announces summary failures accessibly", async () => {
    sessionMock.mockRejectedValue(new Error("temporary authority outage"));
    summaryMock.mockRejectedValue(new Error("temporary authority outage"));
    render(<AccountSection />);
    const error = await screen.findByRole("alert");
    expect(error).toHaveTextContent("Account status is temporarily unavailable");
    expect(screen.getByText(/local models and your own keys always work here/)).toBeInTheDocument();
  });
});


describe("connecting this computer from another device", () => {
  const url = "https://vrooli.example/auth/hosted#AbCd12_-" + "x".repeat(35);
  const pending = { status: "pending" as const, reference: "AbCd12_-", approvalUrl: url, expiresAt: Date.now() + 300_000, pollAfterMs: 5000 };
  const remoteAt = (https: boolean, pane = "live") => {
    vi.mocked(canStartMachineSignIn).mockReturnValue(false);
    vi.spyOn(window, "location", "get").mockReturnValue({ ...window.location, protocol: https ? "https:" : "http:" } as Location);
    useWorkspaceStore.setState({ activePane: pane, panes: [{ sessionId: "live", name: "Live" }, { sessionId: "other", name: "Other" }] } as never);
  };
  /** Answer each action; nothing is pending until "begin". */
  const serve = (answers: Partial<Record<MachineConnectAction, () => Promise<MachineConnectView>>>) => {
    vi.mocked(machineConnect).mockImplementation((_workspace, action) => answers[action]?.() ?? Promise.resolve({ status: "disconnected" }));
  };
  const newTab = () => {
    const tab = { opener: {}, location: { href: "" }, close: vi.fn() };
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    return tab;
  };
  beforeEach(() => {
    sessionMock.mockResolvedValue({ configured: false });
    summaryMock.mockResolvedValue({ configured: false });
  });
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

  it("approves on Vrooli in another tab and confirms only a verified connection", async () => {
    remoteAt(true);
    serve({ begin: async () => pending });
    const tab = newTab();
    render(<AccountSection />);
    fireEvent.click(await screen.findByText("Sign in or create account"));
    await waitFor(() => { expect(tab.location.href).toBe(url); });
    expect(machineConnect).toHaveBeenCalledWith("live", "begin");
    expect(startSignIn).not.toHaveBeenCalled();
    expect(await screen.findByTestId("account-connect-pending")).toHaveTextContent("AbCd12_-");
    expect(screen.queryByText("Sign in or create account")).toBeNull();
    expect(sessionStorage.getItem("web-console.continuation.intent")).toBeNull();
  });

  it("explains an unregistered installation instead of a dead end", async () => {
    remoteAt(true);
    serve({ begin: async () => ({ status: "unregistered" }) });
    newTab();
    render(<AccountSection />);
    fireEvent.click(await screen.findByText("Sign in or create account"));
    expect(await screen.findByTestId("account-connect-error")).toHaveTextContent(/isn't set up on this computer yet/);
  });

  it("picks up an approval the server still holds after a reload", async () => {
    remoteAt(true);
    serve({ resume: async () => pending });
    const open = vi.spyOn(window, "open");
    render(<AccountSection />);
    expect(await screen.findByTestId("account-connect-pending")).toHaveTextContent("AbCd12_-");
    expect(machineConnect).toHaveBeenCalledWith("live", "resume");
    expect(open).not.toHaveBeenCalled();
  });

  it("refuses an unsafe approval link before anything opens it", async () => {
    remoteAt(true);
    serve({ begin: async () => parseMachineConnectView({ status: "pending", scope: "account:connect", reference: "AbCd12_-", poll_after_seconds: 5,
      approval_url: url.replace("https:", "http:"), expires_at: new Date(Date.now() + 300_000).toISOString() }) });
    const tab = newTab();
    render(<AccountSection />);
    fireEvent.click(await screen.findByText("Sign in or create account"));
    expect(await screen.findByTestId("account-connect-error")).toBeInTheDocument();
    expect(tab.close).toHaveBeenCalled();
    expect(tab.location.href).toBe("");
    expect(screen.queryByTestId("account-connect-pending")).toBeNull();
  });

  it("keeps keyboard focus in the entry while sign-in becomes the approval and back", async () => {
    remoteAt(true);
    serve({ begin: async () => pending });
    newTab();
    render(<AccountSection />);
    const signIn = (await screen.findByText("Sign in or create account")).closest("button")!;
    signIn.focus();
    fireEvent.click(signIn);
    await waitFor(() => { expect(screen.getByTestId("account-connect-reopen")).toHaveFocus(); });
    const cancel = screen.getByRole("button", { name: "Cancel" });
    cancel.focus();
    fireEvent.click(cancel);
    await waitFor(() => { expect(screen.getByText("Sign in or create account").closest("button")).toHaveFocus(); });
    expect(machineConnect).toHaveBeenLastCalledWith("live", "cancel");
  });

  it("leaves focus where the person moved it while the approval starts", async () => {
    remoteAt(true);
    let finish!: (view: MachineConnectView) => void;
    serve({ begin: () => new Promise(resolve => { finish = resolve; }) });
    newTab();
    render(<AccountSection />);
    const signIn = (await screen.findByText("Sign in or create account")).closest("button")!;
    signIn.focus();
    fireEvent.click(signIn);
    const keys = screen.getByTestId("account-key-disclosure");
    keys.focus();
    finish(pending);
    await screen.findByTestId("account-connect-pending");
    expect(keys).toHaveFocus();
  });

  it("stops polling the previous workspace when the active pane changes", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    remoteAt(true);
    const polls: AbortSignal[] = [];
    vi.mocked(machineConnect).mockImplementation((workspace, action, signal) => {
      if (action === "resume" && workspace === "live" && !signal) return Promise.resolve(pending);
      if (signal) { polls.push(signal); return new Promise(() => {}); }
      return Promise.resolve({ status: "disconnected" });
    });
    render(<AccountSection />);
    await screen.findByTestId("account-connect-pending");
    await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
    expect(polls).toHaveLength(1);
    expect(polls[0]?.aborted).toBe(false);
    act(() => { useWorkspaceStore.setState({ activePane: "other" } as never); });
    expect(polls[0]?.aborted).toBe(true);
    expect(screen.queryByText("AbCd12_-")).toBeNull();
  });
});
