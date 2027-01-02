import { request } from "./client";

export type SetupGrants = {
  investigation: boolean;
  draft_tools: boolean;
  network_read: boolean;
  physical_policy: "ask" | "free-while-idle" | "never";
  sign_in_handoff: boolean;
  max_minutes: number;
  max_turns: number;
};

export type SetupRequest = {
  name: string;
  maker: string;
  model?: string;
  transports?: string[];
  goals?: string[];
  notes?: string;
  grants: SetupGrants;
};

export type SetupPhase = { id: string; title: string; status: string };
export type SetupResult = {
  pack_id: string;
  status: "verified" | "needs_person" | "failed";
  capabilities: string[];
  fixtures_replayed: number;
  remaining_unknowns: string[];
  note: string;
};
export type SetupTask = {
  id: string;
  name: string;
  maker: string;
  model?: string;
  status: "running" | "ready" | "needs_person" | "failed" | "cancelled";
  execution_id?: string;
  phases: SetupPhase[];
  result?: SetupResult;
  error?: string;
  created_at: string;
  updated_at: string;
};

export const setupKeys = {
  all: ["device-type-setups"] as const,
  list: ["device-type-setups", "list"] as const,
  task: (id: string) => ["device-type-setups", "task", id] as const,
};

export const listSetupTasks = (signal?: AbortSignal) =>
  request<{ tasks: SetupTask[] }>("/api/v1/device-types/setup", { signal });

export const createSetupTask = (input: SetupRequest) =>
  request<{ task: SetupTask }>("/api/v1/device-types/setup", {
    method: "POST",
    body: JSON.stringify(input),
  });

export const getSetupTask = (id: string, signal?: AbortSignal) =>
  request<{ task: SetupTask }>(`/api/v1/device-types/setup/${encodeURIComponent(id)}`, { signal });

export const cancelSetupTask = (id: string) =>
  request<{ id: string; status: string }>(
    `/api/v1/device-types/setup/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  );
