import { afterEach, it, expect, vi } from "vitest";
import { cleanup, screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { AskHistory } from "./Answers";
const load = vi.hoisted(() => vi.fn());
vi.mock("../../lib/passwordManagerApi", () => ({
  listAccessRequests: load,
  listAgents: async () => ({ agents: [] }),
}));
afterEach(() => cleanup());
it("filters tonight to unanswered requests and opens that job", async () => {
  const onAnswer = vi.fn();
  const ask = {
    id: "first",
    kind: "tonight",
    status: "pending",
    requested_by: "Juno",
    item_id: "login",
    reason: "Get receipts",
  };
  load.mockResolvedValueOnce({ requests: [ask, { ...ask, id: "old", status: "approved" }] });
  const { rerender } = renderWithProviders(<AskHistory tonight names={new Map()} onAnswer={onAnswer} />);
  fireEvent.click(await screen.findByText("Answer"));
  expect(onAnswer).toHaveBeenCalledWith("first");
  expect(screen.queryByText("You said yes")).toBeNull();
  rerender(<AskHistory tonight={false} names={new Map()} onAnswer={onAnswer} />);
  expect(screen.getByText("You said yes")).toBeVisible();
});
it("distinguishes missed answers from a failed connection", async () => {
  load.mockRejectedValueOnce(new Error());
  renderWithProviders(<AskHistory tonight names={new Map()} onAnswer={vi.fn()} />);
  expect(await screen.findByRole("alert")).toHaveTextContent("Couldn’t load");
});
it("replays an expired ask without claiming the agent signed in", async () => {
  load.mockResolvedValueOnce({
    requests: [
      { id: "expired", status: "expired", item_id: "n", requested_by: "Pike", reason: "Write notes" },
    ],
  });
  renderWithProviders(<AskHistory names={new Map([["n", "Notion"]])} tonight={false} onAnswer={vi.fn()} />);
  fireEvent.click(await screen.findByLabelText("Play ask from Pike"));
  const dialog = screen.getByRole("dialog", { name: "Unanswered ask" });
  expect(dialog).toHaveTextContent("Pike asked for Notion");
  expect(dialog).toHaveTextContent("Nobody answered");
  expect(screen.queryByText(/went to/)).toBeNull();
  fireEvent.click(screen.getByLabelText("Play"));
  fireEvent.click(screen.getByLabelText("Next"));
  expect(dialog).toHaveTextContent("Write notes");
  fireEvent.click(screen.getByLabelText("Close replay"));
  expect(screen.queryByRole("dialog")).toBeNull();
});
