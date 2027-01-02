import {
  create,
  fromJson,
  type JsonValue,
} from "@bufbuild/protobuf";
import { resolveApiBase, buildApiUrl, createScenarioConnectTransport } from "@vrooli/api-base";
import {
  ErrorEnvelopeSchema,
  type ErrorEnvelope,
} from "@vrooli/proto-types/image-tools/v1/shared/errors_pb";

export const API_BASE = resolveApiBase();
const REST_API_BASE = resolveApiBase({ appendSuffix: true });
const PROTO_READ_OPTIONS = Object.freeze({ ignoreUnknownFields: true });

/** Check the JSON value subset accepted by protobuf's protojson decoder. */
export function toJsonValue(value: unknown): JsonValue {
  if (value === null || typeof value === "string" || typeof value === "boolean") return value;
  if (typeof value === "number") {
    if (Number.isFinite(value)) return value;
    throw new TypeError("Expected finite JSON number");
  }
  if (Array.isArray(value)) return value.map(toJsonValue);
  if (typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, toJsonValue(item)]));
  }
  throw new TypeError("Expected JSON value");
}

export const transport = createScenarioConnectTransport({ baseUrl: API_BASE });

/**
 * Typed error thrown when the API returns a non-2xx response. The
 * server-side ErrorEnvelope round-trips through here so callers branch on
 * structured code/status instead of parsing strings.
 */
export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly details: Readonly<Record<string, string>>;

  constructor(envelope: ErrorEnvelope, status: number) {
    super(envelope.message);
    this.name = "ApiError";
    this.code = envelope.code;
    this.status = status;
    this.details = envelope.details;
  }
}

export function makeApiError(code: string, message: string, status = 500): ApiError {
  const envelope = create(ErrorEnvelopeSchema, { code, message });
  return new ApiError(envelope, status);
}

export async function decodeApiError(res: Response): Promise<ApiError> {
  const text = await res.text();
  try {
    const envelope = fromJson(ErrorEnvelopeSchema, toJsonValue(JSON.parse(text)), PROTO_READ_OPTIONS);
    if (envelope.message) return new ApiError(envelope, res.status);
  } catch {
    // Plain text still comes from older file transfer handlers. Never pass
    // an HTML gateway response or a failed JSON decoder to the interface.
    if ((res.status < 500 || res.status === 503) && text.trim() && !/^\s*[<{[]/.test(text)) {
      return makeApiError("request_failed", text.trim().slice(0, 360), res.status);
    }
  }
  return makeApiError("internal", `unexpected ${res.status} response (no envelope)`, res.status);
}

export async function uploadFile(path: string, formData: FormData, options: { headers?: HeadersInit; signal?: AbortSignal } = {}): Promise<Response> {
  return fetch(buildApiUrl(path, { baseUrl: REST_API_BASE }), {
    method: "POST",
    headers: options.headers,
    signal: options.signal,
    body: formData,
    cache: "no-store",
  });
}

/**
 * Fetch a managed result blob by its key (a job's `result_ref`, e.g.
 * `out/<id>.png`), served by `GET /api/v1/blobs/{key}`. Used to pull an async
 * AI op's output image once its job is terminal. Throws a typed `ApiError` on
 * a non-2xx response so callers surface a real error state instead of an
 * `<img>` that silently fails to load.
 */
export async function fetchBlob(key: string): Promise<Blob> {
  const res = await fetch(buildApiUrl(`/blobs/${key}`, { baseUrl: REST_API_BASE }), {
    cache: "no-store",
  });
  if (!res.ok) {
    throw await decodeApiError(res);
  }
  return res.blob();
}

/**
 * URL for a managed result blob by its key (`GET /api/v1/blobs/{key}`), for use
 * directly as an `<img src>` (Library thumbnails, Activity result previews).
 * Use `fetchBlob` instead when you need the bytes (e.g. to reopen as a File).
 */
export function blobUrl(key: string): string {
  return buildApiUrl(`/blobs/${key}`, { baseUrl: REST_API_BASE });
}

/** URL for a scenario REST route under the resolved API suffix. */
export function restApiUrl(path: string): string {
  return buildApiUrl(path, { baseUrl: REST_API_BASE });
}

export { fromJson, PROTO_READ_OPTIONS };
export type { ErrorEnvelope, JsonValue };
