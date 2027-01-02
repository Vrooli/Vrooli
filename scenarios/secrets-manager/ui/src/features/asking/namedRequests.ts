import { listAgents, listAccessRequests } from "../../lib/passwordManagerApi";

// Names are only for display. Decisions still use the request ID and digest.
export async function namedRequests() {
  const [result, directory] = await Promise.all([
    listAccessRequests(),
    listAgents().catch(() => ({ agents: [] })),
  ]);
  const names = new Map<string, string>();
  const seen = new Set<string>();
  const duplicate = new Set<string>();
  for (const agent of directory.agents || []) {
    if (seen.has(agent.name)) duplicate.add(agent.name);
    seen.add(agent.name);
    names.set(agent.principal_id, agent.name);
  }
  return {
    requests: (result.requests || []).map((request) => {
      const name = names.get(request.requested_by);
      const displayName = name && duplicate.has(name) ? name + " · " + request.requested_by : name;
      return { ...request, displayName };
    }),
  };
}
