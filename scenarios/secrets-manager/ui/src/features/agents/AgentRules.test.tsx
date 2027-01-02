import { afterEach, it, expect, vi } from "vitest";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { AgentRules } from "./AgentRules";
import { Confirmation } from "../asking/confirmationContext";
import type { Agent } from "../../lib/passwordManagerApi";
const change = vi.hoisted(() => vi.fn());
const resume = vi.hoisted(() => vi.fn());
vi.mock("../../lib/passwordManagerApi", () => ({ changeAgentRule: change, resumeAgent: resume }));
const agent: Agent = {
  id: "a",
  principal_id: "principal",
  tool: "worker",
  workspace_id: "local",
  status: "named",
  name: "Echo",
  created_at: "",
};
const item = {
  id: "1",
  name: "Example",
  type: "login",
  vault_id: "personal",
  uri: "https://example.test",
  who: "some_agents" as const,
  tags: [],
  favorite: false,
  trashed: false,
  revision: 1,
  created_at: "",
  updated_at: "",
};
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
it("offers walking in only for eligible shared addresses, asks for proof, and restores the previous rule", async () => {
  const proof = vi.fn().mockResolvedValue("once");
  const reload = vi.fn().mockResolvedValue(undefined);
  renderWithProviders(
    <Confirmation.Provider value={proof}>
      <AgentRules
        agent={agent}
        items={[item, { ...item, id: "2", acts_for_you: true }, { ...item, id: "3", who: "only_me" }]}
        rules={[{ agent_id: "a", item_id: "1", mode: "ask_first", expires_at: "2026-12-30" }]}
        reload={reload}
      />
    </Confirmation.Provider>,
  );
  fireEvent.click(screen.getByText(/What may/));
  const picker = screen.getByLabelText("Login or key");
  expect(screen.getAllByRole("option")).toHaveLength(3);
  fireEvent.change(picker, { target: { value: "2" } });
  expect(screen.queryByText("Walks in")).toBeNull();
  fireEvent.change(picker, { target: { value: "1" } });
  fireEvent.click(screen.getByText("Walks in"));
  await waitFor(() => expect(change).toHaveBeenCalledWith("a", "1", "always", "once"));
  await act(async () => {
    fireEvent.click(await screen.findByText("Undo"));
  });
  expect(change).toHaveBeenCalledWith("a", "1", "ask_first", undefined);
  expect(proof).toHaveBeenCalledOnce();
});
it("restarts only the selected agent and surfaces a failed proof", async () => {
  resume.mockRejectedValueOnce(new Error("Wrong passphrase"));
  const reload = vi.fn();
  renderWithProviders(
    <AgentRules agent={{ ...agent, status: "stopped" }} items={[]} rules={[]} reload={reload} />,
  );
  fireEvent.click(screen.getByText("Restart Echo"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Wrong passphrase");
  expect(reload).not.toHaveBeenCalled();
});
