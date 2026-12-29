import { conversationsClient } from "../../api/notifications";
import { listViewRequest, readListView } from "./askListView";
import { parseStateFilter } from "./askState";

/** An absent scope opens History. An invalid scope must never open all decisions. */
export function historyRun(params: URLSearchParams) {
  const runs = params.getAll("run");
  if (!runs.length) return undefined;
  const id = runs[0] ?? "";
  if (runs.length !== 1 || id === "00000000-0000-0000-0000-000000000000") return null;
  return /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(id) ? id : null;
}

export async function readDecisionPage(params: URLSearchParams, queue: boolean, limit: number, cursor: string, signal: AbortSignal, query = (params.get("q") ?? "").trim()) {
  const run = queue ? undefined : historyRun(params);
  if (run === null) throw new Error("Invalid run scope");
  const page = await conversationsClient.listAsks({
    limit, cursor, query,
    stateFilter: queue ? "awaiting" : parseStateFilter(params.get("state")),
    ...listViewRequest(readListView(params, queue), queue),
    ...(run && { agentManagerRunId: run }),
  }, { signal });
  // Older servers may ignore an unknown request field. Reject the entire page,
  // including its facets and cursor, before either view can cache it.
  if (run && page.asks.some((ask) => ask.source !== "agent-manager" ||
    ask.sourceEventType !== "agent_manager.run.decision_requested.v1" || ask.correlation?.run_id !== run)) {
    throw new Error("Decision page outside the requested run");
  }
  return page;
}
