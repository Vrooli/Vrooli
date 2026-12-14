import { APIError } from "../lib/errors";
import { getAccessToken } from "../lib/auth";
import { LANDING_PAGE_URL } from "../shared/upgradeDestination";
import { authenticatedRestRequest } from "./client";

export interface SubscriptionSessionStatus {
  configured: boolean;
  provider_state?: string;
  provider_checked_at?: string;
  provider_detail?: string;
}
export interface SubscriptionSummary extends SubscriptionSessionStatus {
  status?: string;
  plan_tier?: string;
  credits?: unknown;
  not_after?: string;
}

export interface BusinessAccount {
  id: string;
  display_name: string;
  role: string;
  created_at: string;
}

export interface BusinessAccountUsageSummary {
  business_account_id: string;
  billing_period: string;
  tier: string;
  limits: Record<string, number>;
  usage: Record<string, number>;
  reserved: Record<string, number>;
  remaining: Record<string, number>;
  display_credits: Record<string, number>;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await authenticatedRestRequest(path, { ...init, headers, redirect: "error" }, "Account request failed");
  if (response.status === 204) return {} as T;
  return await response.json() as T;
}


export function isUnauthenticatedResponse(error: unknown): boolean {
  return error instanceof APIError && error.status === 401;
}

export const getSubscriptionSession = () => request<SubscriptionSessionStatus>("/api/v1/auth/subscription/session");
export const getSubscriptionSummary = async (): Promise<SubscriptionSummary> => {
  try {
    return await request<SubscriptionSummary>("/api/v1/auth/subscription/summary");
  } catch (error) {
    // The API intentionally refuses an unsigned summary request. The account
    // surface still needs to render a truthful signed-out state, so only that
    // specific response is normalized; authority and transport failures stay
    // visible to the caller.
    if (isUnauthenticatedResponse(error)) {
      return { configured: false, status: "signed_out", plan_tier: "free" };
    }
    throw error;
  }
};
export const provisionSubscriptionSession = (refreshToken: string) => request("/api/v1/auth/subscription/session", { method: "POST", body: JSON.stringify({ refresh_token: refreshToken }) });
export const deleteSubscriptionSession = () => request("/api/v1/auth/subscription/session", { method: "DELETE" });
export const getBusinessAccounts = () => request<{ accounts: BusinessAccount[] }>("/api/v1/business-accounts");
export const getBusinessAccountUsage = (businessAccountId: string) => {
  const query = new URLSearchParams({ business_account_id: businessAccountId });
  return request<BusinessAccountUsageSummary>(`/api/v1/business-account-usage?${query.toString()}`);
};
export const provisionOpenRouterKey = (value: string) => request("/api/v1/credentials/provision", { method: "POST", body: JSON.stringify({ identity: "vrooli/openrouter", field: "api-key", value }) });
export const removeOpenRouterKey = () => request("/api/v1/credentials/provision", { method: "DELETE", body: JSON.stringify({ identity: "vrooli/openrouter", field: "api-key" }) });
export const testOpenRouterKey = () => request<{ valid: boolean; source: string; checked_at: string }>("/api/v1/credentials/test", { method: "POST" });

export const checkProvider = (id: string, connector: string) =>
  request<{state: string; checked_at: string}>("/api/v1/integrations/provider-checks", {
    method: "POST", body: JSON.stringify({ id, connector }),
  });

const connectionStates = ["connected", "checking", "needs_attention", "disconnected", "expired", "insufficient_scope", "provider_unavailable", "revoked", "offline", "unknown"] as const;

export interface ManagedConnection {
  provider_checked_at?: string;
  connector_id?: string;
  provider_state?: string;
  provider_check?: string;
  id: string;
  provider: string;
  connection_name: string;
  account_label?: string;
  status: typeof connectionStates[number];
  scopes?: string[];
  bindings?: string[];
  last_verified_at?: string;
  freshness?: string;
  next_action?: string;
  supported_actions?: string[];
}

export interface KeyConnector {
  id: string;
  name: string;
  scope?: string;
  purpose?: string;
  provider_check?: string;
  provider_check_note?: string;
}
export type KeyAction = "create" | "rotate" | "probe" | "delete" | "enable-search" | "disable-search";

export const manageKey = (action: KeyAction, connector: string, id: string, value?: string) =>
  request<unknown>("/api/v1/integrations/keys", {
    method: "POST", body: JSON.stringify({ action, connector, id, value }),
  });

export interface ConnectionsResponse {
  key_connectors?: KeyConnector[];
  connections: ManagedConnection[];
}

// Reject incomplete snapshots as unavailable. An empty account list has a
// different meaning and malformed actions must not reach credential controls.
function validRows<T extends { id: string }>(rows: (T | null)[], valid: (row: T) => boolean): boolean {
  const seen = new Set<string>();
  return Array.isArray(rows) && rows.every((row) => {
    if (!row || typeof row.id !== "string" || !row.id || seen.has(row.id) || !valid(row)) return false;
    seen.add(row.id);
    return true;
  });
}

function stringsOnly(value: unknown): boolean {
  return Array.isArray(value) && value.every((item: unknown) => typeof item === "string");
}

export async function getConnections(): Promise<ConnectionsResponse> {
  const data = await request<ConnectionsResponse>("/api/v1/integrations/connections");
  if (!validRows(data.connections, (row) =>
    typeof row.provider === "string" && typeof row.connection_name === "string" &&
    connectionStates.includes(row.status) &&
    [row.connector_id, row.account_label, row.provider_check, row.provider_state, row.provider_checked_at, row.next_action, row.freshness, row.last_verified_at]
      .every((value) => value === undefined || typeof value === "string") &&
    [row.bindings, row.scopes, row.supported_actions].every((value) => value === undefined || stringsOnly(value))) ||
    data.key_connectors !== undefined && !validRows(data.key_connectors, (item) =>
      typeof item.name === "string" &&
      [item.scope, item.purpose, item.provider_check, item.provider_check_note].every((value) => value === undefined || typeof value === "string"))) {
    throw new Error("Invalid connection metadata");
  }
  return data;
}

export interface GoogleClientProfile {
  id: string;
  kind: "web" | "desktop";
  client_id: string;
  redirect_uri: string;
  credential_ref?: string;
  credential_field?: string;
}

export interface GoogleAuthorizationCandidate {
  id: string;
  email: string;
  scopes: string[];
  status: "provisioning" | "pending_selection" | "selected";
  connection_id?: string;
}

export interface GoogleAuthorizationStart {
  attempt_id: string;
  authorization_url: string;
  expires_at: string;
}

export const getGoogleClientProfile = (id: string) => {
  const query = new URLSearchParams({ id });
  return request<GoogleClientProfile>(`/api/v1/integrations/google/client-profile?${query}`);
};

export const putGoogleClientProfile = (profile: GoogleClientProfile) =>
  request<GoogleClientProfile>("/api/v1/integrations/google/client-profile", {
    method: "PUT",
    body: JSON.stringify({ id: profile.id, kind: profile.kind, client_id: profile.client_id, redirect_uri: profile.redirect_uri }),
  });

export const startGoogleAuthorization = (requestBody: {
  profile_id: string;
  request_send_access: boolean;
  request_modify_access: boolean;
  reauthorize: boolean;
}) => request<GoogleAuthorizationStart>("/api/v1/integrations/google/oauth/start", {
  method: "POST",
  body: JSON.stringify(requestBody),
});

export const listGoogleAuthorizationCandidates = (after?: string) => {
  const query = new URLSearchParams({ limit: "50" });
  if (after) query.set("after", after);
  return request<{ candidates: GoogleAuthorizationCandidate[]; next_after?: string }>(
    `/api/v1/integrations/google/oauth/candidates?${query}`,
  );
};

export const selectGoogleAuthorizationCandidate = (candidateID: string) =>
  request<GoogleAuthorizationCandidate>("/api/v1/integrations/google/oauth/candidate", {
    method: "POST",
    body: JSON.stringify({ candidate_id: candidateID }),
  });

interface CommercialCacheEntry {
  token: string;
  value: CommercialContext;
  at: number;
}

const commercialCache = new Map<string, CommercialCacheEntry>();
const commercialInflight = new Map<string, Promise<CommercialContext>>();
const COMMERCIAL_TTL = 60_000;
const COMMERCIAL_CACHE_LIMIT = 8;

export async function getCommercialContext(placement = "integrations", capabilityId = ""): Promise<CommercialContext> {
  const token = await getAccessToken();
  if (!token) throw new Error("commercial context requires an account");
  const now = Date.now();
  const key = `${token}\u0000${placement}\u0000${capabilityId}`;
  const cached = commercialCache.get(key);
  if (cached?.token === token && now - cached.at < COMMERCIAL_TTL) return cached.value;
  const inflight = commercialInflight.get(key);
  if (inflight) return inflight;
  const params = new URLSearchParams({ placement });
  if (capabilityId) params.set("capability_id", capabilityId);
  const pending = request<CommercialContext>(`/api/v1/commercial-context?${params.toString()}`)
    .then((value) => {
      if (commercialCache.size >= COMMERCIAL_CACHE_LIMIT && !commercialCache.has(key)) {
        const oldest = commercialCache.keys().next().value;
        if (oldest) commercialCache.delete(oldest);
      }
      commercialCache.set(key, { token, value, at: Date.now() });
      return value;
    })
    .catch((error: unknown) => {
      if (cached?.token === token) return { ...cached.value, stale: true };
      throw error;
    })
    .finally(() => { commercialInflight.delete(key); });
  commercialInflight.set(key, pending);
  return pending;
}

export function _resetCommercialContextCache(): void {
  commercialCache.clear();
  commercialInflight.clear();
}

export interface CommercialContent {
  content_id: string;
  placement: string;
  title: string;
  description: string;
  priority: string;
  eligible: boolean;
  cta_label: string;
  cta_destination: string;
  expires_at: string;
  dismissible: boolean;
  dismissed_until?: string;
}

export interface CommercialContext {
  account?: { subscription_status: string; plan_tier: string; credit_balance: number; entitlement_ids: string[]; evaluated_at: string };
  content: CommercialContent[];
  generated_at: string;
  stale_after: string;
  source: string;
  stale?: boolean;
}

/** Accept only destinations owned by the console or the configured LPBS site. */
export function safeCommercialDestination(destination: string): string | null {
  try {
    const parsed = new URL(destination, window.location.origin);
    const ownedOrigin = new URL(LANDING_PAGE_URL).origin;
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
    if (parsed.origin !== window.location.origin && parsed.origin !== ownedOrigin) return null;
    return parsed.href;
  } catch {
    return null;
  }
}

/**
 * Presentation-only filtering for server-selected content. An invalid or
 * expired timestamp is hidden; this helper never grants or denies an
 * entitlement.
 */
export function isCommercialContentVisible(
  item: CommercialContent,
  placement: string,
  now = Date.now(),
): boolean {
  if (!item.eligible || item.placement !== placement) return false;
  const expiresAt = Date.parse(item.expires_at);
  if (!Number.isFinite(expiresAt) || expiresAt <= now) return false;
  if (item.dismissed_until) {
    const dismissedUntil = Date.parse(item.dismissed_until);
    if (Number.isFinite(dismissedUntil) && dismissedUntil > now) return false;
  }
  return true;
}

export interface CodingBackupConsent {
  harness: string;
  business_account_id: string;
  model: string;
  max_credits: number;
  expires_at: string;
  automatic: boolean;
}
export interface CodingBackupStatus {
  revocation_pending?: boolean;
  limit: { harness: string; kind: string; resets_at?: string };
  consent: CodingBackupConsent | null;
  decision: string;
  on_credits: boolean;
}
export const getCodingBackup = (harness: string, sessionId = "") => request<CodingBackupStatus>(`/api/v1/coding-backup?${new URLSearchParams({ harness, session_id: sessionId })}`);
export const approveCodingBackup = (consent: CodingBackupConsent) => request<CodingBackupConsent>("/api/v1/coding-backup", { method: "POST", body: JSON.stringify(consent) });
export const removeCodingBackup = (harness: string) => request(`/api/v1/coding-backup?${new URLSearchParams({ harness })}`, { method: "DELETE" });
export const restartCodingSource = (sessionId: string, source: "credits" | "subscription", harness?: string) => request<{ id: string; name: string }>("/api/v1/coding-backup/restart", { method: "POST", body: JSON.stringify({ session_id: sessionId, source, harness }) });

const probeStates = ["not_probed", "protocol_ok", "probe_failed", "changed", "stale", "stale_config", "invalid_receipt", "receipt_unavailable"] as const;

export interface PublicMCPCheck {
  id: string;
  endpoint: string;
  tools: string[];
  state: typeof probeStates[number];
  checked_at?: string;
}

export interface PublicMCPChecksSnapshot {
  schema_version: number;
  total: number;
  rows: PublicMCPCheck[];
}

function isPublicMCPCheck(value: unknown): value is PublicMCPCheck {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const row = value as Record<string, unknown>;
  const state = row.state;
  const checkedAt = row.checked_at;
  return typeof row.id === "string" && row.id.length > 0 && typeof row.endpoint === "string" && row.endpoint.length > 0 &&
    Array.isArray(row.tools) && row.tools.every((tool: unknown) => typeof tool === "string") &&
    typeof state === "string" && (probeStates as readonly string[]).includes(state) &&
    (checkedAt === undefined || (typeof checkedAt === "string" && Number.isFinite(Date.parse(checkedAt)))) &&
    (state !== "protocol_ok" || typeof checkedAt === "string");
}

function validMCPCheckRows(value: unknown): value is PublicMCPCheck[] {
  if (!Array.isArray(value) || value.length === 0) return false;
  const seen = new Set<string>();
  for (const row of value) {
    if (!isPublicMCPCheck(row) || seen.has(row.id)) return false;
    seen.add(row.id);
  }
  return true;
}

function isPublicMCPChecksSnapshot(value: unknown): value is PublicMCPChecksSnapshot {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const snapshot = value as Record<string, unknown>;
  return snapshot.schema_version === 1 && typeof snapshot.total === "number" && Number.isSafeInteger(snapshot.total) &&
    snapshot.total > 0 && validMCPCheckRows(snapshot.rows) && snapshot.rows.length === snapshot.total;
}

const mcpPath = "/api/v1/integrations/mcp-checks";
async function mcpChecks(): Promise<PublicMCPChecksSnapshot> {
  const snapshot = await request<unknown>(mcpPath);
  if (!isPublicMCPChecksSnapshot(snapshot)) {
    throw new Error("Invalid MCP check snapshot");
  }
  return snapshot;
}

export const getMCPChecks = () => mcpChecks();
export async function checkMCPServer(id: string, signal?: AbortSignal): Promise<PublicMCPCheck[]> {
  const rows = await request<unknown>(mcpPath, { method: "POST", signal, body: JSON.stringify({ id }) });
  if (!validMCPCheckRows(rows) || !rows.some((row) => row.id === id)) {
    throw new Error("Invalid MCP check result");
  }
  return rows;
}

export interface SubscriptionOption {
  name: string;
  tier: string;
  period: "month" | "year";
  cents: number;
  currency: string;
  monthlyCredits: number;
  creditLabel: string;
  intro: boolean;
}
export const getSubscriptionPlans = (signal?: AbortSignal) =>
  request<SubscriptionOption[]>("/api/v1/auth/subscription/plans", { signal });
