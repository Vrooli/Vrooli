import { newCorrelationId } from "./requestId";
// DOC: docs/internal/ERROR_SEMANTICS.md#structured-error-type-typescript
import { beaconClientFailure, postClientFailure } from "../api/clientFailures";
import { Code, ConnectError } from "@connectrpc/connect";
import { create, fromJson, toJson, type JsonValue } from "@bufbuild/protobuf";
import {
  ClientFailureReportSchema,
  type ClientFailureReport,
  type ErrorEnvelope,
} from "@vrooli/proto-types/web-console/v1/errors/errors_pb";

/** Required labels for React Query failures; query operations are replay-safe reads. */
export interface ReactQueryFailureMeta extends Record<string, unknown> {
  operation: string;
  context?: Record<string, string | number | boolean>;
  retrySafeWhenUnclassified?: boolean;
}

declare module "@tanstack/react-query" {
  interface Register {
    queryMeta: ReactQueryFailureMeta;
    mutationMeta: ReactQueryFailureMeta;
  }
}

// Categories are an open wire vocabulary: the API catalog owns the supported
// set, so clients can preserve new catalog values without copying that list.
export type ErrorCategory = ErrorEnvelope["category"];

// Match ClientFailureReport.category in web-console/v1/errors/errors.proto.
// New catalog categories remain valid without a browser release.
function normalizeCategory(value: unknown): ErrorCategory {
  return typeof value === "string" && /^[a-z][a-z0-9_]{0,31}$/.test(value)
    ? value : "internal";
}

/** API error response shape from the backend. */
export type APIErrorBody = Partial<ErrorEnvelope> & {
  error?: string;
  upgrade_path?: string;
};

/**
 * An API error with structured fields for programmatic handling.
 * UI components can inspect `code`, `category`, and `recovery` to
 * choose the right recovery action instead of just showing a message.
 */
export class APIError extends Error {
  readonly code: string;
  readonly category: ErrorCategory;
  readonly recovery: string;
  readonly retry: boolean;
  readonly status: number;
  readonly upgradePath: string;
  readonly requestId: string;
  readonly details: Readonly<Record<string, string>>;

  constructor(status: number, body: APIErrorBody, requestId = "") {
    super(body.error || body.message || "Request failed");
    this.name = "APIError";
    this.status = status;
    this.code = body.code ?? "unknown";
    this.category = normalizeCategory(body.category);
    this.recovery = body.recovery ?? "";
    this.retry = body.retry ?? false;
    this.details = body.details ?? {};
    this.upgradePath = body.upgrade_path ?? this.details.upgrade_path ?? "";
    this.requestId = requestId;
  }
}

export function unstructuredHTTPError(message: string, headers?: Headers): APIErrorBody {
  const retry = headers?.get("X-Web-Console-Retry");
  const category = headers?.get("X-Web-Console-Error-Category");
  return {
    error: message,
    code: headers?.get("X-Web-Console-Error-Code") || "http_error",
    category: normalizeCategory(category),
    recovery: headers?.get("X-Web-Console-Recovery") || "Share the request reference with server logs",
    retry: retry === "true",
  };
}

/**
 * Extract structured errors from REST responses and fetch-based Connect
 * proxies. Catalog headers are authoritative; differing protocol codes
 * remain available in details.
 */
export async function extractAPIError(res: Response, fallback: string): Promise<APIError> {
  const requestId = res.headers.get("X-Request-ID") ?? "";
  const headerCode = res.headers.get("X-Web-Console-Error-Code");
  const headerCategory = res.headers.get("X-Web-Console-Error-Category");
  const headerRetry = res.headers.get("X-Web-Console-Retry");
  const headerRecovery = res.headers.get("X-Web-Console-Recovery");
  const desktopErrorCode = res.headers.get("X-Desktop-Error-Code");
  const operationId = res.headers.get("X-Web-Console-Operation-ID");
  try {
    const body = (await res.json()) as APIErrorBody;
    const message = body.error || body.message || (body.code ? fallback : undefined);
    if (message) {
      return new APIError(res.status, {
        ...body,
        error: message,
        code: headerCode || body.code,
        category: headerCategory ?? body.category,
        recovery: headerRecovery || body.recovery,
        retry: headerRetry === null ? body.retry : headerRetry === "true",
        details: {
          ...body.details,
          ...(desktopErrorCode ? { desktop_error_code: desktopErrorCode } : {}),
          ...(headerCode && body.code && body.code !== headerCode ? { connect_code: body.code } : {}),
          ...(operationId ? { operation_id: operationId } : {}),
        },
      }, requestId);
    }
  } catch {
    // Response body was not JSON — use fallback
  }
  // Keep the status in structured diagnostics, separate from the user-facing sentence.
  return new APIError(res.status, unstructuredHTTPError(fallback, res.headers), requestId);
}

/** Normalize any failed HTTP response to the shared structured error type. */
export async function requireSuccessfulResponse(response: Response, fallback: string): Promise<Response> {
  if (!response.ok) throw await extractAPIError(response, fallback);
  return response;
}

/**
 * Structured error info for display. Produced by `toErrorInfo` and
 * consumed by error display components (ErrorBanner, useSessionManager).
 */
export interface ErrorInfo {
  message: string;
  status?: number;
  code?: string;
  category?: ErrorCategory;
  recovery?: string;
  retry?: boolean;
  upgradePath?: string;
  requestId?: string;
  operationId?: string;
}

export interface ActionFailureNotice {
  operation: string;
  error: ErrorInfo;
  retry?: () => void;
}

export const ACTION_FAILURE_NOTICE_EVENT = "web-console:action-failure-notice";
const FAILURE_REPORTING = {
  outboxPrefix: "web-console:action-failure:v1:",
  maxOutboxItems: 500,
  requestTimeoutMs: 5_000,
  retryBaseDelayMs: 5_000,
  retryMaxDelayMs: 60_000,
} as const;

interface QueuedClientFailure {
  queued_at: number;
  report: ClientFailureReport;
}

export interface ActionFailureReportingOptions {
  /** Mark unclassified transport failures retryable when the action has its
   *  own replay-safety contract. Catalogued server decisions remain authoritative.
   */
  retrySafeWhenUnclassified?: boolean;
  /**
   * Queue a browser report even when a request ID exists. Use when the
   * observed failure is not guaranteed to have produced a server failure log
   * (for example, a WebSocket closing after its successful HTTP upgrade).
   */
  ensureClientReport?: boolean;
}

let failureOutboxFlushInProgress = false;
let failureOutboxInitialized = false;
let failureOutboxRetryAttempt = 0;
let failureOutboxRetryTimer: number | null = null;

/** Start delivery of failures captured before this page was last closed. */
export function initializeActionFailureReporting(): void {
  if (typeof window === "undefined" || failureOutboxInitialized) return;
  failureOutboxInitialized = true;
  window.addEventListener("online", () => {
    clearFailureOutboxRetry();
    failureOutboxRetryAttempt = 0;
    void flushClientFailureOutbox();
  });
  window.addEventListener("pagehide", sendQueuedFailuresOnPageHide);
  void flushClientFailureOutbox();
}

/**
 * Convert an unknown caught error into a plain object with message,
 * recovery hint, and retry flag. Extracts structured fields from
 * APIError; falls back to generic message for other error types.
 */
export function toErrorInfo(err: unknown): ErrorInfo {
  const value = typeof err === "object" && err !== null ? err as Record<string, unknown> : undefined;
  const message = err instanceof Error
    ? err.message
    : typeof value?.message === "string" ? value.message : "Unknown error";
  if (err instanceof APIError) {
    return {
      message, code: err.code, category: err.category,
      status: err.status,
      recovery: err.recovery || undefined, retry: err.retry,
      upgradePath: err.upgradePath || undefined, requestId: err.requestId || undefined,
      operationId: err.details.operation_id || undefined,
    };
  }
  if (err instanceof ConnectError) {
    const metadata = err.metadata;
    const explicitRetry = metadata.get("X-Web-Console-Retry");
    const code = metadata.get("X-Web-Console-Error-Code") || connectErrorCode(err.code);
    const category = metadata.get("X-Web-Console-Error-Category") || connectErrorCategory(err.code);
    const recovery = metadata.get("X-Web-Console-Recovery") || undefined;
    return {
      message: err.rawMessage || message,
      code,
      category: normalizeCategory(category),
      recovery,
      retry: explicitRetry === "true",
      requestId: metadata.get("X-Request-ID") || undefined,
      operationId: metadata.get("X-Web-Console-Operation-ID") || undefined,
    };
  }
  // Some non-Connect clients (OAuth and desktop auth in particular) throw
  // their own error classes. Preserve the same fields when they expose them.
  if (value) {
    return {
      message,
      status: typeof value.status === "number" ? value.status : undefined,
      code: typeof value.code === "string" ? value.code : "unknown_error",
      category: normalizeCategory(value.category),
      recovery: typeof value.recovery === "string" ? value.recovery : undefined,
      retry: typeof value.retry === "boolean" ? value.retry : false,
      requestId: typeof value.requestId === "string" ? value.requestId : undefined,
      operationId: typeof value.operationId === "string" ? value.operationId : undefined,
    };
  }
  return { message, code: "unknown_error", category: "internal", retry: false };
}

/** Apply the owning action's replay-safety declaration to a normalized error. */
export function toActionErrorInfo(
  cause: unknown,
  reporting: Pick<ActionFailureReportingOptions, "retrySafeWhenUnclassified"> = {},
): ErrorInfo {
  const error = toErrorInfo(cause);
  if (reporting.retrySafeWhenUnclassified && error.code === "unknown_error") error.retry = true;
  return error;
}

/** React Query query functions are reads, so an unclassified failure is safe to refetch. */
export function toQueryErrorInfo(cause: unknown): ErrorInfo {
  return toActionErrorInfo(cause, { retrySafeWhenUnclassified: true });
}

export function errorReference(error: ErrorInfo): string | undefined {
  // Machine categories and Connect status names are useful in logs, but are
  // not operator-facing recovery guidance. In particular, exposing
  // "code unavailable · dependency" in a workspace banner repeats an
  // implementation label without telling the operator what to do.
  const parts = [
    error.requestId ? `request ${error.requestId}` : "",
    error.operationId ? `operation ${error.operationId}` : "",
  ].filter(Boolean);
  return parts.length ? parts.join(" · ") : undefined;
}

/** Emit a compact, consistent browser log for an action failure. Detailed
 *  causes stay on the API log when the request reached the server. */
export function logActionFailure(
  operation: string,
  cause: unknown,
  context: Record<string, string | number | boolean> = {},
  reporting: ActionFailureReportingOptions = {},
): ErrorInfo {
  const error = toActionErrorInfo(cause, reporting);
  const region = safeRegion(context.region);
  const operationId = error.operationId || (typeof context.operation_id === "string" ? context.operation_id : undefined);
  const resourceId = context.resource_id ?? context.session_id ?? context.role_id ?? context.group_id ?? context.target_id ?? context.agent_id ?? context.profile_id;
  const reportOperation = operation || "web_console.action.unclassified";
  const reportStatus = error.status !== undefined && Number.isInteger(error.status) && error.status >= 100 && error.status <= 599
    ? error.status
    : undefined;
  const report = create(ClientFailureReportSchema, {
    eventId: newCorrelationId(),
    operation: reportOperation,
    code: error.code ?? "unknown_error",
    category: normalizeCategory(error.category),
    retry: error.retry ?? false,
    ...(reportStatus !== undefined ? { status: reportStatus } : {}),
    ...(error.requestId ? { requestId: error.requestId } : {}),
    ...(operationId ? { operationId } : {}),
    ...(typeof resourceId === "string" ? { resourceId } : {}),
  });
  console.error(JSON.stringify({
    ...(report.resourceId ? { resource_id: report.resourceId } : {}),
    ...(region ? { region } : {}),
    ...(context.operation_metadata_missing === true || !operation ? { operation_metadata_missing: true } : {}),
    event: "web_console_action_failure",
    event_id: report.eventId,
    operation: report.operation,
    failure_message: safeFailureMessage(error, report.status),
    status: report.status,
    code: report.code,
    category: report.category,
    retry: report.retry ?? false,
    request_id: report.requestId,
    operation_id: report.operationId,
  }));
  if (!report.requestId || reporting.ensureClientReport) enqueueClientFailure(report);
  return error;
}

export interface FailureSequenceReporter {
  report(cause: unknown, context?: Record<string, string | number | boolean>): ErrorInfo | undefined;
  reset(): void;
}

/** Report the first failure in a sequence until a successful operation resets it. */
export function createFailureSequenceReporter(
  operation: string,
  reporting: ActionFailureReportingOptions = {},
): FailureSequenceReporter {
  let reported = false;
  return {
    report(cause, context = {}) {
      if (reported) return undefined;
      reported = true;
      return logActionFailure(operation, cause, context, reporting);
    },
    reset() {
      reported = false;
    },
  };
}

/** Derive a stable log summary from the structured contract, never raw error text. */
function safeFailureMessage(error: ErrorInfo, status?: number): string {
  if (status !== undefined) {
    const httpStatus = String(status);
    if (status === 401 || status === 403) return `Authorization failed (HTTP ${httpStatus})`;
    if (status === 408 || status === 504) return `Request timed out (HTTP ${httpStatus})`;
    if (status >= 500) return `Service request failed (HTTP ${httpStatus})`;
    if (status >= 400) return `Request was rejected (HTTP ${httpStatus})`;
    return `Request failed (HTTP ${httpStatus})`;
  }

  switch (error.category) {
    case "validation": return "Request validation failed";
    case "authorization": return "Authorization failed";
    case "resource_limit": return "Resource limit reached";
    case "dependency": return "Dependency request failed";
    default: return "Request failed";
  }
}

function safeRegion(value: string | number | boolean | undefined): string | undefined {
  return typeof value === "string" && /^[A-Za-z][A-Za-z0-9_.:-]{0,63}$/.test(value)
    ? value
    : undefined;
}

function enqueueClientFailure(report: ClientFailureReport): void {
  if (typeof window === "undefined") return;
  try {
    const key = `${FAILURE_REPORTING.outboxPrefix}${report.eventId}`;
    const queued: QueuedClientFailure = { queued_at: Date.now(), report };
    window.localStorage.setItem(key, JSON.stringify({
      queued_at: queued.queued_at,
      report: toJson(ClientFailureReportSchema, report, { useProtoFieldName: true }),
    }));
    trimClientFailureOutbox();
    void flushClientFailureOutbox();
  } catch {
    // Browser storage can be disabled or full. The console record remains as a
    // fallback; failure reporting must never break the action or its UI.
  }
}

function readQueuedClientFailure(key: string): QueuedClientFailure | null {
  try {
    const value = window.localStorage.getItem(key);
    if (!value) return null;
    const parsed: unknown = JSON.parse(value);
    if (typeof parsed !== "object" || parsed === null) return null;
    const queued = parsed as { queued_at?: unknown; report?: unknown };
    if (typeof queued.queued_at !== "number") return null;
    const report = fromJson(ClientFailureReportSchema, queued.report as JsonValue);
    return { queued_at: queued.queued_at, report };
  } catch {
    return null;
  }
}

function clientFailureOutbox(): Array<{ key: string; queued: QueuedClientFailure }> {
  const items: Array<{ key: string; queued: QueuedClientFailure }> = [];
  try {
    const keys = Array.from({ length: window.localStorage.length }, (_value, index) => window.localStorage.key(index))
      .filter((key): key is string => Boolean(key?.startsWith(FAILURE_REPORTING.outboxPrefix)));
    for (const key of keys) {
      const queued = readQueuedClientFailure(key);
      if (queued) items.push({ key, queued });
      else {
        window.localStorage.removeItem(key);
        console.error(JSON.stringify({ event: "web_console_failure_outbox_record_invalid" }));
      }
    }
  } catch {
    return [];
  }
  return items.sort((left, right) => left.queued.queued_at - right.queued.queued_at);
}

function trimClientFailureOutbox(): void {
  const items = clientFailureOutbox();
  for (const item of items.slice(0, Math.max(0, items.length - FAILURE_REPORTING.maxOutboxItems))) {
    window.localStorage.removeItem(item.key);
  }
}

async function flushClientFailureOutbox(): Promise<void> {
  if (typeof window === "undefined" || failureOutboxFlushInProgress || !navigator.onLine) return;
  clearFailureOutboxRetry();
  failureOutboxFlushInProgress = true;
  try {
    let next = clientFailureOutbox()[0];
    while (next) {
      const { key, queued } = next;
      const controller = new AbortController();
      const timeout = window.setTimeout(() => { controller.abort(); }, FAILURE_REPORTING.requestTimeoutMs);
      try {
        const response = await postClientFailure(queued.report, controller.signal);
        if (response.status === 204) {
          window.localStorage.removeItem(key);
          failureOutboxRetryAttempt = 0;
        } else if (isRetryableFailureReportStatus(response.status)) {
          scheduleFailureOutboxRetry();
          break;
        } else {
          // The report is immutable. A permanent rejection or unexpected
          // response cannot be repaired by retrying it, and must not block
          // later events in the FIFO outbox.
          const rejection = await extractAPIError(response, "Failure report rejected");
          console.error(JSON.stringify({
            event: "web_console_failure_report_rejected",
            event_id: queued.report.eventId,
            operation: queued.report.operation,
            report_status: response.status,
            report_code: rejection.code,
            report_category: rejection.category,
            report_retry: rejection.retry,
            request_id: rejection.requestId || undefined,
          }));
          window.localStorage.removeItem(key);
        }
      } catch {
        // Retain the event and retry on the next action, online event, or page
        // load. Never recurse through logActionFailure from the reporter.
        scheduleFailureOutboxRetry();
        break;
      } finally {
        window.clearTimeout(timeout);
      }
      next = clientFailureOutbox()[0];
    }
  } finally {
    failureOutboxFlushInProgress = false;
  }
}

function isRetryableFailureReportStatus(status: number): boolean {
  return status === 408 || status === 425 || status === 429 || status >= 500;
}

function scheduleFailureOutboxRetry(): void {
  if (failureOutboxRetryTimer !== null) return;
  const delay = Math.min(
    FAILURE_REPORTING.retryBaseDelayMs * (2 ** Math.min(failureOutboxRetryAttempt, 4)),
    FAILURE_REPORTING.retryMaxDelayMs,
  );
  failureOutboxRetryAttempt += 1;
  failureOutboxRetryTimer = window.setTimeout(() => {
    failureOutboxRetryTimer = null;
    void flushClientFailureOutbox();
  }, delay);
}

function clearFailureOutboxRetry(): void {
  if (failureOutboxRetryTimer === null) return;
  window.clearTimeout(failureOutboxRetryTimer);
  failureOutboxRetryTimer = null;
}

function sendQueuedFailuresOnPageHide(): void {
  if (typeof navigator.sendBeacon !== "function") return;
  for (const { queued } of clientFailureOutbox()) {
    try {
      if (!beaconClientFailure(queued.report)) return;
    } catch {
      // The persisted local outbox remains for a later foreground retry.
      return;
    }
  }
}

/** Query and mutation cache failures are always reported. Missing operation
 *  metadata gets a visible fallback so an unlabeled action cannot disappear. */
export function reportFailureMeta(
  cause: unknown,
  meta: Readonly<ReactQueryFailureMeta> | undefined,
  kind: "query" | "mutation",
): void {
  const declaredOperation = meta?.operation || undefined;
  const operation = declaredOperation ?? `react_query.${kind}.unclassified`;
  const context = meta?.context;
  const safeContext = context
    ? Object.fromEntries(Object.entries(context).filter((entry): entry is [string, string | number | boolean] =>
      ["string", "number", "boolean"].includes(typeof entry[1]),
    ))
    : {};
  logActionFailure(operation, cause, {
    ...safeContext,
    ...(declaredOperation ? {} : { operation_metadata_missing: true }),
  }, {
    retrySafeWhenUnclassified: kind === "query" || meta?.retrySafeWhenUnclassified === true,
  });
}

/** Report a workspace action failure and offer retry only when the action is replay-safe. */
export function publishActionFailureNotice(
  operation: string,
  cause: unknown,
  context: Record<string, string | number | boolean>,
  retry?: () => Promise<unknown>,
): void {
  // Supplying a callback declares that this action can be replayed safely if
  // the failure is unclassified. Catalogued retry decisions remain authoritative.
  const error = logActionFailure(operation, cause, context, {
    retrySafeWhenUnclassified: retry !== undefined,
  });
  const retryAction = retry && error.retry ? () => {
    void retry().catch((nextCause: unknown) => {
      publishActionFailureNotice(operation, nextCause, context, retry);
    });
  } : undefined;
  dispatchReportedActionFailureNotice(operation, error, retryAction);
}

/** Show a failure already recorded by shared infrastructure without logging it twice. */
export function dispatchReportedActionFailureNotice(
  operation: string,
  error: ErrorInfo,
  retry?: () => void,
): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent<ActionFailureNotice>(ACTION_FAILURE_NOTICE_EVENT, {
      detail: { operation, error, ...(retry ? { retry } : {}) },
    }));
  }
}

/** Stop serial submissions when the shared connection or login fails.
 * Catalogued provider failures remain scoped to the individual operation. */
export function interruptsBatch(cause: unknown): boolean {
  if (!(cause instanceof ConnectError)) return false;
  if (cause.code === Code.Unauthenticated) return true;
  if (cause.metadata.has("X-Web-Console-Error-Code")) return false;
  // Connect wraps a browser fetch rejection as Unknown with its original cause.
  return (cause.code === Code.Unknown && cause.cause instanceof TypeError) ||
    cause.code === Code.Unavailable || cause.code === Code.DeadlineExceeded ||
    cause.code === Code.Canceled || cause.code === Code.ResourceExhausted;
}

function connectErrorCode(code: Code): string {
  return Code[code].toLowerCase() || "unknown";
}

function connectErrorCategory(code: Code): NonNullable<ErrorInfo["category"]> {
  switch (code) {
    case Code.ResourceExhausted: return "resource_limit";
    case Code.Unavailable:
    case Code.Canceled:
    case Code.DeadlineExceeded: return "dependency";
    case Code.InvalidArgument:
    case Code.NotFound:
    case Code.AlreadyExists:
    case Code.Aborted:
    case Code.FailedPrecondition:
    case Code.OutOfRange: return "validation";
    case Code.PermissionDenied:
    case Code.Unauthenticated: return "authorization";
    default: return "internal";
  }
}
