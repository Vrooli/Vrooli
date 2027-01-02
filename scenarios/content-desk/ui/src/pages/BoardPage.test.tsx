import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "@vrooli/api-base/testing";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { BoardPage } from "./BoardPage";

const launchBlocker = "No active launch target";
const deliveryAction = "Verify the uncertain delivery";
const approvalBoundary = "Operator approval required";
const refreshFailure = "report unavailable";
const boardFailure = "board read unavailable";
const activeDraftId = "draft-active";
const campaignName = "Aquila";
const gapCapabilityName = "Generated video";
const healthyCapabilityName = "Copy writing";
const offerScenario = "web-console";
const offerNextAction = "Shipped; verify the release record.";

const mocks = vi.hoisted(() => ({
  listCapabilities: vi.fn(),
  readBoard: vi.fn(),
}));

vi.mock("../api/capabilities", () => ({ capabilitiesClient: { listCapabilities: mocks.listCapabilities } }));
vi.mock("../api/board", () => ({ readBoard: mocks.readBoard }));

describe("BoardPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.listCapabilities.mockResolvedValue({ capabilities: [] });
    mocks.readBoard.mockResolvedValue({
      program: "content-desk.board-read",
      version: "1",
      status: "ok",
      phase: "report",
      signals: { current_work: [], active_campaigns: [] },
      evidence: [],
      errors: [],
    });
  });

  it("uses the governed production queue and reports exclusions alongside outreach actions", async () => {
    mocks.readBoard.mockResolvedValue({ signals: {
      active_campaigns: [{ id: "campaign-1" }],
      current_work: [
        { draft_id: activeDraftId, status: "reviewed", campaign_id: "campaign-1", campaign_name: campaignName, channel: "x" },
      ],
      excluded_campaign_count: 17,
      excluded_draft_count: 22,
      blockers: [launchBlocker],
      outreach_read_status: "read",
      outreach: {
        campaign_count: 1, lead_count: 33, qualified_lead_count: 4, held_lead_count: 6, failed_lead_count: 1,
        prepared_packet_count: 3, submitted_count: 2, approved_count: 1, delivered_count: 0,
        uncertain_delivery_count: 1, failed_delivery_count: 0,
        next_actions: [deliveryAction],
        approval_boundary: approvalBoundary,
      },
    } });

    renderWithProviders(<BoardPage />);

    await screen.findByText(activeDraftId);
    expect(screen.getByText(/board.excludedCampaigns 17 .*board.excludedDrafts 22/)).toBeVisible();
    expect(screen.getByText(launchBlocker)).toBeVisible();
    expect(screen.getByText(deliveryAction)).toBeVisible();
    expect(screen.getByText(approvalBoundary)).toBeVisible();
    expect(screen.getByText(strings.board.outreach.metrics.lead_count).nextElementSibling).toHaveTextContent("33");
    expect(screen.getByText(strings.board.outreach.metrics.delivered_count).nextElementSibling).toHaveTextContent("0");
    expect(screen.getByRole("link", { name: strings.board.outreach.open })).toHaveAttribute("href", "/outreach");
    expect(screen.getByText(strings.board.nextAction.reviewed)).toBeInTheDocument();
    expect(screen.getAllByText(campaignName).length).toBeGreaterThan(0);

    mocks.readBoard.mockRejectedValue(new Error(refreshFailure));
    fireEvent.click(screen.getByTestId(selectors.pages.boardRefresh));
    await screen.findByText(refreshFailure);
    expect(screen.queryByText(activeDraftId)).not.toBeInTheDocument();
    expect(screen.queryByText("33")).not.toBeInTheDocument();
    expect(screen.getByText(strings.board.outreach.unavailable)).toBeVisible();
  });

  it("lists capability readiness gaps and omits healthy capabilities", async () => {
    mocks.listCapabilities.mockResolvedValue({
      capabilities: [
        {
          id: "cap-gap",
          name: gapCapabilityName,
          owner: "asset-studio",
          nextAction: "qualify output",
          definitionStatus: "documented",
          implementationStatus: "implemented",
          operationalReadiness: "unverified",
          outputQuality: "accepted-by-review",
          distributionConnectivity: "not-applicable",
        },
        {
          id: "cap-ok",
          name: healthyCapabilityName,
          owner: "prose-studio",
          nextAction: "",
          definitionStatus: "documented",
          implementationStatus: "implemented",
          operationalReadiness: "qualified-in-environment",
          outputQuality: "accepted-by-review",
          distributionConnectivity: "connected",
        },
      ],
    });

    renderWithProviders(<BoardPage />);

    await screen.findByText(gapCapabilityName);
    expect(screen.queryByText(healthyCapabilityName)).not.toBeInTheDocument();
    expect(screen.getByText(/board\.dimensions\.operational/)).toBeInTheDocument();
  });

  it("shows the empty state when no work or gaps remain", async () => {
    renderWithProviders(<BoardPage />);

    await screen.findAllByText(strings.board.emptyTitle);
    expect(screen.getByText(strings.board.outreach.unavailable)).toBeVisible();
    expect(screen.queryByText(strings.board.outreach.metrics.delivered_count)).not.toBeInTheDocument();
    expect(screen.getByTestId(selectors.pages.board)).toBeInTheDocument();
  });

  it("shows offer release readiness targets from the board read", async () => {
    mocks.readBoard.mockResolvedValue({
      program: "content-desk.board-read",
      version: "1",
      status: "ok",
      phase: "report",
      signals: {
        offer_read_status: "read",
        offer_readiness: {
          ladder_entries: 14,
          launch_scenarios: [offerScenario],
          launch_targets: [
            {
              scenario: offerScenario,
              node_id: "node-1",
              status: "TRIGGER_MET",
              release_rank: 1,
              readiness_goal_reported: false,
              readiness_goal_exists: null,
              readiness_goal_closed: null,
              readiness_approved_commit: "",
              blocked_by: [{ name: "ai-gateway", status: "IDEA" }],
              next_action: offerNextAction,
            },
          ],
          unknown_goal_state: 1,
        },
      },
      evidence: [],
      errors: [],
    });

    renderWithProviders(<BoardPage />);

    await screen.findByText(offerScenario);
    expect(screen.getByText(offerNextAction)).toBeInTheDocument();
    expect(screen.getByText(/ai-gateway/)).toBeInTheDocument();
  });

  it("keeps the owner board visible when the board read is unavailable", async () => {
    mocks.readBoard.mockRejectedValue(new Error(boardFailure));

    renderWithProviders(<BoardPage />);

    await screen.findByText(boardFailure);
    expect(screen.getByText(strings.board.offerUnavailable)).toBeVisible();
    expect(screen.getByTestId(selectors.pages.board)).toBeInTheDocument();
  });
});
