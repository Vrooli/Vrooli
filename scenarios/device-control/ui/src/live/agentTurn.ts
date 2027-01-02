import { temporaryAndroid, type Surface } from "../api/surfaces";

export type AgentTurn = { driver: "agent" | "human"; runID: string; controlID: string };
export type TurnRequest = NonNullable<Surface["pending_agent"]>;

// Snapshot both identities when the operator opens a confirmation. A run can
// yield control and take a new turn while the same dialog remains open.
export function agentTurn(surface: Surface): AgentTurn | undefined {
  const { driver, control_id, capabilities } = surface;
  if (!control_id || surface.availability !== "ready") return;
  if (driver === "agent" && surface.agent_run_id && capabilities.includes("take-control"))
    return { driver, runID: surface.agent_run_id, controlID: control_id };
  if (driver === "human" && surface.return_to_run_id && capabilities.includes("return"))
    return { driver, runID: surface.return_to_run_id, controlID: control_id };
}

export function matchesTurn(surface: Surface, reviewed: AgentTurn) {
  const current = agentTurn(surface);
  return (
    current?.driver === reviewed.driver &&
    current.controlID === reviewed.controlID &&
    current.runID === reviewed.runID
  );
}

export function matchesRequest(surface: Surface, reviewed: TurnRequest) {
  const current = surface.pending_agent;
  return (
    (temporaryAndroid(surface) || (surface.kind === "desktop" && surface.capabilities.includes("request-turn"))) &&
    !!current &&
    current.request_id === reviewed.request_id &&
    current.run_id === reviewed.run_id &&
    Date.parse(current.expires_at) > Date.now() &&
    Date.parse(reviewed.expires_at) > Date.now()
  );
}
