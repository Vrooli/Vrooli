import { forgetOperatorProof, operatorGeneration, setOperatorScope } from "../app/operator";
import { create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import { resolveApiBase, buildApiUrl, createScenarioConnectTransport } from "@vrooli/api-base";
import {
  ErrorEnvelopeSchema,
  type ErrorEnvelope,
} from "@vrooli/proto-types/device-control/v1/shared/errors_pb";

export const API_BASE = resolveApiBase();
const PROTO_READ_OPTIONS = { ignoreUnknownFields: true } as const;

// ConnectRPC and JSON transports share the same browser admission policy.
const studioFetch: typeof fetch = async (url, init = {}) => {
  const started = operatorGeneration();
  const headers = new Headers(init.headers ?? (url instanceof Request ? url.headers : undefined));
  headers.set("X-Surface-Client", "studio");
  const response = await fetch(url, {
    ...init,
    headers,
    cache: "no-store",
    credentials: "same-origin",
    redirect: "error",
  });
  // A delayed response from an earlier owner cannot reinstall its audience,
  // populate a new cache, or display a stale receipt.
  if (started !== operatorGeneration()) {
    void response.body?.cancel().catch(() => undefined);
    throw new DOMException("Operator session changed", "AbortError");
  }
  return response;
};
export const transport = createScenarioConnectTransport({ baseUrl: API_BASE, fetch: studioFetch });

/**
 * Typed error thrown when the API returns a non-2xx response. The
 * server-side ErrorEnvelope round-trips through here so callers branch on
 * structured code/status instead of parsing strings.
 */
export class ApiError extends Error {
  readonly code: string;
  readonly status: number;

  constructor(envelope: ErrorEnvelope, status: number) {
    super(`${envelope.code}: ${envelope.message}`);
    this.name = "ApiError";
    this.code = envelope.code;
    this.status = status;
  }
}

export function makeApiError(code: string, message: string, status = 500): ApiError {
  const envelope = create(ErrorEnvelopeSchema, { code, message });
  return new ApiError(envelope, status);
}

export async function decodeApiError(res: Response): Promise<ApiError> {
  let envelope: ErrorEnvelope;
  try {
    const json = (await res.json()) as JsonValue;
    envelope = fromJson(ErrorEnvelopeSchema, json, PROTO_READ_OPTIONS);
  } catch {
    envelope = create(ErrorEnvelopeSchema, {
      code: "internal",
      message: `unexpected ${res.status} response (no envelope)`,
    });
  }
  return new ApiError(envelope, res.status);
}

export { fromJson, PROTO_READ_OPTIONS };
export type { ErrorEnvelope, JsonValue };

export class DeviceControlApiError extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly status: number,
  ) {
    super(`${code}: ${message} (HTTP ${status})`);
    this.name = "DeviceControlApiError";
  }
}

function requestError(response: Response, body: unknown): DeviceControlApiError {
  const payload =
    typeof body === "object" && body !== null
      ? (body as { code?: unknown; message?: unknown; error?: unknown })
      : {};
  if (response.headers.get("X-Vrooli-Error-Hop") === "ui-proxy") {
    return new DeviceControlApiError(
      "api_unreachable_or_timeout",
      "Could not reach the API server or the request timed out",
      response.status,
    );
  }

  const code =
    typeof payload.code === "string" && /^[a-z0-9][a-z0-9_.-]{0,63}$/i.test(payload.code)
      ? payload.code
      : "request_failed";
  const message =
    typeof payload.message === "string" && payload.message.trim()
      ? payload.message.trim().slice(0, 240)
      : "Device Control request failed";
  return new DeviceControlApiError(code, message, response.status);
}

/** Same-origin transport for owner APIs. Subscription challenges have an
 * independent sign-in lifecycle and handle their own status responses. */
export function studioResponse(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  if (typeof init.body === "string") headers.set("Content-Type", "application/json");

  return studioFetch(buildApiUrl(path, { baseUrl: API_BASE }), { ...init, headers });
}

export async function requestRaw(path: string, init: RequestInit = {}): Promise<Response> {
  const response = await studioResponse(path, init);
  const denied = response.status === 401 || response.status === 403;
  if (path === "/api/v1/surfaces" || path.startsWith("/api/v1/surfaces/")) {
    const marker = response.headers.get("X-Surface-Scope");
    if (marker || denied || response.ok) setOperatorScope(marker);
    else forgetOperatorProof();
  }
  if (denied) forgetOperatorProof();
  if (!response.ok) {
    const details: unknown = await response.json().catch(() => null);
    throw requestError(response, details);
  }
  return response;
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await requestRaw(path, init);
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}
