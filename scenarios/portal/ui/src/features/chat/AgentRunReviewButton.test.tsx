import { afterEach, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { AgentRunReviewButton } from "./AgentRunReviewButton";
import { renderWithProviders } from "../../test-utils";

afterEach(cleanup);
function LocationProbe() {
  const location = useLocation();
  const state = location.state as { portalAgentRun?: { chatId: string; messageId: string; runId: string } } | null;
  return <output data-testid="location-probe" data-path={location.pathname} data-chat={state?.portalAgentRun?.chatId} data-message={state?.portalAgentRun?.messageId} data-run={state?.portalAgentRun?.runId} />;
}

it("routes only the exact chat, message, and owner run identity into Agent Manager review", async () => {
  const user = userEvent.setup();
  renderWithProviders(<MemoryRouter initialEntries={["/chat"]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
    <AgentRunReviewButton chatId="chat-owner-a" messageId="message-owner-a" runId="run-owner-a" />
    <LocationProbe />
  </MemoryRouter>, { withoutRouter: true });
  await user.click(screen.getByTestId("chat-review-agent-run-button"));
  const probe = screen.getByTestId("location-probe");
  expect(probe).toHaveAttribute("data-path", "/apps/agent-manager/runs/run-owner-a");
  expect(probe).toHaveAttribute("data-chat", "chat-owner-a");
  expect(probe).toHaveAttribute("data-message", "message-owner-a");
  expect(probe).toHaveAttribute("data-run", "run-owner-a");
});

it("does not offer an owner route without a run ID", () => {
  renderWithProviders(<MemoryRouter initialEntries={["/chat"]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
    <AgentRunReviewButton chatId="chat-1" messageId="message-1" />
    <LocationProbe />
  </MemoryRouter>, { withoutRouter: true });
  expect(screen.queryByTestId("chat-review-agent-run-button")).not.toBeInTheDocument();
  expect(screen.getByTestId("location-probe")).toHaveAttribute("data-path", "/chat");
});
