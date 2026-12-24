import { request } from "./client";

export interface AgentSessionSteering {
  instruction: string;
  replace_goal?: boolean;
  at: string;
  consumed_at?: string;
}

export interface AgentSessionActionOutcome {
  index: number;
  kind: string;
  target?: string;
  status: string;
  message?: string;
  run_id?: string;
  at: string;
}

export interface AgentSessionRuntime {
  planning_mode?: string;
  observation_preference?: string;
  max_iterations?: number;
  max_duration_ms?: number;
  planner_timeout_ms?: number;
  planner_max_output_tokens?: number;
  navigation_memory?: string;
  graph?: { nodes?: unknown[]; output?: string } & Record<string, unknown>;
}

export interface AgentSessionRouteCapture {
  decision_id: string;
  benchmark_id?: string;
  source?: string;
  source_id?: string;
  metric?: number;
  feedback_id?: string;
  reward?: number;
  regret?: number;
  optimal?: boolean;
  model_version?: number;
  error?: string;
}

export interface AgentSessionRunSummary {
  id: string;
  goal: string;
  state: string;
  disposition?: string;
  goal_verified?: boolean;
  action_attempts: number;
  action_completions: number;
  planner_calls: number;
  inference_calls: number;
  duration_ms?: number;
  error?: string;
  started_at: string;
  completed_at?: string;
  route_decision_id?: string;
  runtime?: AgentSessionRuntime;
  route_capture?: AgentSessionRouteCapture;
}

export interface AgentSessionObservationItem {
  modality: string;
  status: string;
  data?: Record<string, unknown>;
  reason?: string;
  next_action?: string;
}

export interface AgentSessionObservation {
  session_id: string;
  observed_at: string;
  modalities: AgentSessionObservationItem[];
}

export interface AgentSessionEvent {
  sequence: number;
  at: string;
  type: string;
  detail?: Record<string, unknown>;
}

export interface AgentSession {
  id: string;
  owner: string;
  device_id: string;
  goal: string;
  context?: Record<string, string>;
  modalities: string[];
  state: string;
  automation: boolean;
  revision: number;
  steering?: AgentSessionSteering[];
  action_history?: AgentSessionActionOutcome[];
  active_run_id?: string;
  runs?: AgentSessionRunSummary[];
  last_observation?: AgentSessionObservation;
  events?: AgentSessionEvent[];
  created_at: string;
  updated_at: string;
}

export const agentSessionKeys = {
  all: ["agent-sessions"] as const,
};

export async function listAgentSessions(signal?: AbortSignal): Promise<AgentSession[]> {
  const response = await request<{ sessions: AgentSession[] }>("/api/v1/agent-sessions", { signal });
  return response.sessions;
}

export async function createAgentSession(input: {
  device_id: string;
  goal: string;
  context?: Record<string, string>;
  modalities?: string[];
}): Promise<AgentSession> {
  const response = await request<{ session: AgentSession }>("/api/v1/agent-sessions", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
  return response.session;
}

export async function observeAgentSession(
  id: string,
  input: {
    modalities?: string[];
    package?: string;
    cdp_endpoint?: string;
    inline_image?: boolean;
  } = {},
): Promise<{ observation: AgentSessionObservation; session: AgentSession }> {
  return request(`/api/v1/agent-sessions/${encodeURIComponent(id)}/observe`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
}

export async function actAgentSession(
  id: string,
  actions: Array<{ kind: string; target?: string; arguments?: Record<string, unknown> }>,
  expectedRevision: number,
): Promise<{ session: AgentSession; outcomes: AgentSessionActionOutcome[] }> {
  return request(`/api/v1/agent-sessions/${encodeURIComponent(id)}/act`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ actions, expected_revision: expectedRevision }),
  });
}

export async function controlAgentSession(
  id: string,
  action: "pause" | "resume" | "cancel" | "take-over" | "release",
): Promise<AgentSession> {
  const response = await request<{ session: AgentSession }>(
    `/api/v1/agent-sessions/${encodeURIComponent(id)}/${action}`,
    { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" },
  );
  return response.session;
}

export async function steerAgentSession(
  id: string,
  instruction: string,
  replaceGoal = false,
): Promise<AgentSession> {
  const response = await request<{ session: AgentSession }>(
    `/api/v1/agent-sessions/${encodeURIComponent(id)}/steer`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ instruction, replace_goal: replaceGoal }),
    },
  );
  return response.session;
}

export async function runAgentSession(
  id: string,
  expectedRevision: number,
  dryRun: boolean,
): Promise<AgentSession> {
  const response = await request<{ session: AgentSession }>(
    `/api/v1/agent-sessions/${encodeURIComponent(id)}/run`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        expected_revision: expectedRevision,
        skill_available: true,
        dry_run: dryRun,
      }),
    },
  );
  return response.session;
}
