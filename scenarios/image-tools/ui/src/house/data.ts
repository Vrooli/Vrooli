import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getHostSummary, modelsClient } from "../api/models";
import { jsonRequest } from "../photos/data";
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
  for (const key of ["models", "operation-models", "model-evidence"])
    void client.invalidateQueries({ queryKey: [key] });
}

const ownerKey = ["safety", "settings"];
export function usePolicy() {
  const client = useQueryClient();
  const { notify } = useWorkspace();
  const policy = useQuery({
    queryKey: ownerKey,
    queryFn: () => jsonRequest<OwnerSettings>("/safety/settings"),
    retry: false,
  });
  const update = useMutation({
    mutationFn: (patch: Partial<OwnerSettings>) =>
      jsonRequest<OwnerSettings>("/safety/settings", "PUT", { ...policy.data, ...patch }),
    onSuccess: (value) => {
      client.setQueryData(ownerKey, value);
      refreshModels(client);
    },
    onError: (error) => notify(error.message),
  });
  return { ...policy, update };
}

export function useModels() {
  return useQuery({
    queryKey: ["models"],
    queryFn: async () => (await modelsClient.listModels({})).models,
    staleTime: 10_000,
    refetchInterval: 30_000,
    retry: false,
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
