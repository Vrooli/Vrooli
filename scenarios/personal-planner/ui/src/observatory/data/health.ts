import { useQuery } from "@tanstack/react-query";
import { fetchHealth } from "../../api/health";

/** The API's health and its dependencies (Settings → About). */

export const healthKey = ["health"] as const;

export type Dependency = { name: string; connected: boolean; latencyMs: number; error: string };
export type ServiceHealth = { status: string; version: string; ready: boolean; dependencies: Dependency[] };

export function useServiceHealth() {
  return useQuery({
    queryKey: healthKey,
    queryFn: fetchHealth,
    refetchInterval: 60_000,
    select: (h): ServiceHealth => ({
      status: h.status, version: h.version, ready: h.readiness,
      dependencies: Object.entries(h.dependencies).map(([name, d]) => ({ name, connected: d.connected, latencyMs: d.latencyMs, error: d.error })),
    }),
  });
}
