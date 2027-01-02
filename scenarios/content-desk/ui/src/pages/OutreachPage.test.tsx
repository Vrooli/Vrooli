import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "@vrooli/api-base/testing";
import { strings } from "../consts/strings";
import { OutreachPage } from "./OutreachPage";

const mocks = vi.hoisted(() => ({
  getOutreachOverview: vi.fn(),
  listOutreachCampaigns: vi.fn(),
  listOutreachPackets: vi.fn(),
  listOutreachProofAssets: vi.fn(),
  listOutreachExperiments: vi.fn(),
}));

vi.mock("../api/outreach", () => ({
  outreachClient: {
    getOutreachOverview: mocks.getOutreachOverview,
    listOutreachCampaigns: mocks.listOutreachCampaigns,
    listOutreachPackets: mocks.listOutreachPackets,
    listOutreachProofAssets: mocks.listOutreachProofAssets,
    listOutreachExperiments: mocks.listOutreachExperiments,
  },
}));

const overview = {
  ownerScenario: "content-desk",
  approvalBoundary: "vrooli-mail drafts + notification-hub operator approval + separate send grant",
  storeStatus: "registry JSON + SQLite operational store (schema v4)",
  campaignCount: 5,
  leadCount: 75,
  qualifiedLeadCount: 60,
  heldLeadCount: 14,
  failedLeadCount: 1,
  sequenceCount: 10,
  preparedPacketCount: 17,
  submittedCount: 0,
  approvedCount: 0,
  declinedCount: 0,
  deliveredCount: 0,
  uncertainDeliveryCount: 0,
  failedDeliveryCount: 0,
  suppressionCount: 0,
  responseDraftCount: 0,
  experimentCount: 2,
  experimentAssignmentCount: 34,
  proofAssetCount: 21,
  rulesUpdated: "2026-12-15",
  rulesReviewStatus: "operator_legal_review_required",
  sourceFamilyCount: 8,
  nextActions: ["17 prepared approval packet(s) await exact operator review"],
};

function resolveDefaults() {
  mocks.getOutreachOverview.mockResolvedValue({ overview });
  mocks.listOutreachCampaigns.mockResolvedValue({
    campaigns: [{
      id: "aquila-launch-partners",
      line: "O15",
      project: "vrooli-marketing",
      title: "Aquila launch partners",
      status: "prepared_not_approved",
      offerName: "Aquila launch coverage",
      priceState: "no paid offer",
      leadCount: 20,
      qualifiedLeadCount: 19,
      heldLeadCount: 0,
      failedLeadCount: 1,
      packetCount: 2,
      submittedCount: 0,
      approvedCount: 0,
      sequenceIds: ["partner-email"],
      requiredGates: ["public_business_page", "manual_review"],
    }],
  });
  mocks.listOutreachPackets.mockResolvedValue({
    packets: [{ proposalId: "p1", campaignId: "aquila-launch-partners", leadId: "AQ-001", state: "prepared_not_submitted", kind: "first_touch" }],
  });
  mocks.listOutreachProofAssets.mockResolvedValue({
    proofAssets: [{ name: "Aquila fact sheet", path: "outreach/proof/aquila-launch/fact-sheet.md", status: "prepared", campaignIds: ["aquila-launch-partners"] }],
  });
  mocks.listOutreachExperiments.mockResolvedValue({
    experiments: [{
      id: "aquila-channel-cohorts",
      campaignId: "aquila-launch-partners",
      name: "Aquila channel cohorts",
      mode: "observational_strategy",
      status: "assigned",
      assignmentCount: 20,
      arms: [{ arm: "newsletter", strategy: "partner-email", sequenceId: "partner-email", weight: 1, leadCount: 5 }],
    }],
  });
}

describe("OutreachPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    resolveDefaults();
  });

  it("shows the approval boundary, qualification counts and prepared work", async () => {
    renderWithProviders(<OutreachPage />, { withoutRouter: true });
    expect(await screen.findByTestId("page-outreach")).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.boundaryTitle)).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.boundaryNote)).toBeInTheDocument();
    expect(screen.getByText("Aquila launch partners")).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.leadStats)).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.packetStats)).toBeInTheDocument();
    expect(screen.getByText("17 prepared approval packet(s) await exact operator review")).toBeInTheDocument();
    expect(screen.getByText("Aquila fact sheet")).toBeInTheDocument();
    expect(screen.getByText("Aquila channel cohorts")).toBeInTheDocument();
  });

  it("keeps load failures retryable and empty lists explicit", async () => {
    mocks.getOutreachOverview.mockRejectedValueOnce(new Error("outreach API offline"));
    renderWithProviders(<OutreachPage />, { withoutRouter: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("outreach API offline");
    expect(screen.getByRole("button", { name: strings.pages.outreach.retry })).toBeInTheDocument();
    cleanup();

    mocks.listOutreachCampaigns.mockResolvedValueOnce({ campaigns: [] });
    mocks.listOutreachPackets.mockResolvedValueOnce({ packets: [] });
    mocks.listOutreachProofAssets.mockResolvedValueOnce({ proofAssets: [] });
    mocks.listOutreachExperiments.mockResolvedValueOnce({ experiments: [] });
    renderWithProviders(<OutreachPage />, { withoutRouter: true });
    expect(await screen.findByText(strings.pages.outreach.campaignsEmpty)).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.packetsEmpty)).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.proofEmpty)).toBeInTheDocument();
    expect(screen.getByText(strings.pages.outreach.experimentsEmpty)).toBeInTheDocument();
  });

  it("retries after a failure", async () => {
    mocks.getOutreachOverview.mockRejectedValueOnce(new Error("outreach API offline"));
    renderWithProviders(<OutreachPage />, { withoutRouter: true });
    fireEvent.click(await screen.findByRole("button", { name: strings.pages.outreach.retry }));
    await waitFor(() => expect(screen.getByText("Aquila launch partners")).toBeInTheDocument());
  });
});
