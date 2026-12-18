import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fetchProviderCatalogue } from "../api/provider-catalogue";
import { ProviderSetupPage } from "./ProviderSetupPage";
import { strings } from "../consts/strings";

const setupMock = vi.hoisted(() => ({
  listProviders: vi.fn(),
  getReadiness: vi.fn(),
  beginSetupStep: vi.fn(),
  verifyProvider: vi.fn(),
}));

vi.mock("@connectrpc/connect", () => ({ createClient: () => setupMock }));

const akashDescriptor = {
  id: "akash",
  name: "Akash",
  consoleUrl: "",
  credentialLogicalId: "vrooli/compute-manager",
  credentialField: "akash-testnet-wallet",
  credentialLabel: "Akash sandbox-2 wallet signing credential",
  credentialScopes: ["sign transactions"],
  consoleSteps: [
    { id: "console-api-key", title: "Enter an existing Akash Console API key securely", instructions: "fixture step", url: "/embedded/vrooli-onboarding/?target=local&step=credentials", decision: "fixture question" },
    { id: "wallet", title: "Enter the existing sandbox wallet securely", instructions: "fixture step", url: "/embedded/vrooli-onboarding/?target=local&step=credentials", decision: "fixture question" },
  ],
  probes: [],
  offers: [],
  billingFacts: {
      network: "sandbox-2",
    effect_mode: "stub",
    credential_reference: "credential-authority://vrooli/compute-manager/akash-testnet-wallet",
    market_source_credential_reference: "credential-authority://vrooli/compute-manager/akash-console-api-key",
    price_status: "no_valid_price",
    credential_authority_signer_status: "unverified",
    blocked_reason: "No verified signer or authoritative price catalogue",
    setup_actions_enabled: "false",
    read_only_probe_enabled: "false",
  },
};

describe("ProviderSetupPage Akash status", () => {
  beforeEach(() => vi.clearAllMocks());

  it("keeps offers visible without inferring readiness or offering actions on denial", async () => {
    setupMock.listProviders.mockResolvedValue({ providers: [{ ...akashDescriptor,
      offers: [{ id: "a", label: "Static offer", regions: [] }],
    }] });
    setupMock.getReadiness.mockRejectedValue(new Error("permission denied"));
    const catalogue = await fetchProviderCatalogue();
    expect(catalogue.providers[0]?.id).toBe("akash");
    expect(catalogue.readiness.akash).toBeUndefined();
    render(<ProviderSetupPage />);
    expect(await screen.findByText(strings.providerSetup.unavailable)).toBeInTheDocument();
    expect(screen.getByText(/Static offer/)).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByTestId("akash-readiness")).not.toBeInTheDocument();
  });

  it("states the Akash descriptor is absent instead of inventing readiness", async () => {
    setupMock.listProviders.mockResolvedValue({ providers: [] });
    render(<ProviderSetupPage />);
    expect(await screen.findByTestId("akash-not-listed")).toHaveTextContent(strings.providerSetup.akash.descriptorMissing);
    expect(screen.getByTestId("akash-not-listed")).toHaveTextContent(strings.providerSetup.akash.noActions);
    expect(screen.queryByRole("button", { name: /verify/i })).not.toBeInTheDocument();
  });

  it("shows the secure wallet entry and phone prompt without probing or treating the URI as readiness", async () => {
    setupMock.listProviders.mockResolvedValue({ providers: [akashDescriptor] });
    setupMock.getReadiness.mockResolvedValue({ readiness: {
      providerId: "akash", current: "credential_needed", credentialStatus: "not_configured", purchaseEnabled: false,
      marketSourceCredentialStatus: "not_configured", evidence: [], prices: [],
    } });
    render(<ProviderSetupPage />);
    const status = await screen.findByTestId("akash-readiness");
    expect(status).toHaveTextContent("sandbox-2");
    expect(status).toHaveTextContent("stub");
    expect(status).toHaveTextContent(strings.providerSetup.akash.signerUnverified);
    expect(status).toHaveTextContent("no_valid_price");
    expect(status).toHaveTextContent("No verified signer or authoritative price catalogue");
    expect(await screen.findByTestId("akash-no-price")).toHaveTextContent(strings.providerSetup.akash.noPriceFact);
    expect(screen.getByText(strings.providerSetup.akash.actionsDisabled)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent("not_configured");
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent("credential-authority://vrooli/compute-manager/akash-testnet-wallet");
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent(strings.providerSetup.akash.walletIdentifierCaveat);
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent("credential-authority://vrooli/compute-manager/akash-console-api-key");
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent(strings.providerSetup.akash.marketApiKeyCaveat);
    expect(screen.getByTestId("akash-wallet-entry")).toHaveTextContent(strings.providerSetup.akash.marketApiKeyNextStep);
    expect(screen.getAllByRole("link", { name: strings.providerSetup.akash.secureEntryAction }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole("button", { name: strings.providerSetup.ask })).toHaveLength(2);
    expect(screen.queryByRole("button", { name: /verify/i })).not.toBeInTheDocument();
    expect(setupMock.verifyProvider).not.toHaveBeenCalled();
    await userEvent.click(screen.getAllByRole("button", { name: strings.providerSetup.ask })[0]!);
    expect(setupMock.beginSetupStep).toHaveBeenCalledWith(expect.objectContaining({ providerId: "akash", stepId: "console-api-key" }));
  });

  it("rejects readiness from another provider and exposes no actions", async () => {
    setupMock.listProviders.mockResolvedValue({ providers: [akashDescriptor] });
    setupMock.getReadiness.mockResolvedValue({ readiness: {
      providerId: "hetzner", current: "purchase_enabled", credentialStatus: "configured",
      purchaseEnabled: true, evidence: [], prices: [],
    } });
    render(<ProviderSetupPage />);
    expect(await screen.findByText(strings.providerSetup.unavailable)).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByText(strings.providerSetup.eligible)).not.toBeInTheDocument();
  });

  it("rejects unsupported probes and incomplete price observations despite a purchase flag", async () => {
    setupMock.listProviders.mockResolvedValue({ providers: [{
      ...akashDescriptor, id: "hetzner", name: "Hetzner", consoleSteps: [],
      offers: [{ id: "cx23", regions: ["nbg1"] }],
    }] });
    setupMock.getReadiness.mockResolvedValue({ readiness: {
      providerId: "hetzner", current: "purchase_enabled", credentialStatus: "configured",
      purchaseEnabled: true, evidence: [], prices: [{
        provider: "hetzner", region: "nbg1", offerId: "cx23", size: "cx23", currency: "USD",
        taxBasis: "pre-tax", serverMinorPerMonth: 500n, ipv4MinorPerMonth: 0n,
        sourceUrl: "https://prices.example.invalid/", sourceVersion: "fixture",
        observedAt: { seconds: BigInt(Math.floor(Date.now() / 1000)), nanos: 0 },
      }],
    } });
    render(<ProviderSetupPage />);
    expect(await screen.findByText(strings.providerSetup.invalid)).toBeInTheDocument();
    expect(screen.getByText(strings.providerSetup.blocked)).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByText(strings.providerSetup.eligible)).not.toBeInTheDocument();
  });

  it("refreshes readiness while a phone decision is pending", async () => {
    vi.useFakeTimers();
    setupMock.listProviders.mockResolvedValue({ providers: [{ ...akashDescriptor, id: "hetzner", name: "Hetzner" }] });
    setupMock.getReadiness.mockResolvedValue({ readiness: {
      providerId: "hetzner", current: "needs_console_steps", credentialStatus: "missing", activeStep: "account", evidence: [], prices: [],
    } });
    try {
      render(<ProviderSetupPage />);
      await act(async () => { await Promise.resolve(); await Promise.resolve(); });
      expect(setupMock.getReadiness).toHaveBeenCalledTimes(1);
      await act(async () => { vi.advanceTimersByTime(3000); await Promise.resolve(); await Promise.resolve(); });
      expect(setupMock.getReadiness).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
