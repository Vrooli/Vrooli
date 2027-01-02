import { request, requestRaw } from "./client";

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
  inference_profile?: string;
  max_iterations?: number;
  max_duration_ms?: number;
  planner_timeout_ms?: number;
  planner_max_output_tokens?: number;
  navigation_memory?: string;
  graph?: { nodes?: unknown[]; output?: string } & Record<string, unknown>;
}

export interface AgentSessionRuntimeConfig {
  variant?: string;
  observation_preference?: string;
  planning_mode?: string;
  inference_profile?: string;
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

export interface DeviceSkillParameter {
  name: string;
  description?: string;
  type: "string" | "integer" | "boolean";
  required?: boolean;
  default?: string | number | boolean;
  minimum?: number;
  maximum?: number;
  enum?: string[];
}

export interface DeviceSkillStep {
  kind: string;
  target?: string;
  arguments?: Record<string, unknown>;
  repeat?: number | string;
}

export interface DeviceSkill {
  id: string;
  name: string;
  description: string;
  category?: string;
  tags?: string[];
  parameters?: DeviceSkillParameter[];
  steps: DeviceSkillStep[];
}

export interface AgentSessionSkill extends DeviceSkill {
  applicable: boolean;
  gaps?: string[];
}

export interface AgentSessionSkills {
  session_id: string;
  revision: number;
  device_id: string;
  transport?: string;
  catalog_version: number;
  skills: AgentSessionSkill[];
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

export interface AgentSessionObservationEvent {
  modality: string;
  kind: string;
  device_id: string;
  transport?: string;
  observed_at: string;
  data?: unknown;
  reason?: string;
  next_action?: string;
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
  runtime?: AgentSessionRuntimeConfig;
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
  skills: (id: string) => ["agent-session-skills", id] as const,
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

export async function switchAgentSessionRuntime(
  id: string,
  input: {
    variant: string;
    observation_preference?: string;
    planning_mode?: string;
    inference_profile?: string;
    expected_revision: number;
  },
): Promise<AgentSession> {
  const response = await request<{ session: AgentSession }>(
    `/api/v1/agent-sessions/${encodeURIComponent(id)}/runtime`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    },
  );
  return response.session;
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

export interface AgentSessionFollowInput {
  modalities?: string[];
  package?: string;
  cdp_endpoint?: string;
  interval_ms?: number;
}

/** Stream the session's selected observation modalities over SSE. Selection
 * changes from observe/configure arrive on the same connection as `selection`
 * and `gap` events. The caller cancels the supplied signal to stop. */
export async function followAgentSession(
  id: string,
  input: AgentSessionFollowInput,
  options: {
    signal: AbortSignal;
    onOpen?: () => void;
    onEvent: (event: AgentSessionObservationEvent) => void;
  },
): Promise<void> {
  const query = new URLSearchParams();
  for (const modality of input.modalities ?? []) {
    const trimmed = modality.trim();
    if (trimmed) query.append("modality", trimmed);
  }
  if (input.package?.trim()) query.set("package", input.package.trim());
  if (input.cdp_endpoint?.trim()) query.set("cdp", input.cdp_endpoint.trim());
  if (input.interval_ms) query.set("interval_ms", String(input.interval_ms));
  const suffix = query.toString();
  const response = await requestRaw(
    `/api/v1/agent-sessions/${encodeURIComponent(id)}/follow${suffix ? `?${suffix}` : ""}`,
    { signal: options.signal, headers: { Accept: "text/event-stream" } },
  );
  if (!response.body) {
    throw new Error("agent session observation stream is unavailable");
  }
  options.onOpen?.();
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let boundary = buffer.indexOf("\n\n");
      while (boundary !== -1) {
        const frame = buffer.slice(0, boundary);
        buffer = buffer.slice(boundary + 2);
        for (const line of frame.split("\n")) {
          if (!line.startsWith("data:")) continue;
          const raw = line.slice("data:".length).trim();
          if (!raw) continue;
          try {
            const parsed = JSON.parse(raw) as Partial<AgentSessionObservationEvent>;
            if (
              typeof parsed.modality === "string" &&
              typeof parsed.kind === "string" &&
              typeof parsed.device_id === "string" &&
              typeof parsed.observed_at === "string"
            ) {
              options.onEvent(parsed as AgentSessionObservationEvent);
            }
          } catch {
            // Ignore malformed frames; the stream stays open for the next event.
          }
        }
        boundary = buffer.indexOf("\n\n");
      }
    }
  } finally {
    reader.releaseLock();
  }
}

export async function listAgentSessionSkills(
  id: string,
  signal?: AbortSignal,
): Promise<AgentSessionSkills> {
  return request(`/api/v1/agent-sessions/${encodeURIComponent(id)}/skills`, { signal });
}

export async function runAgentSessionSkill(
  id: string,
  input: {
    skill: string;
    arguments?: Record<string, unknown>;
    expected_revision: number;
  },
): Promise<{ session: AgentSession; outcomes: AgentSessionActionOutcome[] }> {
  return request(`/api/v1/agent-sessions/${encodeURIComponent(id)}/skill`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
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
