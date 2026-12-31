import type { AccessRequest, Agent, Grant } from "../../lib/passwordManagerApi";

// The design's Agents page answers "who may open what" from real data: every
// agent the owner has met, the logins it may open, and what it is waiting for.

export type AgentPlace = { place: string; operations: string[] };

export type AgentView = {
  id: string;
  name: string;
  status: "new" | "named" | "stopped";
  tool: string;
  project: string;
  mayOpen: AgentPlace[];
  waiting: number;
  lastSeen: string;
};

// The API is authoritative at use time. Suppress expired, spent and
// orphaned permissions between refreshes, including delegated ones.
export function activeGrants(grants: Grant[], now = Date.now()) {
  const byID = new Map(grants.map((g) => [g.id, g]));
  return grants.filter((grant) => {
    const seen = new Set<string>();
    let current: Grant | undefined = grant;
    while (current) {
      if (
        seen.has(current.id) ||
        current.status !== "active" ||
        (current.one_use && current.use_count) ||
        Date.parse(current.expires_at) <= now
      )
        return false;
      if (!current.parent_grant_id) return true;
      seen.add(current.id);
      current = byID.get(current.parent_grant_id);
    }
    return false;
  });
}

// groupAgents turns the planets, active grants and asks into one view per
// agent. An agent is a planet: a worker keyed by its tool and project, so runs
// of the same tool and project are one row. The planet list is the source of
// names; without it a principal reads as itself.
export function groupAgents(
  grants: Grant[],
  requests: AccessRequest[],
  names: Map<string, string>,
  planets: Agent[] = [],
): AgentView[] {
  const byAgent = new Map<string, AgentView>();
  const ensure = (id: string): AgentView => {
    let view = byAgent.get(id);
    if (!view) {
      const planet = planets.find((candidate) => candidate.principal_id === id);
      view = {
        id,
        name: planet ? planet.name : id,
        status: planet ? planet.status : "named",
        tool: planet ? planet.tool : "",
        project: planet ? planet.project || "" : "",
        mayOpen: [],
        waiting: 0,
        lastSeen: "",
      };
      byAgent.set(id, view);
    }
    return view;
  };
  // Seed from the planets so a known agent shows even between jobs.
  for (const planet of planets) {
    ensure(planet.principal_id);
  }
  for (const grant of activeGrants(grants)) {
    if (grant.principal_type !== "agent") {
      continue;
    }
    const view = ensure(grant.principal_id);
    const place = grant.item_id ? names.get(grant.item_id) || "a login" : "anything you allow";
    const existing = view.mayOpen.find((entry) => entry.place === place);
    if (existing) {
      existing.operations = Array.from(new Set([...existing.operations, ...grant.operations]));
    } else {
      view.mayOpen.push({ place, operations: [...grant.operations] });
    }
  }
  for (const request of requests) {
    if (!request.requested_by) {
      continue;
    }
    const view = ensure(request.requested_by);
    if (request.status === "pending") {
      view.waiting += 1;
    }
    if (request.created_at > view.lastSeen) {
      view.lastSeen = request.created_at;
    }
  }
  return Array.from(byAgent.values()).sort((left, right) => {
    if (right.waiting !== left.waiting) return right.waiting - left.waiting;
    if ((left.status === "new") !== (right.status === "new")) return left.status === "new" ? -1 : 1;
    if ((left.status === "stopped") !== (right.status === "stopped"))
      return left.status === "stopped" ? 1 : -1;
    return left.name.localeCompare(right.name);
  });
}

// The distinct places any agent may open, for the table's columns.
export function distinctPlaces(agents: AgentView[]): string[] {
  return Array.from(new Set(agents.flatMap((agent) => agent.mayOpen.map((entry) => entry.place)))).sort();
}

// whereTheAgentIs names the tool and project a planet was made from.
export function whereTheAgentIs(agent: AgentView): string {
  if (!agent.tool && !agent.project) return "";
  if (agent.project) return `${agent.tool} · ${agent.project}`;
  return agent.tool;
}

// The rules, in plain words, as the design's Rules view.
export const agentRules: string[] = [
  "In strict mode, a new login is agent-permissive: an agent may use it unless you protect it by choosing Only you. An agent asking for a protected login is told no such login exists.",
  "An agent is a planet: the same tool on the same project is the same agent every day, so what you allow lasts beyond one run.",
  "A login that can act for you — one that can send, publish, delete or buy, or is a main email, bank or card — is restricted in strict mode.",
  "A yes applies to the places and time you chose.",
  "Send everyone out ends existing permissions and sessions. Switch off Open to stop new visits.",
];
