import { buildApiUrl } from "@vrooli/api-base";

import { decodeApiError, REST_API_BASE } from "./client";
import { isBoolean, isNumber, isRecord, isString } from "./json";

export type ProviderStatus = { name: string; state: string; reason: string };
export type HealthFinding = { code: string; severity: string; count: number; message: string; action: string };
export type DiagnosticsReport = {
  workspaceId: string;
  generatedAt: string;
  schemaVersion: number;
  databaseOk: boolean;
  providers: ProviderStatus[];
  imageGeneration?: { capability: "available" | "unavailable" | "unknown"; reason: string; permission: "off" | "local_only"; dispatchAllowed: boolean; quoteAvailable: boolean };
  findings: HealthFinding[];
};

function isProviderStatus(value: unknown): value is ProviderStatus {
  return isRecord(value) && isString(value.name) && isString(value.state) && isString(value.reason);
}

function isHealthFinding(value: unknown): value is HealthFinding {
  return isRecord(value) && isString(value.code) && isString(value.severity) && isNumber(value.count) &&
    isString(value.message) && isString(value.action);
}

function isDiagnosticsReport(value: unknown): value is DiagnosticsReport {
  if (!isRecord(value) || !isString(value.workspaceId) || !isString(value.generatedAt) || !isNumber(value.schemaVersion) ||
    !isBoolean(value.databaseOk) || !Array.isArray(value.providers) || !value.providers.every(isProviderStatus) ||
    !Array.isArray(value.findings) || !value.findings.every(isHealthFinding)) return false;
  if (value.imageGeneration === undefined) return true;
  if (!isRecord(value.imageGeneration)) return false;
  const imageGeneration = value.imageGeneration;
  return (imageGeneration.capability === "available" || imageGeneration.capability === "unavailable" || imageGeneration.capability === "unknown") &&
    isString(imageGeneration.reason) && (imageGeneration.permission === "off" || imageGeneration.permission === "local_only") &&
    isBoolean(imageGeneration.dispatchAllowed) && isBoolean(imageGeneration.quoteAvailable);
}

export async function fetchDiagnostics(workspaceId: string): Promise<DiagnosticsReport> {
  const query = encodeURIComponent(workspaceId);
  const res = await fetch(buildApiUrl(`/diagnostics?workspace_id=${query}`, { baseUrl: REST_API_BASE }), { method: "GET", cache: "no-store" });
  if (!res.ok) throw await decodeApiError(res);
  const payload: unknown = await res.json();
  if (!isDiagnosticsReport(payload)) throw new Error("The API returned an invalid diagnostics report.");
  return payload;
}
