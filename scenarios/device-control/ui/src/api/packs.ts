import { request } from "./client";

export type PackCapability = {
  id: string;
  name?: string;
  description?: string;
  kind: string;
  modality: string;
  safety?: string;
  physical?: boolean;
  actions?: Array<{ name: string; tool: string; args?: Record<string, unknown>; safety?: string }>;
};

export type PackTool = { id: string; description?: string; command: string[]; output?: string };

export type Pack = {
  schema: string;
  id: string;
  title: string;
  description?: string;
  device_class?: string;
  transports?: string[];
  version: string;
  physical_policy?: string;
  capabilities: PackCapability[];
  tools: PackTool[];
  provenance?: { agent_run?: string; sources?: string[]; notes?: string };
};

export type PackEntry = {
  id: string;
  title?: string;
  description?: string;
  version?: string;
  device_class?: string;
  transports?: string[];
  physical_policy?: string;
  capabilities?: string[];
  tools?: string[];
  active: boolean;
  enabled_capabilities?: string[];
  valid: boolean;
  error?: string;
};

export type PackActivation = {
  active: boolean;
  capabilities?: string[];
  activated_at?: string;
  updated_at?: string;
};

export type VerifyCheck = { name: string; ok: boolean; skipped?: boolean; detail?: string };
export type VerifyReport = {
  pack_id: string;
  ok: boolean;
  checks: VerifyCheck[];
  fixtures_replayed?: number;
  verified_at: string;
  recorded?: string;
};

export const packKeys = {
  all: ["packs"] as const,
  list: ["packs", "list"] as const,
  detail: (id: string) => ["packs", "detail", id] as const,
};

export const listPacks = (signal?: AbortSignal) =>
  request<{ packs: PackEntry[]; root?: string }>("/api/v1/packs", { signal });

export const getPack = (id: string, signal?: AbortSignal) =>
  request<{ pack: Pack; activation: PackActivation }>(
    `/api/v1/packs/${encodeURIComponent(id)}`,
    { signal },
  );

export const verifyPack = (id: string, replayFixtures = false, record = false) =>
  request<VerifyReport>(`/api/v1/packs/${encodeURIComponent(id)}/verify`, {
    method: "POST",
    body: JSON.stringify({ replay_fixtures: replayFixtures, record }),
  });

export const activatePack = (id: string, capabilities?: string[]) =>
  request<{ pack: PackEntry }>(`/api/v1/packs/${encodeURIComponent(id)}/activate`, {
    method: "POST",
    body: JSON.stringify({ capabilities: capabilities ?? [] }),
  });

export const deactivatePack = (id: string) =>
  request<{ id: string; active: boolean }>(`/api/v1/packs/${encodeURIComponent(id)}/deactivate`, {
    method: "POST",
    body: "{}",
  });

export const invokePackAction = (
  id: string,
  capability: string,
  action: string,
  args: Record<string, unknown> = {},
  allowPhysical = false,
) =>
  request<{
    result: {
      tool_id: string;
      exit_code: number;
      stdout?: string;
      stderr?: string;
      duration_ms: number;
      output?: unknown;
    };
  }>(
    `/api/v1/packs/${encodeURIComponent(id)}/capabilities/${encodeURIComponent(capability)}/actions/${encodeURIComponent(action)}`,
    { method: "POST", body: JSON.stringify({ arguments: args, allow_physical: allowPhysical }) },
  );
