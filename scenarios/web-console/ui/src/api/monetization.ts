import { AuthClient } from "@vrooli/react-component-library/AuthClient/1.0.0";
import { getAccessToken } from "../lib/auth";
import { LANDING_PAGE_URL } from "../shared/upgradeDestination";

export interface SubscriptionSessionStatus {
  configured: boolean;
  provider_state?: string;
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
  const accessToken = await getAccessToken();
  const client = new AuthClient({
    baseURL: window.location.origin,
    getToken: () => accessToken ?? undefined,
    fetchImpl: async (input, requestInit) => {
      const response = await fetch(input, requestInit);
      if (!response.ok) throw new HttpResponseError(response.status, await response.text());
      return response;
    },
  });
  return (await client.request<T>(path, {
    ...init,
    headers: new Headers({ "Content-Type": "application/json", ...(init?.headers ?? {}) }),
  }) ?? {}) as T;
}


/** HTTP status kept separate from the message so callers can render expected
 * unauthenticated states without parsing transport text. */
export class HttpResponseError extends Error {
  constructor(readonly status: number, detail: string) {
    super(`Request failed (${status}): ${detail}`);
    this.name = "HttpResponseError";
  }
}

export function isUnauthenticatedResponse(error: unknown): boolean {
  return error instanceof HttpResponseError && error.status === 401;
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
    if (error instanceof Error && error.message.startsWith("Request failed (401)")) {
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

export interface ManagedConnection {
  id: string;
  provider: string;
  connection_name: string;
  account_label?: string;
  status: "connected" | "checking" | "needs_attention" | "disconnected" | "expired" | "insufficient_scope" | "provider_unavailable" | "revoked" | "offline" | "unknown";
  scopes?: string[];
  bindings?: string[];
  last_verified_at?: string;
  freshness?: string;
  next_action?: string;
  supported_actions?: string[];
}

export interface ConnectionsResponse {
  connections: ManagedConnection[];
}

export const getConnections = () => request<ConnectionsResponse>("/api/v1/integrations/connections");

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
    .catch((error) => {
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
