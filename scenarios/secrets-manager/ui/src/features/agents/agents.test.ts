import { describe, expect, it } from "vitest";
import type { AccessRequest, Agent, Grant } from "../../lib/passwordManagerApi";
import { agentRules, distinctPlaces, groupAgents, whereTheAgentIs, type AgentView } from "./agents";

function grant(overrides: Partial<Grant> = {}): Grant {
  return {
    id: "grant-1",
    vault_id: "personal",
    principal_type: "agent",
    principal_id: "agent-echo",
    selector_mode: "current_snapshot",
    members: [],
    operations: ["use"],
    expires_at: "2099-12-25T00:00:00Z",
    status: "active",
    ...overrides,
  };
}

function ask(overrides: Partial<AccessRequest> = {}): AccessRequest {
  return {
    id: "request-1",
    grant_id: "",
    item_id: "item-1",
    operation: "use",
    request_digest: "digest",
    status: "pending",
    requested_by: "agent-nova",
    expires_at: "2099-12-25T00:00:00Z",
    created_at: "2026-12-24T20:00:00Z",
    ...overrides,
  };
}

function first(agents: AgentView[]): AgentView {
  const agent = agents[0];
  if (!agent) {
    throw new Error("expected at least one agent");
  }
  return agent;
}

function agent(overrides: Partial<Agent> = {}): Agent {
  return {
    id: "planet:1",
    workspace_id: "workspace-a",
    tool: "claude-code",
    project: "conversation-1",
    principal_id: "agent-echo",
    name: "Echo",
    status: "named",
    created_at: "2026-12-24T19:00:00Z",
    ...overrides,
  };
}

describe("who may open what", () => {
  // [REQ:SEC-AGENTS-001]
  it("lists an agent with the logins it may open, named", () => {
    const agents = groupAgents([grant({ item_id: "item-1" })], [], new Map([["item-1", "GitHub"]]));
    expect(agents).toHaveLength(1);
    expect(first(agents).name).toBe("agent-echo");
    expect(first(agents).mayOpen).toEqual([{ place: "GitHub", operations: ["use"] }]);
  });

  // [REQ:SEC-AGENTS-001]
  it("merges the operations of several grants for the same login", () => {
    const agents = groupAgents(
      [
        grant({ id: "g1", item_id: "item-1", operations: ["use"] }),
        grant({ id: "g2", item_id: "item-1", operations: ["reveal"] }),
      ],
      [],
      new Map([["item-1", "GitHub"]]),
    );
    expect(first(agents).mayOpen).toEqual([{ place: "GitHub", operations: ["use", "reveal"] }]);
  });

  // [REQ:SEC-AGENTS-001]
  it("leaves a person out of the agents list unless they are asking", () => {
    const agents = groupAgents([grant({ principal_type: "human", principal_id: "owner-a" })], [], new Map());
    expect(agents).toHaveLength(0);
  });

  // [REQ:SEC-AGENTS-001]
  it("counts what an agent is waiting for and shows it first", () => {
    const agents = groupAgents(
      [grant({ principal_id: "agent-echo", item_id: "item-1" })],
      [ask({ requested_by: "agent-nova" })],
      new Map(),
    );
    expect(agents.map((agent) => agent.name)).toEqual(["agent-nova", "agent-echo"]);
    expect(first(agents).waiting).toBe(1);
    expect(first(agents).mayOpen).toHaveLength(0);
  });

  // [REQ:SEC-AGENTS-001]
  it("ignores a settled ask when counting", () => {
    const agents = groupAgents([], [ask({ status: "approved" })], new Map());
    expect(first(agents).waiting).toBe(0);
  });

  // [REQ:SEC-AGENTS-001]
  it("names the distinct places any agent may open for the table", () => {
    const agents = groupAgents(
      [
        grant({ id: "g1", item_id: "item-1" }),
        grant({ id: "g2", principal_id: "agent-nova", item_id: "item-2" }),
      ],
      [],
      new Map([
        ["item-1", "GitHub"],
        ["item-2", "Stripe"],
      ]),
    );
    expect(distinctPlaces(agents)).toEqual(["GitHub", "Stripe"]);
  });

  // [REQ:SEC-AGENTS-001]
  it("writes the rules in words", () => {
    expect(agentRules.length).toBeGreaterThan(0);
    expect(agentRules.join(" ")).toContain("Only you");
  });

  // [REQ:SEC-AGENTS-001]
  it("names an agent from its planet, not its principal", () => {
    const agents = groupAgents(
      [grant({ principal_id: "agent-echo", item_id: "item-1" })],
      [],
      new Map([["item-1", "GitHub"]]),
      [agent()],
    );
    expect(first(agents).name).toBe("Echo");
    expect(first(agents).status).toBe("named");
    expect(first(agents).mayOpen).toEqual([{ place: "GitHub", operations: ["use"] }]);
  });

  // [REQ:SEC-AGENTS-001]
  it("shows a known agent even before it may open anything", () => {
    const agents = groupAgents([], [], new Map(), [
      agent({ principal_id: "agent-nova", name: "Codex", status: "new", tool: "codex", project: "" }),
    ]);
    expect(first(agents).name).toBe("Codex");
    expect(first(agents).status).toBe("new");
    expect(first(agents).mayOpen).toHaveLength(0);
  });

  // [REQ:SEC-AGENTS-001]
  it("puts an agent that needs a name first and keeps a stopped agent last", () => {
    const agents = groupAgents([], [], new Map(), [
      agent({ principal_id: "agent-stop", name: "Old", status: "stopped" }),
      agent({ principal_id: "agent-echo", name: "Echo" }),
      agent({ principal_id: "agent-nova", name: "Nova", status: "new" }),
    ]);
    expect(agents.map((view) => view.name)).toEqual(["Nova", "Echo", "Old"]);
  });

  // [REQ:SEC-AGENTS-001]
  it("says where each agent is, from its tool and project", () => {
    const agents = groupAgents([], [], new Map(), [agent()]);
    expect(whereTheAgentIs(first(agents))).toBe("claude-code · conversation-1");
  });
});
