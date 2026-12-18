import { newRequestId } from "../lib/requestId";
// Connect-RPC client + wrappers for the AI domain.

import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { AIService } from "@vrooli/proto-types/web-console/v1/ai/ai_pb";

import { authenticatedRestRequest, transport } from "./client";
import { APIError, toErrorInfo } from "../lib/errors";
import { getAccessToken } from "../lib/auth";

export const aiClient = createClient(AIService, transport);

// [REQ:P0-005a] AI Command Generation
export interface AIGenerateResponse {
  command: string;
  provider: string;
}

export interface AIPrivacyConsentGrant {
  id: string;
  source: "own-key" | "vrooli-credits";
  created_at: string;
  expires_at: string;
  revoked_at?: string;
}

async function consentRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await authenticatedRestRequest(path, { ...init, headers }, "AI data-sharing consent request failed");
  if (response.status === 204) return undefined as T;
  return await response.json() as T;
}

export const listAIPrivacyConsent = () => consentRequest<{ grants: AIPrivacyConsentGrant[] }>("/api/v1/ai/privacy-consent");
export const createAIPrivacyConsent = (source: AIPrivacyConsentGrant["source"]) =>
  consentRequest<{ grant: AIPrivacyConsentGrant; receipt: string }>("/api/v1/ai/privacy-consent", {
    method: "POST", body: JSON.stringify({ source, lifetime_days: 30 }),
  });
export const revokeAIPrivacyConsent = (grantID: string) =>
  consentRequest<void>(`/api/v1/ai/privacy-consent/${encodeURIComponent(grantID)}`, { method: "DELETE" });

export const AI_PRIVACY_CONSENT_SESSION_KEY = "web-console.ai.remote-consent-receipt";
export const AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY = "web-console.ai.remote-consent-source";

type CommandAttempt = { root: string; scope: string };

export class AIGenerationError extends APIError {
  readonly operationId: string;

  constructor(status: number, body: ConstructorParameters<typeof APIError>[1], readonly attempt?: CommandAttempt, requestId = "") {
    super(status, body, requestId);
    this.operationId = body.details?.operation_id ?? attempt?.root ?? "";
  }
}

const pendingPaidCommands = new Map<string, Promise<AIGenerateResponse>>();

function signInScope(token: string): unknown {
  try {
    const encoded = token.split(".")[1];
    if (!encoded) return token;
    const payload = encoded.replace(/-/g, "+").replace(/_/g, "/");
    const claims = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(payload), (byte) => byte.charCodeAt(0))));
    if ([claims.iss, claims.sub, claims.sid].every((part) => typeof part === "string" && part.length > 0)) {
      return [claims.iss, claims.sub, claims.sid];
    }
  } catch { /* An opaque token may still identify this exact session. */ }
  return token;
}

async function paidCommandScope(token: string, body: string): Promise<string> {
  if (!globalThis.crypto?.subtle) {
    throw new Error("Open Web Console over HTTPS or localhost to protect this AI request against duplicate submissions.");
  }
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(JSON.stringify([signInScope(token), body])));
  return "web-console.ai.pending." + Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export async function generateAICommand(prompt: string, context?: string, options?: {
  retry?: CommandAttempt;
  fresh?: boolean;
}): Promise<AIGenerateResponse> {
  const accessToken = await getAccessToken();
  const body = JSON.stringify({ prompt: prompt.trim(), context: context ?? "" });
  const receipt = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SESSION_KEY);
  const receiptSource = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY);
  const scope = accessToken ? await paidCommandScope(accessToken, body) : "";
  if (options?.retry && options.retry.scope !== scope) {
    throw new AIGenerationError(409, { error: "The original request belongs to a different sign-in or prompt.", code: "request_scope_changed" }, options.retry);
  }
  const savedRoot = scope ? window.sessionStorage.getItem(scope) : null;
  const paid = Boolean(scope && (options?.retry || savedRoot || receiptSource === "vrooli-credits"));
  const root = options?.retry?.root ?? (!options?.fresh && savedRoot ? savedRoot : newRequestId());
  const attempt = paid ? { root, scope } : undefined;
  const headers = new Headers({ "Content-Type": "application/json", "X-Idempotency-Key": root });
  if (accessToken) headers.set("Authorization", `Bearer ${accessToken}`);
  if (attempt) headers.set("X-Vrooli-AI-Source", "vrooli-credits");
  if (receipt && receiptSource) {
    headers.set("X-Vrooli-AI-Consent-Grant", receipt);
    headers.set("X-Vrooli-AI-Consent-Source", receiptSource);
  }
  const inFlightKey = scope + ":" + root;
  const existing = pendingPaidCommands.get(inFlightKey);
  if (existing && attempt) return existing;
  if (attempt) window.sessionStorage.setItem(scope, root);
  const clearAttempt = () => {
    if (scope && window.sessionStorage.getItem(scope) === root) window.sessionStorage.removeItem(scope);
  };
  const send = async (): Promise<AIGenerateResponse> => {
    try {
      let response: Response;
      try {
        response = await authenticatedRestRequest("/api/v1/ai/generate", { method: "POST", headers, body }, "AI generation failed");
      } catch (error) {
        if (!(error instanceof APIError)) throw error;
        const failure = error;
        const pending = failure.retry && scope
          ? { root: failure.details.operation_id || root, scope }
          : undefined;
        if (pending) window.sessionStorage.setItem(scope, root);
        else clearAttempt();
        throw new AIGenerationError(failure.status, {
          message: failure.message,
          code: failure.code,
          category: failure.category as ConstructorParameters<typeof APIError>[1]["category"],
          recovery: failure.recovery,
          retry: failure.retry,
          upgrade_path: failure.upgradePath,
          details: failure.details,
        }, pending, failure.requestId);
      }
      const result = await response.json() as AIGenerateResponse;
      clearAttempt();
      return { command: result.command, provider: result.provider };
    } catch (error) {
      if (error instanceof AIGenerationError || !scope) throw error;
      if (!attempt) throw error;
      throw new AIGenerationError(409, {
        error: "The response was lost. Reusing this operation ID may reconcile it, but the original command may not be recovered.",
        code: "outcome_uncertain",
        retry: true,
        recovery: "Retry the same request with the same operation ID. Check usage before starting a new request.",
        details: { operation_id: attempt.root },
      }, attempt);
    }
  };
  const request = send();
  if (!attempt) return request;
  pendingPaidCommands.set(inFlightKey, request);
  try {
    return await request;
  } finally {
    if (pendingPaidCommands.get(inFlightKey) === request) pendingPaidCommands.delete(inFlightKey);
  }
}

// [REQ:P0-005a] AI Suggestions
export interface AISuggestResponse {
  commands: string[];
  provider: string;
}

export async function generateAISuggestions(prompt: string, context?: string): Promise<AISuggestResponse> {
  const normalizedPrompt = prompt.trim();
  const normalizedContext = context ?? "";
  const accessToken = await getAccessToken();
  const source = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY) ?? "";
  const receipt = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SESSION_KEY) ?? "";
  const scope = await paidCommandScope(accessToken ?? "anonymous", JSON.stringify(["suggest", normalizedPrompt, normalizedContext]));
  const saved = readSuggestionAttempt(scope);
  const root = saved?.root ?? newRequestId();
  const attempt = { root, scope, consentGrant: saved?.consentGrant ?? receipt, consentSource: saved?.consentSource ?? source };
  const headers: Record<string, string> = { "X-Idempotency-Key": root };
  if (attempt.consentGrant && attempt.consentSource) {
    headers["X-Vrooli-AI-Consent-Grant"] = attempt.consentGrant;
    headers["X-Vrooli-AI-Consent-Source"] = attempt.consentSource;
  }
  if (attempt.consentSource === "vrooli-credits") headers["X-Vrooli-AI-Source"] = "vrooli-credits";
  const clearAttempt = () => {
    window.sessionStorage.removeItem(scope);
  };
  window.sessionStorage.setItem(scope, JSON.stringify(attempt));
  try {
    const response = await aiClient.suggest({ prompt: normalizedPrompt, context: normalizedContext }, { headers });
    clearAttempt();
    return { commands: response.commands, provider: response.provider };
  } catch (error) {
    const info = toErrorInfo(error);
    const requestOperationId = info.operationId || root;
    const hasCanonicalCode = error instanceof ConnectError && Boolean(error.metadata.get("X-Web-Console-Error-Code"));
    const transportUncertain = error instanceof ConnectError && error.code === Code.Unavailable && !hasCanonicalCode;
    const retryable = info.retry || transportUncertain;
    if (retryable) {
      window.sessionStorage.setItem(scope, JSON.stringify({ ...attempt, root: requestOperationId }));
    } else {
      clearAttempt();
    }
    if (transportUncertain) {
      throw new APIError(503, {
        error: "The suggestion response was lost. Reusing this operation ID may reconcile it, but the original suggestions may not be recovered.",
        code: "outcome_uncertain",
        category: "dependency",
        recovery: "Retry the same prompt with the same operation ID. Check usage before starting a new request.",
        retry: true,
        details: { operation_id: requestOperationId },
      }, info.requestId);
    }
    throw error;
  }
}

function readSuggestionAttempt(scope: string): { root: string; scope: string; consentGrant: string; consentSource: string } | undefined {
  try {
    const value = JSON.parse(window.sessionStorage.getItem(scope) ?? "null") as Partial<{ root: string; consentGrant: string; consentSource: string }> | null;
    if (!value || typeof value.root !== "string" || !value.root) return undefined;
    return { root: value.root, scope, consentGrant: value.consentGrant ?? "", consentSource: value.consentSource ?? "" };
  } catch {
    return undefined;
  }
}

// [REQ:P1-003a] AI Provider Config
export interface ProviderConfig {
  name: string;
  enabled: boolean;
  priority: number;
  timeout_sec: number;
  max_retries: number;
  key_configured?: boolean;
  key_source?: string;
}

export interface ProviderHealth {
  name: string;
  available: boolean;
  last_check?: string;
  last_latency?: string;
  error_count: number;
  success_count: number;
  error_rate: number;
}

export interface AIProviderConfigResponse {
  providers: ProviderConfig[];
  health: ProviderHealth[];
}

type AIConfigClientReq = Parameters<typeof aiClient.getConfig>[0];
type AIConfigClientResp = Awaited<ReturnType<typeof aiClient.getConfig>>;
type AIProviderConfigProto = AIConfigClientResp["providers"][number];
type AIProviderHealthProto = AIConfigClientResp["health"][number];

function decodeProviderConfig(p: AIProviderConfigProto): ProviderConfig {
  return {
    name: p.name,
    enabled: p.enabled,
    priority: p.priority,
    timeout_sec: p.timeoutSec,
    max_retries: p.maxRetries,
    key_configured: p.keyConfigured,
    key_source: p.keySource,
  };
}

function decodeProviderHealth(h: AIProviderHealthProto): ProviderHealth {
  return {
    name: h.name,
    available: h.available,
    last_check: h.lastCheck || undefined,
    last_latency: h.lastLatency || undefined,
    error_count: Number(h.errorCount),
    success_count: Number(h.successCount),
    error_rate: h.errorRate,
  };
}

export async function getAIConfig(): Promise<AIProviderConfigResponse> {
  const req: AIConfigClientReq = {};
  const resp = await aiClient.getConfig(req);
  return {
    providers: resp.providers.map(decodeProviderConfig),
    health: resp.health.map(decodeProviderHealth),
  };
}

export async function updateAIConfig(update: {
  name: string;
  enabled?: boolean;
  priority?: number;
  timeout_sec?: number;
  max_retries?: number;
}): Promise<AIProviderConfigResponse> {
  const req: Parameters<typeof aiClient.updateConfig>[0] = { name: update.name };
  if (update.enabled !== undefined) {
    req.enabled = update.enabled;
    req.hasEnabled = true;
  }
  if (update.priority !== undefined) {
    req.priority = update.priority;
    req.hasPriority = true;
  }
  if (update.timeout_sec !== undefined) {
    req.timeoutSec = update.timeout_sec;
    req.hasTimeoutSec = true;
  }
  if (update.max_retries !== undefined) {
    req.maxRetries = update.max_retries;
    req.hasMaxRetries = true;
  }
  const resp = await aiClient.updateConfig(req);
  return {
    providers: resp.providers.map(decodeProviderConfig),
    health: resp.health.map(decodeProviderHealth),
  };
}

export async function getAIHealth(): Promise<ProviderHealth[]> {
  const resp = await aiClient.getHealth({});
  return resp.health.map(decodeProviderHealth);
}
