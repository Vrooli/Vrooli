import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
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
  completeWebAuthCallback: vi.fn().mockResolvedValue(undefined),
  getAccessToken: vi.fn().mockResolvedValue(null),
  startSignIn: vi.fn().mockResolvedValue(undefined),
  signOut: vi.fn().mockResolvedValue(undefined),
}));

import { startSignIn, signOut } from "../lib/auth";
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
    sessionMock.mockResolvedValue({ configured: false });
    summaryMock.mockResolvedValue({ configured: false, plan_tier: "free" });
    businessAccountsMock.mockResolvedValue({ accounts: [] });
    businessAccountUsageMock.mockResolvedValue({ business_account_id: "", billing_period: "", tier: "free", limits: {}, usage: {}, reserved: {}, remaining: {}, display_credits: {} });
  });

  it("explains the signed-out local-first experience", async () => {
    render(<AccountSection />);

    await waitFor(() => { expect(screen.getByText("Not signed in")).toBeInTheDocument(); });
    expect(screen.getByTestId("account-free-access-card")).toBeInTheDocument();
    expect(screen.getByLabelText("Optional refresh token")).toBeInTheDocument();
    expect(screen.getByText("Local Ollama generation")).toBeInTheDocument();
    expect(screen.getByText(/Local workspace features stay available without an account/)).toBeInTheDocument();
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
      { name:"Test monthly",tier:"solo",cents:1250,currency:"USD",period:"month",monthlyCredits:50,creditLabel:"credits",intro:false },
      { name:"Test yearly",tier:"solo",cents:11000,currency:"USD",period:"year",monthlyCredits:50,creditLabel:"credits",intro:false },
    ]);
    const openSpy = vi.fn();
    vi.stubGlobal("open", openSpy);
    try {
      render(<AccountSection />);
      await waitFor(() => { expect(screen.getByText("Manage billing")).toBeInTheDocument(); });
      fireEvent.click(screen.getByText("Manage billing"));
      fireEvent.click(screen.getByText("Compare plans"));
      expect(await screen.findByText("Test monthly")).toBeVisible();
      expect(screen.getByText(/12.50.*month/)).toBeVisible();
      fireEvent.click(screen.getByRole("tab", { name:"Yearly" }));
      expect(screen.getByText("Test yearly")).toBeVisible();
      expect(screen.queryByText("Test monthly")).toBeNull();
      expect(openSpy).toHaveBeenCalledTimes(1);
      expect(String(openSpy.mock.calls[0]?.[0] ?? "")).toContain("/account");
      expect(screen.getByRole("link",{name:"Review plans on Vrooli"})).toHaveAttribute("href",expect.stringMatching(/\/pricing$/));
      expect(openSpy.mock.calls[0]?.[1]).toBe("_blank");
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
    await waitFor(() => { expect(screen.getByLabelText("Optional refresh token")).toBeInTheDocument(); });
    fireEvent.change(screen.getByLabelText("Optional refresh token"), { target: { value: "  refresh-xyz  " } });
    fireEvent.click(screen.getByText("Sign in"));
    await waitFor(() => { expect(provisionSessionMock).toHaveBeenCalledWith("refresh-xyz"); });
    await waitFor(() => { expect(screen.getByText(/Subscription connected securely/)).toBeInTheDocument(); });
  });

  it("shows structured sign-in failure details and its request reference", async () => {
    vi.mocked(startSignIn).mockRejectedValueOnce(new APIError(503, {
      message: "Identity provider is unavailable",
      code: "oauth_unavailable",
      category: "dependency",
    }, "request-auth-12"));

    render(<AccountSection />);
    await waitFor(() => { expect(screen.getByText("Sign in")).toBeInTheDocument(); });
    fireEvent.click(screen.getByText("Sign in"));

    expect(await screen.findByText(/Identity provider is unavailable/)).toBeInTheDocument();
    expect(screen.getByText(/request request-auth-12/)).toBeInTheDocument();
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
    expect(screen.getByTestId("account-free-access-card")).toBeInTheDocument();
    expect(screen.getByText("Local Ollama generation")).toBeInTheDocument();
  });
});
