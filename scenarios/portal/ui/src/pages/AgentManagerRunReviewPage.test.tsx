import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { ChatAccountProvider } from "../features/chat/ChatAccount";
import { renderWithProviders } from "../test-utils";

const api = vi.hoisted(() => ({ getPortalAgentRun: vi.fn(), resolveApplication: vi.fn() }));
vi.mock("../api/chat", () => ({ getPortalAgentRun: api.getPortalAgentRun }));
vi.mock("../api/applications", () => ({ resolveApplication: api.resolveApplication }));
vi.mock("../features/surfaces/ScenarioViewerFrame", () => ({
  ScenarioViewerFrame: ({ src, title }: { src: string; title: string }) => <div data-testid="owner-frame" data-src={src} data-title={title} />,
}));
import { AgentManagerRunReviewPage } from "./AgentManagerRunReviewPage";

afterEach(cleanup);
beforeEach(() => {
  vi.resetAllMocks();
  api.resolveApplication.mockResolvedValue({ application: { scenario: "agent-manager", label: "Mizar" }, url: "http://localhost:21238/", variant: "live" });
});

function renderRoute(state: unknown, runId = "portal-run-1", account?: { id: string; realm: string; token: string; expires: number }) {
  return renderWithProviders(<ChatAccountProvider account={account}><MemoryRouter initialEntries={[{ pathname: `/apps/agent-manager/runs/${runId}`, state }]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
    <Routes><Route path="/apps/agent-manager/runs/:runId" element={<AgentManagerRunReviewPage />} /></Routes>
  </MemoryRouter></ChatAccountProvider>, { withoutRouter: true });
}

describe("AgentManagerRunReviewPage", () => {
  it("verifies the Portal chat/message association before opening the current owner diff route", async () => {
    api.getPortalAgentRun.mockResolvedValue({ runId: "portal-run-1", status: "NEEDS_REVIEW", terminal: false });
    const account = { id: "actor-1", realm: "local", token: "account-token", expires: Date.now() + 60_000 };
    renderRoute({ portalAgentRun: { chatId: "chat-1", messageId: "message-1", runId: "portal-run-1" } }, "portal-run-1", account);
    const owner = await screen.findByTestId("owner-frame");
    expect(api.getPortalAgentRun).toHaveBeenCalledWith("chat-1", "message-1", expect.objectContaining({ actor: JSON.stringify(["local", "actor-1"]), account: expect.objectContaining({ token: "account-token" }) }));
    expect(api.resolveApplication).toHaveBeenCalledWith("agent-manager", expect.any(AbortSignal), "direct", "live");
    expect(owner).toHaveAttribute("data-src", "http://localhost:21238/runs/portal-run-1?tab=diff");
    expect(screen.getByTestId("agent-manager-run-review-owner")).toHaveAttribute("data-owner-status", "NEEDS_REVIEW");
    expect(screen.getByText("agentRunReview.ownerBoundary")).toBeInTheDocument();
  });

  it("does not resolve or open an owner route if history state is absent", async () => {
    renderRoute(null);
    expect(await screen.findByRole("alert")).toHaveTextContent("agentRunReview.openFromChat");
    expect(api.getPortalAgentRun).not.toHaveBeenCalled();
    expect(api.resolveApplication).not.toHaveBeenCalled();
    expect(screen.queryByTestId("owner-frame")).not.toBeInTheDocument();
  });

  it("fails closed when the owner returns a different run identity", async () => {
    api.getPortalAgentRun.mockResolvedValue({ runId: "another-run", status: "running", terminal: false });
    renderRoute({ portalAgentRun: { chatId: "chat-1", messageId: "message-1", runId: "portal-run-1" } });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("agentRunReview.unavailable"));
    expect(api.resolveApplication).not.toHaveBeenCalled();
    expect(screen.queryByTestId("owner-frame")).not.toBeInTheDocument();
  });

  it("rejects a URL run ID that differs from the Portal admission identity before any owner request", async () => {
    renderRoute({ portalAgentRun: { chatId: "chat-1", messageId: "message-1", runId: "portal-run-1" } }, "other-run");
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("agentRunReview.unavailable"));
    expect(api.getPortalAgentRun).not.toHaveBeenCalled();
    expect(api.resolveApplication).not.toHaveBeenCalled();
    expect(screen.queryByTestId("owner-frame")).not.toBeInTheDocument();
  });

  it("keeps owner authorization failures visible and does not fall back to an arbitrary run", async () => {
    api.getPortalAgentRun.mockRejectedValue(new Error("owner denied"));
    renderRoute({ portalAgentRun: { chatId: "chat-1", messageId: "message-1", runId: "portal-run-1" } });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("agentRunReview.unavailable"));
    expect(api.resolveApplication).not.toHaveBeenCalled();
    expect(screen.queryByTestId("owner-frame")).not.toBeInTheDocument();
  });
});
