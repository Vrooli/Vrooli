import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

const source = "audio-tools-openai-gpt-live";
const endpoint = "/ai/privacy-consent";
const restBase = resolveApiBase({ appendSuffix: true });
const tokenPattern = /^[A-Za-z0-9_-]{24,128}$/;

export interface LiveConsentGrant {
  id: string;
  expiresAt: string;
  revoked: boolean;
}

export class LiveConsentSessionRequired extends Error {}

async function request(path: string, options: RequestInit = {}): Promise<Response> {
  const url = new URL(buildApiUrl(path, { baseUrl: restBase }), window.location.origin);
  if (url.origin !== window.location.origin) throw new Error("Consent requires the same-origin Gateway API");
  const response = await fetch(url, {
    ...options,
    credentials: "same-origin",
    cache: "no-store",
    redirect: "error",
  });
  if (response.status === 401) throw new LiveConsentSessionRequired();
  if (!response.ok) throw new Error("Gateway could not complete the consent request");
  return response;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function grantFromBody(value: unknown): LiveConsentGrant | null {
  if (!isRecord(value) || value.source !== source) return null;
  if (typeof value.id !== "string" || !tokenPattern.test(value.id) ||
      typeof value.expires_at !== "string" || !Number.isFinite(Date.parse(value.expires_at))) {
    throw new Error("Invalid Gateway consent grant");
  }
  return { id: value.id, expiresAt: value.expires_at, revoked: typeof value.revoked_at === "string" && !!value.revoked_at };
}

export async function listLiveConsent(signal: AbortSignal): Promise<LiveConsentGrant[]> {
  const response = await request(endpoint, { signal });
  const body: unknown = await response.json();
  if (!isRecord(body) || !Array.isArray(body.grants)) throw new Error("Invalid Gateway consent list");
  return body.grants.map(grantFromBody).filter((grant): grant is LiveConsentGrant => grant !== null);
}

export async function issueLiveConsent(days: number): Promise<{ grant: LiveConsentGrant; receipt: string }> {
  const response = await request(endpoint, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ source, lifetime_days: days }),
  });
  const body: unknown = await response.json();
  if (!isRecord(body) || typeof body.receipt !== "string" || !tokenPattern.test(body.receipt)) {
    throw new Error("Invalid Gateway receipt");
  }
  const grant = grantFromBody(body.grant);
  if (!grant) throw new Error("Unexpected Gateway consent source");
  return { grant, receipt: body.receipt };
}

export async function revokeLiveConsent(id: string): Promise<void> {
  if (!tokenPattern.test(id)) throw new Error("Invalid Gateway consent ID");
  await request(`${endpoint}/${id}`, { method: "DELETE" });
}
