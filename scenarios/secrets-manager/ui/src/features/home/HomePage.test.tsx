import { renderWithProviders } from "../../test-utils";
import { act, cleanup, screen, waitFor, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AccessRequest, VaultItem } from "../../lib/passwordManagerApi";
import { HomePage } from "./HomePage";

const api = vi.hoisted(() => ({
  exit: vi.fn(),
  summary: vi.fn(),
  requests: vi.fn(),
  assurance: vi.fn(),
  approve: vi.fn(),
  deny: vi.fn(),
  grants: vi.fn(),
  agents: vi.fn(),
  projectKeys: vi.fn(),
}));
vi.mock("../../lib/passwordManagerApi", () => ({
  getAccessSummary: api.summary,
  exitEveryoneOut: api.exit,
  listAccessRequests: api.requests,
  issueAssurance: api.assurance,
  approveAccessRequest: api.approve,
  denyAccessRequest: api.deny,
  listGrants: api.grants,
  listAgents: api.agents,
  getSharedCredentialInventory: api.projectKeys,
}));

function item(overrides: Partial<VaultItem> = {}): VaultItem {
  return {
    id: "item-1",
    vault_id: "personal",
    type: "login",
    name: "GitHub",
    tags: [],
    favorite: false,
    trashed: false,
    revision: 1,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

function ask(overrides: Partial<AccessRequest> = {}): AccessRequest {
  return {
    id: "r1",
    grant_id: "",
    item_id: "item-1",
    operation: "use",
    request_digest: "d",
    status: "pending",
    requested_by: "agent-echo",
    places: [{ item_id: "item-1", operation: "use" }],
    created_at: "2026-01-01T00:00:00Z",
    expires_at: "2026-01-01T00:30:00Z",
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
beforeEach(() => {
  api.grants.mockResolvedValue({ grants: [] });
  api.agents.mockResolvedValue({ agents: [] });
  api.projectKeys.mockResolvedValue({ credentials: [] });
});

describe("the home page", () => {
  // [REQ:SEC-HOME-001]
  it("says who needs you and shows the ask", async () => {
    api.summary.mockResolvedValue({ pending_asks: 1, active_grants: 0, open_sessions: 0 });
    api.requests.mockResolvedValue({ requests: [ask()] });
    renderWithProviders(<HomePage items={[item()]} unlocked onOpenPage={() => undefined} />);
    expect(await screen.findByTestId("home-headline")).toHaveTextContent("1 at your door");
    expect(screen.getByTestId("home-waiting")).toHaveTextContent("1");
    expect(await screen.findAllByText("GitHub")).not.toHaveLength(0);
  });

  // [REQ:SEC-HOME-001]
  it("says plainly when nobody is waiting", async () => {
    api.summary.mockResolvedValue({ pending_asks: 0, active_grants: 2, open_sessions: 1 });
    api.requests.mockResolvedValue({ requests: [] });
    renderWithProviders(<HomePage items={[]} unlocked onOpenPage={() => undefined} />);
    expect(await screen.findByTestId("home-headline")).toHaveTextContent("No one needs you right now");
    expect(screen.getByTestId("home-quiet")).toBeInTheDocument();
  });

  // The host credential authority is the project's credentials; an empty
  // personal vault must not make the app read as "0 credentials".
  it("shows how many project keys are configured", async () => {
    api.summary.mockResolvedValue({ pending_asks: 0, active_grants: 0, open_sessions: 0 });
    api.requests.mockResolvedValue({ requests: [] });
    api.projectKeys.mockResolvedValue({
      credentials: [
        { identity: "a", field: "k", label: "A", required: false, configured: true, state: "configured" },
        { identity: "b", field: "k", label: "B", required: false, configured: false, state: "missing" },
      ],
    });
    renderWithProviders(<HomePage items={[]} unlocked onOpenPage={() => undefined} />);
    expect(await screen.findByTestId("home-project-keys")).toHaveTextContent(
      "Your project credentials (1)",
    );
  });

  // [REQ:SEC-HOME-001]
  it("keeps a locked vault names-free", async () => {
    api.summary.mockResolvedValue({ pending_asks: 1, active_grants: 0, open_sessions: 0 });
    renderWithProviders(<HomePage items={[item()]} unlocked={false} onOpenPage={() => undefined} />);
    expect(await screen.findByTestId("home-locked")).toBeInTheDocument();
    expect(api.requests).not.toHaveBeenCalled();
  });

  it("offers a way to the rest of the vault", async () => {
    api.summary.mockResolvedValue({ pending_asks: 0, active_grants: 0, open_sessions: 0 });
    api.requests.mockResolvedValue({ requests: [] });
    const pages: string[] = [];
    renderWithProviders(<HomePage items={[]} unlocked onOpenPage={(page) => pages.push(page)} />);
    await waitFor(() => expect(api.summary).toHaveBeenCalled());
    screen.getByTestId("home-go-checkup").click();
    expect(pages).toEqual(["checkup"]);
  });

  // [REQ:SEC-PICTURE-001]
  it("shows the planets picture from real grants and asks", async () => {
    api.summary.mockResolvedValue({ pending_asks: 1, active_grants: 1, open_sessions: 0 });
    api.requests.mockResolvedValue({ requests: [ask()] });
    api.grants.mockResolvedValue({
      grants: [
        {
          id: "g1",
          vault_id: "personal",
          item_id: "item-1",
          principal_type: "agent",
          principal_id: "agent-echo",
          selector_mode: "current_snapshot",
          members: [],
          operations: ["use"],
          expires_at: "2027-01-01T00:00:00Z",
          status: "active",
        },
      ],
    });
    api.agents.mockResolvedValue({
      agents: [
        {
          id: "p1",
          workspace_id: "local",
          tool: "claude",
          project: "demo",
          principal_id: "agent-echo",
          name: "Echo",
          status: "named",
          created_at: "",
        },
      ],
    });
    renderWithProviders(<HomePage items={[item()]} unlocked onOpenPage={() => undefined} />);
    const planet = await screen.findByTestId("planet-agent-echo");
    expect(planet).toHaveTextContent("Echo");
    expect(screen.getByTestId("planet-door-agent-echo")).toHaveTextContent("GitHub");
    expect(screen.getByTestId("planet-asking-agent-echo")).toHaveTextContent("1 asking");
  });
});

it("opens the exact job and exposes a fifth request through the full queue", async () => {
  api.summary.mockResolvedValue({ pending_asks: 5, inside_agents: 1, open_sessions: 8 });
  api.requests.mockResolvedValue({
    requests: ["tonight", "scope_change", "new_account", "odd", "hands"].map((kind, index) =>
      ask({ id: String(index), kind, origin: "https://mail.test", reason: "nightly run" }),
    ),
  });
  const answer = vi.fn(),
    open = vi.fn();
  renderWithProviders(<HomePage items={[]} unlocked onOpenPage={open} onAnswer={answer} />);
  fireEvent.click(await screen.findByRole("button", { name: /tonight.*Answer/i }));
  expect(answer).toHaveBeenCalledWith("0");
  expect(screen.getAllByText("“nightly run”")).toHaveLength(4);
  expect(screen.getByTestId("home-summary")).toHaveTextContent("1 inside");
  fireEvent.click(screen.getByText("See all 5"));
  expect(open).toHaveBeenCalledWith("access");
});
it("never says everyone left when the computer cannot be reached", async () => {
  api.summary.mockResolvedValue({ pending_asks: 0, open_sessions: 2 });
  api.requests.mockResolvedValue({ requests: [] });
  api.exit.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({});
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
  const open = vi.fn();
  renderWithProviders(<HomePage items={[item()]} unlocked onOpenPage={open} />);
  fireEvent.click(await screen.findByText("See your passwords"));
  expect(open).toHaveBeenCalledWith("vault");
  fireEvent.click(screen.getByText("Your answers"));
  expect(open).toHaveBeenLastCalledWith("access");
  await act(async () => {
    fireEvent.click(screen.getByText("Everyone out"));
  });
  fireEvent.click(await screen.findByText(/Couldn’t send everyone out/));
  await screen.findByText("See your passwords");
  await act(async () => {
    fireEvent.click(screen.getByText("Everyone out"));
  });
  expect(api.exit).toHaveBeenCalledTimes(2);
  confirm.mockRestore();
});
it("lets a new owner start with one login after retrying", async () => {
  api.summary.mockRejectedValueOnce(new Error("offline")).mockResolvedValue({ pending_asks: 0 });
  api.requests.mockResolvedValue({ requests: [] });
  const add = vi.fn();
  renderWithProviders(<HomePage items={[]} unlocked onOpenPage={() => undefined} onAdd={add} />);
  fireEvent.click(await screen.findByText(/Couldn’t check/));
  fireEvent.click(await screen.findByText("Add your first login"));
  expect(add).toHaveBeenCalledOnce();
});

it("puts requests before picture links in keyboard order", async () => {
  api.summary.mockResolvedValue({ pending_asks: 1, open_sessions: 0 });
  api.requests.mockResolvedValue({ requests: [ask()] });
  renderWithProviders(<HomePage plain items={[item()]} unlocked onOpenPage={vi.fn()} />);
  const invitation = await screen.findByRole("button", { name: /agent-echo needs GitHub/ });
  const picture = screen.getByTestId("plain-picture");
  expect(invitation.compareDocumentPosition(picture) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

it("puts the nearest deadline first and keeps dates across midnight", async () => {
  const today = new Date();
  const tomorrow = new Date(today);
  tomorrow.setDate(today.getDate() + 1);
  api.summary.mockResolvedValue({ pending_asks: 2 });
  api.requests.mockResolvedValue({ requests: [
    ask({ id: "later", expires_at: tomorrow.toISOString() }),
    ask({ id: "sooner", status: "owner_turn", expires_at: today.toISOString() }),
  ] });
  renderWithProviders(<HomePage items={[item()]} unlocked onOpenPage={() => undefined} />);
  const cards = await screen.findAllByText(/Waits until/);
  expect(cards[0]?.querySelector("time")?.textContent).toBe(today.toLocaleString(undefined, { timeStyle: "short" }));
  expect(cards[1]?.querySelector("time")?.textContent).toBe(tomorrow.toLocaleString(undefined, { dateStyle: "short", timeStyle: "short" }));
});

it("keeps practice choices local and yields immediately to an incoming request", async () => {
  api.summary.mockResolvedValue({ pending_asks: 0 });
  api.requests.mockResolvedValue({ requests: [] });
  const finish = vi.fn();
  const props = { items: [], unlocked: true, plain: true, onOpenPage: vi.fn(), onFinishTour: finish };
  const view = renderWithProviders(<HomePage {...props} />);
  const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
  await screen.findByText("Getting started");
  click("Start walkthrough");
  expect(screen.getByText(/fictional agent/)).toBeVisible();
  click("Review request");
  click("Leave out");
  click("Let in");
  expect(screen.getByText(/You chose GitHub only/)).toBeVisible();
  click("Back");
  click("Keep out");
  expect(screen.getByText(/Echo got no access/)).toBeVisible();
  expect(api.approve).not.toHaveBeenCalled();
  expect(api.deny).not.toHaveBeenCalled();
  api.summary.mockResolvedValue({ pending_asks: 1 });
  api.requests.mockResolvedValue({ requests: [ask()] });
  view.rerender(<HomePage {...props} revision={1} />);
  expect(await screen.findByTestId("home-waiting")).toHaveTextContent("1");
  expect(screen.queryByText("Getting started")).toBeNull();
  expect(finish).not.toHaveBeenCalled();
});
