import { buildScenarioApiUrl } from "./client";

export interface ResourcePort { name: string; protocol: string; host: number; container: number }
export interface ResourceHealthCheck {
  type: string; kind?: string; targetDeclared: boolean; commandDeclared: boolean;
  expectedStatusCount: number; intervalSeconds?: number; timeoutSeconds?: number;
}
export interface ResourceManifestAnatomy {
  resourceId: string; manifestName: string; identityConsistent: boolean;
  displayName?: string; description?: string; driver: string; ports: ResourcePort[];
  healthChecks: ResourceHealthCheck[]; dependencies: string[];
  runtime: {
    imageDeclared: boolean; containerNameDeclared: boolean; commandDeclared: boolean;
    workingDirDeclared: boolean; volumeCount: number; memoryLimitDeclared: boolean;
  };
  registered: boolean; enabled: boolean; required: boolean; configDescription?: string;
  sourcePath: string; fingerprint: string;
}
export interface ResourceInventoryResult {
  id: string; title: string; score: number; snippet: string; path: string;
  resource: ResourceManifestAnatomy; evidenceBasis: string; runtimeStatusKnown: boolean;
  runtimeStatus?: { state: string; installed: boolean; running: boolean; healthKnown: boolean; healthy?: boolean; evidenceBasis: string; checkedAt: string };
}
export interface ResourceInventoryResponse {
  query: string; results: ResourceInventoryResult[];
  scan: { basis: string; resourcesScanned: number; resourcesFailed: number; complete: boolean; runtimeStatusKnown: boolean };
  degradations: { resource?: string; code: string; reason: string }[];
}

export async function searchResourceInventory(query: string, limit = 10, includeRuntimeStatus = false): Promise<ResourceInventoryResponse> {
  const response = await fetch(buildScenarioApiUrl("/resources/inventory/search"), {
    method: "POST", headers: { "Content-Type": "application/json" }, cache: "no-store",
    body: JSON.stringify({ query, limit: Math.min(Math.max(limit, 1), 25), includeRuntimeStatus }),
  });
  if (!response.ok) throw new Error(`Resource inventory request failed (${response.status})`);
  return await response.json() as ResourceInventoryResponse;
}
