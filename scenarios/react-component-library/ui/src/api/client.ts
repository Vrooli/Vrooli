import { create, fromJson, type JsonValue } from "@bufbuild/protobuf";
import { resolveApiBase, buildApiUrl, createScenarioConnectTransport } from "@vrooli/api-base";
import {
  ErrorEnvelopeSchema,
  type ErrorEnvelope,
} from "@vrooli/proto-types/react-component-library/v1/errors/errors_pb";

export const API_BASE = resolveApiBase();
const REST_API_BASE = resolveApiBase({ appendSuffix: true });
const PROTO_READ_OPTIONS = { ignoreUnknownFields: true } as const;
export const API_TIMEOUT_MS = 5_000;

/** Deadline for services whose work is genuinely expensive rather than merely
 * slow. Catalog coverage runs the whole gate corpus; at five seconds it could
 * never succeed, so the page reported "unavailable" against a healthy API. */
export const SLOW_API_TIMEOUT_MS = 60_000;

/** A component draft check compiles stories and the preview harness, and a
 * publish repeats the check before swapping files. Both legitimately outlast
 * the interactive deadline, so authoring gets its own longer bound instead of
 * inheriting five seconds and reporting a timeout against a healthy API. */
export const AUTHORING_TIMEOUT_MS = 180_000;

/** A component test queues behind the API's one browser and then visits every
 * story, so a run may wait far past the authoring deadline and still be healthy.
 * Matches the API's own response window (its server WriteTimeout) and the UI
 * server's proxy (ui/server.js), so the client never calls a queued run failed
 * before the server would. */
export const COMPONENT_TEST_TIMEOUT_MS = 12 * 60_000;

/** All Connect requests share a bounded lifetime so a dead API becomes an
 * actionable error state instead of an infinite loading state. The bound is a
 * parameter because it is a floor on responsiveness, not a statement about how
 * long any particular call may legitimately take. */
export function createBoundedFetch(timeoutMs: number) {
  return async function boundedFetchWithDeadline(
    input: RequestInfo | URL,
    init: RequestInit = {},
  ): Promise<Response> {
    const controller = new AbortController();
    const timer = globalThis.setTimeout(() => controller.abort(), timeoutMs);
    const callerSignal = init.signal;
    const abort = () => controller.abort();
    callerSignal?.addEventListener("abort", abort, { once: true });
    try {
      return await fetch(input, { ...init, signal: controller.signal });
    } catch (error) {
      if (controller.signal.aborted && !callerSignal?.aborted) {
        throw makeApiError(
          "timeout",
          `API request exceeded the ${Math.round(timeoutMs / 1000)} second deadline`,
          408,
        );
      }
      throw error;
    } finally {
      globalThis.clearTimeout(timer);
      callerSignal?.removeEventListener("abort", abort);
    }
  };
}

export const boundedFetch = createBoundedFetch(API_TIMEOUT_MS);

export const transport = createScenarioConnectTransport({ baseUrl: API_BASE, fetch: boundedFetch });

/** Transport for the catalog corpus reports. Kept separate so raising their
 * deadline never relaxes the bound every other surface relies on. */
export const slowTransport = createScenarioConnectTransport({
  baseUrl: API_BASE,
  fetch: createBoundedFetch(SLOW_API_TIMEOUT_MS),
});

/** Transport for component authoring (begin draft, save, check, publish).
 * Writes are still optimistic-concurrency guarded; this only removes the
 * interactive deadline from work that compiles a bundle. */
export const authoringTransport = createScenarioConnectTransport({
  baseUrl: API_BASE,
  fetch: createBoundedFetch(AUTHORING_TIMEOUT_MS),
});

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

export async function uploadFile(path: string, formData: FormData): Promise<Response> {
  return boundedFetch(buildApiUrl(path, { baseUrl: REST_API_BASE }), {
    method: "POST",
    body: formData,
    cache: "no-store",
  });
}

export { fromJson, PROTO_READ_OPTIONS };
export type { ErrorEnvelope, JsonValue };
