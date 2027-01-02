import { forgetOperatorProof, onOperatorChange, operatorScope } from "../app/operator";
import { studioResponse } from "./client";

export const remoteSources = ["vrooli-credits", "own-key"] as const;
export type RemoteSource = (typeof remoteSources)[number];

export interface Permission {
  id: string;
  source: RemoteSource;
  expires_at: string;
}

export interface StudioAccount {
  status: "signed_out" | "connected" | "unavailable";
  identity?: string;
  plan?: string;
  credits_remaining?: number;
  session_configured: boolean;
  sign_in_available: boolean;
  credit_access: boolean;
  own_key_configured: boolean;
  consent_available: boolean;
  grants: Permission[];
}

export type AccountChange =
  | { kind: "grant"; source: RemoteSource }
  | { kind: "revoke"; grant: Permission }
  | { kind: "disconnect" };

const accountPath = "/api/v1/studio/account";
const permissionPath = "/api/v1/ai/privacy-consent";
const sessionPath = "/api/v1/auth/subscription/session";

// Receipts are opaque, tab-local proof, never account metadata. Only public
// fields can reach the DOM, query state or mutation results.
type Proof = {
  source: RemoteSource;
  receipt: string;
  identity?: string;
  expires: number;
  timer: number;
};
const proofs = new Map<string, Proof>();
let epoch = 0;
function forget(id: string) {
  const proof = proofs.get(id);
  if (proof) window.clearTimeout(proof.timer);
  proofs.delete(id);
}
function clear() {
  epoch++;
  for (const id of proofs.keys()) forget(id);
}
onOperatorChange(clear);
if (typeof window !== "undefined") window.addEventListener("pagehide", clear);

export function inThisTab(permission: Permission) {
  const proof = proofs.get(permission.id);
  return (
    !!proof &&
    proof.source === permission.source &&
    proof.expires === Date.parse(permission.expires_at) &&
    proof.expires > Date.now()
  );
}

async function accountRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await studioResponse(path, init);
  if (!response.ok) {
    const detail = (await response.json().catch(() => ({}))) as { reason?: string; code?: string };
    if (detail.code === "owner_required" || detail.reason === "owner_required") forgetOperatorProof();
    const delay = Number(response.headers.get("Retry-After"));
    if (response.status === 429)
      throw new SignInError("rateLimited", Number.isFinite(delay) && delay > 0 ? delay : undefined);
    if (response.status === 409 && detail.reason === "already_connected") throw new SignInError("connected");
    if (response.status === 401 && detail.reason === "code_invalid") throw new SignInError("codeFailed");
    if (
      response.status === 401 &&
      ["token_expired", "token_invalid", "token_used"].includes(detail.reason ?? "")
    ) {
      throw new SignInError("expiredCode");
    }
    throw new Error("Account request failed");
  }
  if (init?.method === "DELETE") return undefined as T;
  return response.json() as Promise<T>;
}

function permission(raw: unknown): Permission {
  if (
    !raw ||
    typeof raw !== "object" ||
    !("id" in raw && "expires_at" in raw && "source" in raw) ||
    typeof raw.id !== "string" ||
    !/^[a-zA-Z0-9_-]{1,128}$/.test(raw.id) ||
    (raw.source !== "own-key" && raw.source !== "vrooli-credits") ||
    typeof raw.expires_at !== "string" ||
    !Number.isFinite(Date.parse(raw.expires_at))
  )
    throw new Error("Invalid permission");
  return { id: raw.id, source: raw.source, expires_at: raw.expires_at };
}

export async function studioAccount(signal?: AbortSignal): Promise<StudioAccount> {
  const scope = operatorScope();
  if (!scope) throw new Error("Account unavailable");
  try {
    const data = await accountRequest<Partial<Record<keyof StudioAccount, unknown>>>(accountPath, { signal });
    if (
      operatorScope() !== scope ||
      (data.status !== "connected" && data.status !== "signed_out" && data.status !== "unavailable") ||
      !Array.isArray(data.grants)
    )
      throw new Error();
    signal?.throwIfAborted();

    const connected = data.status === "connected";
    const grants = connected
      ? data.grants.map(permission).filter((grant) => Date.parse(grant.expires_at) > Date.now())
      : [];
    const identity = connected && typeof data.identity === "string" ? data.identity : undefined;
    for (const [id, proof] of proofs) {
      const active = grants.find((grant) => grant.id === id);
      if (!active || !inThisTab(active) || identity !== proof.identity) forget(id);
    }
    return {
      status: data.status,
      identity,
      plan: connected && typeof data.plan === "string" ? data.plan : undefined,
      credits_remaining:
        connected && typeof data.credits_remaining === "number" && Number.isFinite(data.credits_remaining)
          ? data.credits_remaining
          : undefined,
      session_configured: data.session_configured === true,
      sign_in_available: data.sign_in_available === true,
      credit_access: connected && data.credit_access === true,
      own_key_configured: connected && data.own_key_configured === true,
      consent_available: connected && data.consent_available === true,
      grants,
    };
  } catch {
    // Never forward an upstream provider message to the query cache or a log.
    throw new Error("Account unavailable");
  }
}

export function canGrant(account: StudioAccount, source: RemoteSource) {
  return (
    account.status === "connected" &&
    account.consent_available &&
    (source === "own-key" ? account.own_key_configured : account.credit_access)
  );
}

export function stillApplicable(change: AccountChange, account: StudioAccount) {
  if (change.kind === "disconnect") return account.session_configured;
  if (account.status !== "connected") return false;
  if (change.kind === "grant") return canGrant(account, change.source);
  return account.grants.some(
    (grant) =>
      grant.id === change.grant.id &&
      grant.source === change.grant.source &&
      grant.expires_at === change.grant.expires_at &&
      Date.parse(grant.expires_at) > Date.now(),
  );
}

// An account can change in another tab while a confirmation is visible.
// Recheck the signed session before effects, never retry an uncertain result.
export async function applyAccountChange(change: AccountChange, scope: string, identity?: string) {
  try {
    const start = epoch;
    const current = await studioAccount();
    if (
      !scope ||
      epoch !== start ||
      scope !== operatorScope() ||
      current.identity !== identity ||
      !stillApplicable(change, current)
    )
      throw new Error();

    if (change.kind === "disconnect") {
      clear();
      await accountRequest(sessionPath, { method: "DELETE" });
    } else if (change.kind === "revoke") {
      forget(change.grant.id);
      await accountRequest(permissionPath + "/" + encodeURIComponent(change.grant.id), { method: "DELETE" });
    } else {
      const result = await accountRequest<{ grant: Permission; receipt: string }>(permissionPath, {
        method: "POST",
        body: JSON.stringify({ source: change.source, lifetime_days: 1 }),
      });
      const grant = permission(result.grant);
      const expires = Date.parse(grant.expires_at);
      if (
        epoch !== start ||
        scope !== operatorScope() ||
        grant.source !== change.source ||
        expires <= Date.now() ||
        typeof result.receipt !== "string" ||
        result.receipt.length > 4096 ||
        !result.receipt
      )
        throw new Error();
      forget(grant.id);
      proofs.set(grant.id, {
        source: change.source,
        identity,
        receipt: result.receipt,
        expires,
        timer: window.setTimeout(() => forget(grant.id), Math.min(86_400_000, expires - Date.now())),
      });
    }
  } catch {
    throw new Error("Account change unconfirmed");
  }
}

export type Challenge = { request_id: string; expires: number; email: string };
export class SignInError extends Error {
  constructor(
    readonly kind: "rateLimited" | "expiredCode" | "sendFailed" | "codeFailed" | "verifyFailed" | "connected",
    readonly retryAfter?: number,
  ) {
    super(kind);
  }
}

export async function requestCode(email: string, signal: AbortSignal): Promise<Challenge> {
  try {
    const { request_id, expires_at } = await accountRequest<{ request_id: string; expires_at: string }>(
      accountPath + "/sign-in",
      {
        method: "POST",
        body: JSON.stringify({ email }),
        signal,
      },
    );
    const expires = Date.parse(expires_at);
    if (!request_id || typeof request_id !== "string" || !(expires > Date.now())) throw new Error();
    return { request_id, expires, email };
  } catch (error) {
    throw error instanceof SignInError ? error : new SignInError("sendFailed");
  }
}

export async function verifyCode(challenge: Challenge, code: string, signal: AbortSignal) {
  if (challenge.expires <= Date.now()) throw new SignInError("expiredCode");
  try {
    const result = await accountRequest<{ configured: unknown }>(accountPath + "/confirm", {
      method: "POST",
      body: JSON.stringify({ email: challenge.email, request_id: challenge.request_id, code }),
      signal,
    });
    if (result.configured !== true) throw new Error();
  } catch (error) {
    throw error instanceof SignInError ? error : new SignInError("verifyFailed");
  }
}

// Keep the proof private even from the React component that requests a review.
// The selected source, account and grant must still be valid at send time.
export async function postAnalysis(
  payload: {
    execution_id: string;
    issue: string;
    locale: string;
    fingerprint: string;
    source: RemoteSource | "local";
    max_cost_micros: number;
  },
  requestID: string,
  scope: string,
  grant?: Permission,
) {
  const source = payload.source;
  const headers = new Headers({ "Idempotency-Key": requestID });
  if (source !== "local") {
    if (!grant || grant.source !== source || !inThisTab(grant)) return;
    const account = await studioAccount().catch(() => null);
    const proof = proofs.get(grant.id);
    if (
      !account ||
      !proof ||
      !canGrant(account, source) ||
      !inThisTab(grant) ||
      proof.identity !== account.identity
    )
      return;
    headers.set("X-Vrooli-AI-Consent-Source", source);
    headers.set("X-Vrooli-AI-Consent-Grant", proof.receipt);
  }
  if (!scope || scope !== operatorScope()) return;
  return studioResponse("/api/v1/studio/analysis", {
    method: "POST",
    headers,
    body: JSON.stringify(payload),
  });
}
