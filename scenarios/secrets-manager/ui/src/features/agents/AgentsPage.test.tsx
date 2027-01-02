import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AgentsPage } from "./AgentsPage";

const api = vi.hoisted(() => ({
  grants: vi.fn(),
  requests: vi.fn(),
  agents: vi.fn(),
  name: vi.fn(),
  stopCrew: vi.fn(),
  stop: vi.fn(),
}));
vi.mock("../../lib/passwordManagerApi", () => ({
  listGrants: api.grants,
  listAccessRequests: api.requests,
  listAgents: api.agents,
  nameAgent: api.name,
  stopCrew: api.stopCrew,
  stopAgent: api.stop,
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("the agents page", () => {
  // [REQ:SEC-AGENTS-001]
  it("shows each agent and what it may open, a table, and the rules", async () => {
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
          expires_at: "2099-12-25T00:00:00Z",
        },
      ],
    });
    api.requests.mockResolvedValue({
      requests: [
        {
          id: "r1",
          requested_by: "agent-nova",
          item_id: "item-1",
          operation: "use",
          request_digest: "d",
          status: "pending",
          created_at: "2026-12-24T20:00:00Z",
        },
      ],
    });
    api.agents.mockResolvedValue({
      agents: [
        {
          id: "planet:echo",
          workspace_id: "workspace-a",
          tool: "claude-code",
          project: "conversation-1",
          principal_id: "agent-echo",
          name: "Echo",
          status: "named",
          created_at: "2026-12-24T19:00:00Z",
        },
      ],
    });
    renderWithProviders(<AgentsPage itemNames={new Map([["item-1", "GitHub"]])} />);

    const echo = await screen.findByTestId("agent-agent-echo");
    expect(echo).toHaveTextContent("GitHub");
    expect(echo).toHaveTextContent("Echo");
    expect(screen.getByTestId("agent-where-agent-echo")).toHaveTextContent("claude-code · conversation-1");
    expect(screen.getByTestId("agent-waiting-agent-nova")).toHaveTextContent("1 waiting");

    fireEvent.click(screen.getByTestId("agents-view-table"));
    expect(screen.getByTestId("agents-table")).toHaveTextContent("GitHub");
    expect(screen.getByTestId("agents-table")).toHaveTextContent("Echo");

    fireEvent.click(screen.getByTestId("agents-view-rules"));
    expect(screen.getByTestId("agents-rules")).toHaveTextContent("Only you");
  });

  // [REQ:SEC-PLANET-002]
  it("asks the owner to name a new agent and confirms the name", async () => {
    api.grants.mockResolvedValue({ grants: [] });
    api.requests.mockResolvedValue({ requests: [] });
    api.agents.mockResolvedValue({
      agents: [
        {
          id: "planet:nova",
          workspace_id: "workspace-a",
          tool: "codex",
          principal_id: "agent-nova",
          name: "Codex",
          status: "new",
          created_at: "2026-12-24T19:00:00Z",
        },
      ],
    });
    api.name.mockResolvedValue({});
    renderWithProviders(<AgentsPage itemNames={new Map()} />);

    expect(await screen.findByTestId("agent-unnamed-agent-nova")).toHaveTextContent("Needs a name");
    fireEvent.change(screen.getByTestId("agent-name-input-agent-nova"), { target: { value: "Nova" } });
    fireEvent.click(screen.getByTestId("agent-name-save-agent-nova"));
    await waitFor(() => expect(api.name).toHaveBeenCalledWith("planet:nova", "Nova"));
  });

  it("says plainly when nobody is there yet", async () => {
    api.grants.mockResolvedValue({ grants: [] });
    api.requests.mockResolvedValue({ requests: [] });
    api.agents.mockResolvedValue({ agents: [] });
    renderWithProviders(<AgentsPage itemNames={new Map()} />);
    expect(await screen.findByTestId("agents-empty")).toBeInTheDocument();
  });

  it("reports a load failure instead of a blank page", async () => {
    api.grants.mockRejectedValue(new Error("owner authentication required"));
    api.requests.mockRejectedValue(new Error("owner authentication required"));
    api.agents.mockRejectedValue(new Error("owner authentication required"));
    renderWithProviders(<AgentsPage itemNames={new Map()} />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("owner authentication required"));
  });
});
// [REQ:SEC-PLANET-002]
it("stops a named agent and displays a failed stop without changing its name", async () => {
  api.grants.mockResolvedValue({ grants: [] });
  api.requests.mockResolvedValue({ requests: [] });
  api.agents.mockResolvedValue({
    agents: [{ id: "planet", principal_id: "echo", name: "Echo", status: "named" }],
  });
  api.stop.mockRejectedValueOnce(new Error("Cannot reach this computer")).mockResolvedValueOnce({});
  renderWithProviders(<AgentsPage itemNames={new Map()} />);
  fireEvent.click(await screen.findByTestId("agent-stop-echo"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Cannot reach this computer");
  fireEvent.click(screen.getByTestId("agent-stop-echo"));
  await waitFor(() => expect(api.stop).toHaveBeenCalledTimes(2));
  expect(api.stop).toHaveBeenCalledWith("planet");
});

// [REQ:SEC-AGENTS-001]
it("links a waiting login from both table and agent, and distinguishes a live visit", async () => {
  api.grants.mockResolvedValue({ grants: [] });
  api.requests.mockResolvedValue({
    requests: [{ id: "ask", requested_by: "echo", item_id: "mail", status: "pending", operation: "use" }],
  });
  api.agents.mockResolvedValue({
    agents: [
      { id: "planet", principal_id: "echo", inside_item_ids: ["other"], name: "Echo", status: "named" },
    ],
  });
  const answer = vi.fn();
  renderWithProviders(
    <AgentsPage
      itemNames={
        new Map([
          ["mail", "Mail"],
          ["other", "Files"],
        ])
      }
      onAnswer={answer}
    />,
  );
  expect(await screen.findByText("Inside Files")).toBeVisible();
  fireEvent.click(screen.getByText("Answer · Mail"));
  fireEvent.click(screen.getByTestId("agents-view-table"));
  fireEvent.click(screen.getByText("Asking"));
  fireEvent.click(screen.getByTestId("agents-view-agents"));
  expect(screen.getByText("Inside Files")).toBeVisible();
  expect(answer.mock.calls).toEqual([["ask"], ["ask"]]);
});

it("groups forty agents consistently and lets the owner return from any crew", async () => {
  api.agents.mockResolvedValue({
    agents: Array.from({ length: 40 }, (_, i) => ({
      id: "planet:" + i,
      name: "Worker " + i,
      principal_id: "worker" + i,
      status: "named",
    })),
  });
  api.grants.mockResolvedValue({ grants: [] });
  api.requests.mockResolvedValue({ requests: [] });
  renderWithProviders(<AgentsPage itemNames={new Map()} />);
  fireEvent.click(await screen.findByText("Crew 1"));
  expect(screen.getAllByRole("article")).toHaveLength(8);
  fireEvent.click(screen.getByText("Stop crew"));
  fireEvent.click(screen.getByText("Stop 8 agents"));
  await waitFor(() =>
    expect(api.stopCrew).toHaveBeenCalledWith([
      "planet:0",
      "planet:1",
      "planet:10",
      "planet:11",
      "planet:12",
      "planet:13",
      "planet:14",
      "planet:15",
    ]),
  );
  fireEvent.click(screen.getByText("All crews"));
  expect(screen.getByText("Crew 5")).toBeInTheDocument();
});
