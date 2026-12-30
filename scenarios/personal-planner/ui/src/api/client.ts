import {
  create,
  fromJsonString,
} from "@bufbuild/protobuf";
import { resolveApiBase, createScenarioConnectTransport } from "@vrooli/api-base";
import {
  ErrorEnvelopeSchema,
  type ErrorEnvelope,
} from "@vrooli/proto-types/personal-planner/v1/shared/errors_pb";

export const API_BASE = resolveApiBase();
const PROTO_READ_OPTIONS = { ignoreUnknownFields: true } as const;
export const WORKSPACE_RECHECK_EVENT = "personal-planner:workspace-recheck";

let workspaceBinding: string | null | undefined;
let workspaceRequests: AbortController | undefined;
let activeWrites = 0;

/** Whether an HTTP write is in flight; live refreshes wait for it to settle. */
export function hasActiveWrites(): boolean {
  return activeWrites > 0;
}

/** The workspace requests are currently bound to (null locked, undefined standalone). */
export function activeWorkspace(): string | null | undefined {
  return workspaceBinding;
}

function isWriteRequest(input: RequestInfo | URL, init?: RequestInit): boolean {
  const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
  return method !== "GET" && method !== "HEAD" && method !== "OPTIONS";
}

/** Bind requests to the workspace currently displayed by the browser gate. */
export function bindWorkspace(workspace: string | null): void {
  if (workspaceBinding === workspace) return;
  workspaceRequests?.abort();
  workspaceBinding = workspace;
  workspaceRequests = workspace ? new AbortController() : undefined;
}

export async function plannerFetch(...args: Parameters<typeof fetch>): Promise<Response> {
  const workspace = workspaceBinding;
  if (workspace === null) throw makeApiError("unauthenticated", "workspace is locked", 401);
  const [input, init] = args;
  const write = isWriteRequest(input, init);
  if (write) activeWrites += 1;
  try {
    // Standalone callers set their own credentials. Production App always
    // installs the binding before it mounts any private routes.
    if (!workspace) return await fetch(...args);

    const original = input instanceof Request ? input : undefined;
    const headers = new Headers(init?.headers ?? original?.headers);
    headers.set("X-Personal-Planner-Workspace", workspace);
    const response = await fetch(input, { ...init, headers, cache: "no-store", credentials: "same-origin",
      signal: combineAbortSignals(workspaceRequests?.signal, init?.signal ?? original?.signal),
    });
    if (response.status === 401 && workspaceBinding === workspace) {
      window.dispatchEvent(new Event(WORKSPACE_RECHECK_EVENT));
    }
    return response;
  } finally {
    if (write) activeWrites -= 1;
  }
}

export const transport = createScenarioConnectTransport({ baseUrl: API_BASE, fetch: plannerFetch });

function combineAbortSignals(workspace: AbortSignal | undefined, request: AbortSignal | null | undefined) {
  if (!workspace || !request) return workspace ?? request;
  // Older TV WebViews omit AbortSignal.any. In that case keep Connect's
  // cancellation and let the workspace-specific cache discard late replies.
  return typeof AbortSignal.any === "function" ? AbortSignal.any([workspace, request]) : request;
}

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
    envelope = fromJsonString(ErrorEnvelopeSchema, await res.text(), PROTO_READ_OPTIONS);
  } catch {
    envelope = create(ErrorEnvelopeSchema, {
      code: "internal",
      message: `unexpected ${res.status} response (no envelope)`,
    });
  }
  return new ApiError(envelope, res.status);
}

export { PROTO_READ_OPTIONS };
