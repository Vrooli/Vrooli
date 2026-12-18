import { API_BASE, plannerFetch } from "./client";
import { invalidResponse, isCount, isDigest, isRecord, isTimestamp, readPrivateResponse } from "./privateResponse";

export const agentWorkSource = "agent-work";
export const agentManagerSource = "agent-manager";
export const nutritionPlannerSource = "nutrition-planner";
export const contentDeskSource = "content-desk";

const root = `${API_BASE}/api/v1/source-intake`;

export type SourceCapability = {
  id: string;
  displayName: string;
  supportedKinds: string[];
  version: number;
  validation: string;
  live: boolean;
  allowedActions: string[];
};

export type SourceIntent = {
  schemaVersion: number;
  source: {
    appId: string;
    objectType: string;
    objectId: string;
    occurrenceKey?: string;
    sourceRevision: string;
    sequence: number;
    sourceItemRevision?: number;
  };
  removed?: boolean;
  outcome?: "completed";
  title?: string;
  kind?: string;
  attention?: string;
  effort?: {
    basis: string;
    originalEstimateMinutes?: number;
    remaining: { centralMinutes: number | null; lowMinutes?: number; highMinutes?: number };
  };
  timing?: {
    zone?: string;
    preferredLocalDate?: string;
    wantedByDate?: string;
    eligibleWindows?: { start: string; end: string }[];
  };
  constraints?: {
    version: string;
    validatedAt: string;
    validUntil: string;
    allowedActions?: string[] | null;
  };
  ownerRoute?: string;
  observedAt?: string;
  completionMeaning?: string;
  ownerStatus?: string;
  plannerEstimateMinutes?: number;
};

export type SourceIntentEntry = {
  id: string;
  intent: SourceIntent;
  workItemId: string;
  allocationId?: string;
  allocationRevision?: number;
  reservation?: SourcePlacement & { durationMinutes: number; sourceRevision: string; constraintVersion: string; timezone?: string };
  state: "pending" | "ready" | "stale" | "scheduled" | "needs_review" | "withdrawn" | "marker";
  appliedSequence?: number;
};

export type SourcePlacement = { localDate: string; startMinutes: number };
export type SourcePreview = SourcePlacement & { durationMinutes: number; digest: string };

export type ContentDeskWorkIntent = {
  id: string;
  revision: number;
  source_revision_id: string;
  semantic_type: string;
  status: string;
  wanted_by_date?: string;
  time_zone: string;
  observed_at: string;
  owner_route: string;
  completion_meaning: string;
};


function isTextList(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((entry) => typeof entry === "string");
}

function isCapability(value: unknown): value is SourceCapability {
  return isRecord(value) && typeof value.id === "string" && typeof value.displayName === "string" &&
    isCount(value.version) && typeof value.validation === "string" && typeof value.live === "boolean" &&
    isTextList(value.supportedKinds) && isTextList(value.allowedActions);
}

function isWindow(value: unknown): boolean {
  return isRecord(value) && isTimestamp(value.start) && isTimestamp(value.end);
}

function isTiming(value: unknown, plannerTimezone: boolean): boolean {
  if (!isRecord(value) ||
    (value.preferredLocalDate !== undefined && !isLocalDate(value.preferredLocalDate)) ||
    (value.wantedByDate !== undefined && !isLocalDate(value.wantedByDate)) ||
    (value.eligibleWindows !== undefined && (!Array.isArray(value.eligibleWindows) || !value.eligibleWindows.every(isWindow)))) return false;
  if (value.zone === undefined) {
    return plannerTimezone && (value.eligibleWindows === undefined || value.eligibleWindows.length === 0);
  }
  if (typeof value.zone !== "string") return false;
  try {
    new Intl.DateTimeFormat(undefined, { timeZone: value.zone });
    return true;
  } catch {
    return false;
  }
}

function isConstraint(value: unknown): boolean {
  return isRecord(value) && typeof value.version === "string" && isTimestamp(value.validatedAt) &&
    isTimestamp(value.validUntil) && (value.allowedActions == null || isTextList(value.allowedActions));
}

function isEffort(value: unknown): boolean {
  if (!isRecord(value) || typeof value.basis !== "string" || !isRecord(value.remaining)) return false;
  const { centralMinutes, lowMinutes, highMinutes } = value.remaining;
  return (centralMinutes === null || isCount(centralMinutes)) &&
    (lowMinutes === undefined || isCount(lowMinutes)) && (highMinutes === undefined || isCount(highMinutes)) &&
    (value.originalEstimateMinutes === undefined || isCount(value.originalEstimateMinutes));
}

function isIntent(value: unknown): value is SourceIntent {
  if (!isRecord(value) || !isCount(value.schemaVersion) || !isRecord(value.source)) return false;
  const { source, title, kind, attention, removed, outcome, effort, timing, constraints } = value;
  const { plannerEstimateMinutes, ownerRoute, observedAt, completionMeaning, ownerStatus } = value;
  return typeof source.appId === "string" && typeof source.objectType === "string" && typeof source.objectId === "string" &&
    typeof source.sourceRevision === "string" && isCount(source.sequence) &&
    (source.sourceItemRevision === undefined || isCount(source.sourceItemRevision)) &&
    (source.occurrenceKey === undefined || typeof source.occurrenceKey === "string") &&
    (title === undefined || typeof title === "string") && (kind === undefined || typeof kind === "string") &&
    (attention === undefined || typeof attention === "string") && (removed === undefined || typeof removed === "boolean") &&
    (outcome === undefined || (outcome === "completed" && removed === true && source.appId === agentManagerSource && source.objectType === "run_review")) &&
    (effort === undefined || isEffort(effort)) &&
    (timing === undefined || isTiming(timing, source.appId === nutritionPlannerSource && source.objectType === "meal_prep")) &&
    (constraints === undefined || isConstraint(constraints)) &&
    (plannerEstimateMinutes === undefined || isCount(plannerEstimateMinutes)) &&
    (ownerRoute === undefined || typeof ownerRoute === "string") &&
    (observedAt === undefined || isTimestamp(observedAt)) &&
    (completionMeaning === undefined || typeof completionMeaning === "string") &&
    (ownerStatus === undefined || typeof ownerStatus === "string");
}

function isLocalDate(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value) && isTimestamp(value);
}

function isSlot(value: unknown): value is SourcePlacement & { durationMinutes: number } {
  return isRecord(value) && isLocalDate(value.localDate) && isCount(value.startMinutes) &&
    isCount(value.durationMinutes) && value.durationMinutes > 0 && value.startMinutes + value.durationMinutes <= 1440;
}

function isReservation(value: unknown): boolean {
  return isRecord(value) && typeof value.sourceRevision === "string" && typeof value.constraintVersion === "string" &&
    (value.timezone === undefined || typeof value.timezone === "string") && isSlot(value);
}

function isEntry(value: unknown): value is SourceIntentEntry {
  return isRecord(value) && typeof value.id === "string" && /^[A-Za-z0-9_-]+$/.test(value.id) && isIntent(value.intent) &&
    typeof value.workItemId === "string" && (value.state === "pending" || value.state === "ready" || value.state === "stale" || value.state === "scheduled" ||
      value.state === "needs_review" || value.state === "withdrawn" || value.state === "marker") &&
    (value.allocationId === undefined || typeof value.allocationId === "string") &&
    (value.allocationRevision === undefined || isCount(value.allocationRevision)) &&
    (value.appliedSequence === undefined || isCount(value.appliedSequence)) &&
    (value.reservation === undefined || isReservation(value.reservation));
}

function isPreview(value: unknown): value is SourcePreview {
  return isRecord(value) && isDigest(value.digest) && isSlot(value);
}

async function request<T>(path: string, accepts: (value: unknown) => value is T, init?: RequestInit): Promise<T> {
  return readPrivateResponse(await plannerFetch(`${root}${path}`, init), accepts);
}

function post<T>(path: string, body: unknown, accepts: (value: unknown) => value is T): Promise<T> {
  return request(path, accepts, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
}

export function getSourceCapabilities(signal?: AbortSignal) {
  return request("/capabilities", (value): value is SourceCapability[] => Array.isArray(value) && value.every(isCapability), { signal });
}

export function getSourceIntents(source: string, signal?: AbortSignal) {
  return request(`/intents?${new URLSearchParams({ source })}`, (value): value is SourceIntentEntry[] =>
    Array.isArray(value) && value.every((entry) => isEntry(entry) && entry.intent.source.appId === source), { signal });
}

export function getSourceIntent(source: string, id: string, signal?: AbortSignal) {
  return request(`/intents/${encodeURIComponent(id)}?${new URLSearchParams({ source })}`,
    (value): value is SourceIntentEntry => isEntry(value) && value.id === id && value.intent.source.appId === source, { signal });
}

export function submitSourceIntent(intent: unknown, idempotencyKey: string) {
  return post("/intents", { idempotencyKey, intent }, isEntry);
}

export function submitContentDeskIntent(intent: unknown, idempotencyKey: string) {
  return post("/content-desk", { idempotencyKey, intent }, isEntry);
}

export function setSourcePlannerEstimate(id: string, minutes: number, idempotencyKey: string) {
  return post(`/intents/${encodeURIComponent(id)}/planner-estimate`, { minutes, idempotencyKey }, isEntry);
}

export function previewSourcePlacement(id: string, slot: SourcePlacement) {
  return post(`/intents/${encodeURIComponent(id)}/preview`, slot, (value): value is SourcePreview =>
    isPreview(value) && value.localDate === slot.localDate && value.startMinutes === slot.startMinutes);
}

export async function applySourcePlacement(id: string, { localDate, startMinutes, digest }: SourcePreview, idempotencyKey: string) {
  const result = await post(`/intents/${encodeURIComponent(id)}/apply`, { localDate, startMinutes, digest, idempotencyKey }, isEntry);
  if (result.id !== id || !result.allocationId || !result.reservation) throw invalidResponse();
  return result;
}

export async function releaseSourcePlacement(id: string, allocationRevision: number, idempotencyKey: string) {
  const result = await post(`/intents/${encodeURIComponent(id)}/release`, { allocationRevision, idempotencyKey }, isEntry);
  if (result.id !== id || result.allocationId || result.reservation) throw invalidResponse();
  return result;
}
