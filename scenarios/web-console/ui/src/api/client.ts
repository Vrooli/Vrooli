import {
  fromJson,
  type JsonValue,
} from "@bufbuild/protobuf";
import { createConnectTransport } from "@connectrpc/connect-web";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import {
  type ErrorEnvelope,
} from "@vrooli/proto-types/web-console/v1/errors/errors_pb";
import { deviceIdentity } from "../lib/deviceIdentity";
import { getAccessToken } from "../lib/auth";
import { requireSuccessfulResponse } from "../lib/errors";

export const API_BASE = resolveApiBase();
/** HTTP base for legacy REST/WebSocket routes that live below /api/v1. */
export const API_BASE_WITH_SUFFIX = resolveApiBase({ appendSuffix: true });
const PROTO_READ_OPTIONS = { ignoreUnknownFields: true } as const;

/** Same-origin REST routes share the Connect transport's owner and device headers. */
export async function authenticatedRestFetch(path: string, init?: RequestInit): Promise<Response> {
  return authenticatedFetch(buildApiUrl(path, { baseUrl: API_BASE }), {
    ...init,
    cache: init?.cache ?? "no-store",
  });
}

/** Authenticated REST request with the same structured error contract as Connect. */
export async function authenticatedRestRequest(
  path: string,
  init: RequestInit | undefined,
  fallback: string,
): Promise<Response> {
  const response = await authenticatedRestFetch(path, init);
  return requireSuccessfulResponse(response, fallback);
}

// Desktop IPC and shared account refreshes can outlive an individual RPC.
// Stop waiting when its deadline expires without cancelling other callers.
async function readCredential(
  signal: AbortSignal | null | undefined,
  read: () => Promise<string | null>,
): Promise<string | null> {
  if (!signal) return read();
  signal.throwIfAborted();
  let abort!: () => void;
  const cancelled = new Promise<never>((_, reject) => {
    abort = () => reject(signal.reason);
    signal.addEventListener("abort", abort, { once: true });
  });
  try {
    return await Promise.race([read(), cancelled]);
  } finally {
    signal.removeEventListener("abort", abort);
  }
}

async function bindLocalSession(headers: Headers, signal?: AbortSignal | null) {
  const auth = typeof window !== "undefined" && window.desktop?.auth;
  if (!auth || !auth.getLocalSessionToken) return;
  const token = await readCredential(signal, auth.getLocalSessionToken.bind(auth));
  if (token) headers.set("X-Vrooli-Local-Session", token);
}

/** Desktop controls use the renderer's local proof or same-origin session.
 * Keep subscription refreshes off the input and frame request path. */
export async function authenticatedLocalFetch(path: string, init: RequestInit): Promise<Response> {
  const url = new URL(path, window.location.href);
  if (url.origin !== window.location.origin || url.username || url.password) {
    throw new Error("Same-origin Web Console endpoint required.");
  }
  const headers = new Headers(init.headers);
  await bindLocalSession(headers, init.signal);
  return globalThis.fetch(path, { ...init, headers, credentials: "same-origin", cache: "no-store", redirect: "error" });
}

// transport is the shared Connect-Web transport every domain client
// imports. Routed at API_BASE (no /api/v1 suffix — Connect procedures
// live at /vrooli.web_console.v1.<domain>.<Service>/<RPC>).
const authenticatedFetch: typeof fetch = async (input, init) => {
  const request = input instanceof Request ? input : undefined;
  const headers = new Headers(init?.headers ?? request?.headers);
  headers.set("X-Vrooli-Device-Id", deviceIdentity().id);
  const requestURL = new URL(input instanceof Request ? input.url : String(input), API_BASE);
  if ((requestURL.pathname.includes("web_console.v1.ai.AIService/") || requestURL.pathname === "/api/v1/ai/generate") && typeof window !== "undefined") {
    const consentReceipt = window.sessionStorage.getItem("web-console.ai.remote-consent-receipt");
    const consentSource = window.sessionStorage.getItem("web-console.ai.remote-consent-source");
    if (consentReceipt && consentSource) {
      if (!headers.has("X-Vrooli-AI-Consent-Grant")) headers.set("X-Vrooli-AI-Consent-Grant", consentReceipt);
      if (!headers.has("X-Vrooli-AI-Consent-Source")) headers.set("X-Vrooli-AI-Consent-Source", consentSource);
    }
  }
  const signal = init?.signal ?? request?.signal;
  const token = await readCredential(signal, getAccessToken);
  if (token && !headers.has("Authorization")) headers.set("Authorization", `Bearer ${token}`);
  if (typeof window !== "undefined" && requestURL.origin === window.location.origin) {
    await bindLocalSession(headers, signal);
  }
  signal?.throwIfAborted();
  return globalThis.fetch(input, { ...init, headers });
};

export const transport = createConnectTransport({ baseUrl: API_BASE, fetch: authenticatedFetch });
export const binaryTransport = createConnectTransport({ baseUrl: API_BASE, fetch: authenticatedFetch, useBinaryFormat: true });

export { fromJson, PROTO_READ_OPTIONS };
export type { ErrorEnvelope, JsonValue };
