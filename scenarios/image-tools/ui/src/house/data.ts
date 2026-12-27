import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getHostSummary, listOperationModels, modelsClient } from "../api/models";
import { jsonRequest } from "../photos/data";
import { ApiError, decodeApiError, makeApiError, restApiUrl } from "../api/client";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";

export interface AppProfile {
  adult: boolean;
  sell: boolean;
  public: boolean;
  host: boolean;
}
export interface OwnerSettings {
  adult: boolean;
  away: "yes" | "no" | "ask";
  sell: boolean;
  monthly_usd: number;
  apps: Record<string, AppProfile>;
}

// A policy, rating or installation change also changes Studio's next choice.
export function refreshModels(client: QueryClient) {
  for (const key of ["models", "operation-models", "model-evidence", "backends", "compatible", "studio-adapters", "space"])
    void client.invalidateQueries({ queryKey: [key] });
}

const ownerKey = ["safety", "settings"];

// Keep the version and the settings in one cache entry. A phone editing
// yesterday's profile must not overwrite a newer spending or sharing limit.
interface Snapshot { settings: OwnerSettings; version: string | null }
async function policyRequest(write?: Snapshot, signal?: AbortSignal): Promise<Snapshot> {
  const headers = new Headers();
  if (write) {
    headers.set("Content-Type", "application/json");
    if (write.version) headers.set("If-Match", write.version);
  }
  const response = await fetch(restApiUrl("/safety/settings"), {
    method: write ? "PUT" : "GET",
    headers, body: write ? JSON.stringify(write.settings) : undefined, cache: "no-store", signal,
  });
  if (!response.ok) throw await decodeApiError(response);
  const settings = await response.json() as (Omit<OwnerSettings, "apps"> & { apps?: OwnerSettings["apps"] | null }) | null;
  if (!settings || !["ask", "yes", "no"].includes(settings.away) ||
      typeof settings.adult !== "boolean" || typeof settings.sell !== "boolean" ||
      !Number.isFinite(settings.monthly_usd) || settings.monthly_usd < 0 ||
      !settings.apps || typeof settings.apps !== "object" || Array.isArray(settings.apps)) {
    throw makeApiError("invalid_response", "Incomplete reply", response.status);
  }
  return { settings: { ...settings, apps: settings.apps }, version: response.headers.get("ETag") };
}

export function usePolicy() {
  const client = useQueryClient();
  const { notify } = useWorkspace();
  const w = useWords();
  const policy = useQuery({
    queryKey: ownerKey,
    queryFn: ({ signal }) => policyRequest(undefined, signal),
    retry: false,
  });
  const update = useMutation({
    mutationFn: async (patch: Partial<OwnerSettings>) => {
      if (!policy.data) throw makeApiError("invalid_response", "Incomplete reply", 200);
      await client.cancelQueries({ queryKey: ownerKey });
      const { settings, version } = policy.data;
      return policyRequest({ version, settings: { ...settings, ...patch } });
    },
    onSuccess: value => {
      client.setQueryData(ownerKey, value);
      refreshModels(client);
    },
    onError: async error => {
      if (error instanceof ApiError && error.status === 412) {
        await client.invalidateQueries({ queryKey: ownerKey });
        refreshModels(client);
      }
      notify(w(explainError(error).message));
    },
  });
  return { ...policy, data: policy.data?.settings, update };
}

export function useModels(enabled = true) {
  return useQuery({
    enabled,
    queryKey: ["models"],
    queryFn: async () => (await modelsClient.listModels({})).models,
    staleTime: 10_000,
    refetchInterval: 30_000,
    retry: false,
  });
}

export function useOperation(operation: string, enabled = true) {
  return useQuery({
    queryKey: ["operation-models", operation],
    queryFn: () => listOperationModels(operation),
    enabled: !!operation && enabled,
    retry: false,
    staleTime: 15_000,
  });
}

export function useHost() {
  return useQuery({
    queryKey: ["machine"],
    queryFn: async () => (await getHostSummary()).host ?? null,
    refetchInterval: 20_000,
    retry: false,
  });
}

export function useStorage(enabled = true) {
  return useQuery({
    enabled,
    queryKey: ["models", "storage"],
    queryFn: async () => (await modelsClient.getModelStorage({})).report ?? null,
    staleTime: 15_000,
    refetchInterval: 30_000,
    retry: false,
  });
}

export interface Space {
  disk: { disk_total_bytes: number; free_bytes: number; floor_bytes: number; headroom_bytes: number };
}
export function useSpace() {
  return useQuery({
    queryKey: ["space"],
    queryFn: () => jsonRequest<Space>("/models/containment"),
    refetchInterval: 30_000,
    retry: false,
  });
}

export function bytes(value: number) {
  const unit = value >= 1e9 ? 1e9 : value >= 1e6 ? 1e6 : value >= 1e3 ? 1e3 : 1;
  const suffix = unit === 1e9 ? "GB" : unit === 1e6 ? "MB" : unit === 1e3 ? "kB" : "B";
  return (value / unit).toLocaleString(undefined, { maximumFractionDigits: 1 }) + " " + suffix;
}
