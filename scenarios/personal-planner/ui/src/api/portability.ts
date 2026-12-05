import { API_BASE, decodeApiError, plannerFetch } from "./client";
import { invalidResponse, isCount, isDigest, isRecord, isTimestamp, readPrivateResponse } from "./privateResponse";

const root = `${API_BASE}/api/v1/portability`;
const nativeExports = `${root}/exports/native`;
const nativeImports = `${root}/imports/native`;

export type ExportJob = {
  id: string;
  state: "queued" | "running" | "ready" | "failed" | "canceled";
  records: number;
  bytes: number;
  failure?: string;
  expires_at: string;
};

async function jobRequest<T>(url: string, accepts: (value: unknown) => value is T, init?: RequestInit): Promise<T> {
  return readPrivateResponse(await plannerFetch(url, init), accepts);
}

async function latestJob<T>(url: string, isJob: (value: unknown) => value is T, signal?: AbortSignal): Promise<T | null> {
  const result = await jobRequest(url, (value): value is { job: T | null } =>
    isRecord(value) && (value.job === null || isJob(value.job)), { signal });
  return result.job;
}

function hasJobFields(value: unknown): value is Record<string, unknown> & Omit<ExportJob, "state"> {
  return isRecord(value) && typeof value.id === "string" && /^[A-Za-z0-9_-]+$/.test(value.id) &&
    isCount(value.records) && isCount(value.bytes) && isTimestamp(value.expires_at) &&
    (value.failure === undefined || typeof value.failure === "string");
}

function isExportJob(value: unknown): value is ExportJob {
  return hasJobFields(value) &&
    (value.state === "queued" || value.state === "running" || value.state === "ready" || value.state === "failed" || value.state === "canceled");
}

export async function getLatestNativeExport(signal?: AbortSignal): Promise<ExportJob | null> {
  return latestJob(nativeExports, isExportJob, signal);
}

export function prepareNativeExport(key: string): Promise<ExportJob> {
  return jobRequest(nativeExports, isExportJob, { method: "POST", headers: { "X-Planner-Export-Key": key } });
}

function nativeExportJobURL(id: string): string {
  return `${nativeExports}/${encodeURIComponent(id)}`;
}

export function discardNativeExport(id: string): Promise<ExportJob> {
  return jobRequest(nativeExportJobURL(id), (value): value is ExportJob =>
    isExportJob(value) && value.id === id && (value.state === "canceled" || value.state === "failed"), { method: "DELETE" });
}

export function nativeExportDownloadURL(id: string): string {
  return `${nativeExportJobURL(id)}/download`;
}

export type BackupPreview = {
  version: number;
  exported_at: string;
  timezone: string;
  digest: string;
  counts: Record<string, number>;
  focus_needs_review: number;
  can_restore: boolean;
  already_restored: boolean;
};

export type RestoreJob = {
  id: string;
  state: "queued" | "validating" | "previewed" | "apply_queued" | "applying" | "restored" | "canceled" | "failed";
  records: number;
  bytes: number;
  failure?: string;
  preview?: BackupPreview;
  expires_at: string;
};

function isBackupPreview(value: unknown): value is BackupPreview {
  return isRecord(value) && value.version === 1 && isTimestamp(value.exported_at) &&
    typeof value.timezone === "string" && isDigest(value.digest) && isRecord(value.counts) &&
    Object.values(value.counts).every(isCount) && isCount(value.focus_needs_review) &&
    typeof value.can_restore === "boolean" && typeof value.already_restored === "boolean";
}

function isRestoreJob(value: unknown): value is RestoreJob {
  return hasJobFields(value) &&
    (value.state === "queued" || value.state === "validating" || value.state === "previewed" || value.state === "apply_queued" ||
      value.state === "applying" || value.state === "restored" || value.state === "canceled" || value.state === "failed") &&
    (value.state === "previewed" || value.preview !== undefined ? isBackupPreview(value.preview) : true);
}

export async function getLatestNativeRestore(signal?: AbortSignal): Promise<RestoreJob | null> {
  return latestJob(nativeImports, isRestoreJob, signal);
}

export function prepareNativeRestore(file: File, key: string, signal: AbortSignal): Promise<RestoreJob> {
  return jobRequest(nativeImports, isRestoreJob, {
    method: "POST", body: file, signal, headers: { "Content-Type": "application/json", "X-Planner-Import-Key": key },
  });
}

export function applyNativeRestore(id: string, digest: string): Promise<RestoreJob> {
  return jobRequest(`${nativeImports}/${encodeURIComponent(id)}/apply`, (value): value is RestoreJob =>
    isRestoreJob(value) && value.id === id && value.preview?.digest === digest &&
    (value.state === "apply_queued" || value.state === "applying" || value.state === "restored"),
    { method: "POST", headers: { "X-Planner-Backup-Digest": digest } });
}

export function discardNativeRestore(id: string): Promise<RestoreJob> {
  return jobRequest(`${nativeImports}/${encodeURIComponent(id)}`,
    (value): value is RestoreJob => isRestoreJob(value) && value.id === id && value.state === "canceled", { method: "DELETE" });
}

export async function inspectBackup(file: File, digest?: string): Promise<BackupPreview> {
  const headers = new Headers({ "Content-Type": "application/json" });
  if (digest) headers.set("X-Planner-Backup-Digest", digest);
  const response = await plannerFetch(`${root}/restore${digest ? "" : "/preview"}`, {
    method: "POST", body: file, headers,
  });
  const result = await readPrivateResponse(response, isBackupPreview);
  if (digest && (result.digest !== digest || result.can_restore)) throw invalidResponse();
  return result;
}

export type CalendarOptions = {
  from: string;
  through: string;
  includeTitles: boolean;
  includeSessions: boolean;
};

const mediaTypes = { "workspace.json": "application/json", "actuals.csv": "text/csv", "calendar.ics": "text/calendar" } as const;

export async function downloadWorkspaceFile(
  format: "workspace.json" | "actuals.csv" | "calendar.ics",
  selection?: CalendarOptions,
): Promise<void> {
  const query = selection ? `?${new URLSearchParams({
    from: selection.from,
    through: selection.through,
    include_titles: String(selection.includeTitles),
    include_sessions: String(selection.includeSessions),
  })}` : "";
  const response = await plannerFetch(`${root}/${format}${query}`);
  if (!response.ok) throw await decodeApiError(response);
  const type = response.headers.get("Content-Type")?.split(";", 1)[0]?.trim().toLowerCase();
  if (type !== mediaTypes[format]) throw invalidResponse();
  const file = await response.blob();
  if (file.size === 0) throw invalidResponse();
  const objectURL = URL.createObjectURL(file);
  const link = document.createElement("a");
  link.href = objectURL;
  link.download = `personal-planner-${format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectURL), 1000);
}
