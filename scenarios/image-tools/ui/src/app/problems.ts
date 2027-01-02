import { Code, ConnectError } from "@connectrpc/connect";

// A policy refusal must never turn into a retry loop or an offer to buy access.
const problems = {
  canceled: ["Canceled", "The request stopped.", false],
  connection: ["Connection lost", "Check the connection to this computer, then try again.", true],
  timeout: ["No reply yet", "Check Activity before starting the same work again.", true],
  access: ["Access needed", "Open Tarazed from a device with access to this library.", false],
  refused: ["This action is restricted", "Check the rules for this picture or ask the owner.", false],
  household: ["Household license", "Choose your license file or keep editing one photo at a time.", false],
  limit: ["Spending limit", "Check the spending limit or choose a local tool.", false],
  busy: ["Too many requests", "Give this computer a moment, then try again.", true],
  missing: ["No longer available", "Return to the library and choose another item.", false],
  conflict: ["Something changed", "Check the latest version before trying again.", false],
  input: ["Check your choices", "Review the file and settings, then try again.", false],
  size: ["File too large", "Choose a smaller file.", false],
  space: ["Space is tight", "Free up some storage on this computer, then try again.", false],
  unavailable: ["Service unavailable", "Check that the service is running on this computer.", true],
  response: ["Incomplete reply", "Refresh to read the latest information from this computer.", true],
  unknown: ["Something went wrong.", "Try again", false],
} as const;
type Kind = keyof typeof problems;
const byStatus: Record<number, Kind> = {
  400: "input", 401: "access", 402: "limit", 403: "refused", 404: "missing", 408: "timeout",
  409: "conflict", 410: "missing", 412: "conflict", 413: "size", 415: "input", 422: "input",
  429: "busy", 502: "connection", 503: "unavailable", 504: "timeout", 507: "space",
};
const byCode: Record<string, Kind> = {
  invalid_request: "input", unauthenticated: "access", forbidden: "refused", conflict: "conflict",
  not_found: "missing", rate_limited: "busy", unavailable: "unavailable", invalid_response: "response",
  spend_limit: "limit", model_missing: "missing", network: "connection", timeout: "timeout",
};
const byRPC: Partial<Record<Code, Kind>> = {
  [Code.Canceled]: "canceled", [Code.InvalidArgument]: "input", [Code.DeadlineExceeded]: "timeout",
  [Code.NotFound]: "missing", [Code.PermissionDenied]: "refused", [Code.FailedPrecondition]: "conflict",
  [Code.Aborted]: "conflict", [Code.AlreadyExists]: "conflict", [Code.Unavailable]: "unavailable",
  [Code.Unauthenticated]: "access", [Code.ResourceExhausted]: "busy", [Code.DataLoss]: "response",
};

function classify(error: unknown): Kind {
  if (!error || typeof error !== "object") return "unknown";
  if (error instanceof ConnectError) {
    const code = error.metadata.get("Image-Tools-Error");
    if (code === "spend_limit" || code === "model_missing") return byCode[code] ?? "unknown";
    return byRPC[error.code] ?? "unknown";
  }
  if ("name" in error) {
    if (error.name === "AbortError") return "canceled";
    if (error.name === "TimeoutError") return "timeout";
    if (error.name === "PhotoLibraryResponseError") return "response";
  }
  if ("code" in error && error.code === "household_license_required") return "household";
  if ("code" in error && error.code === "model_missing") return "missing";
  if ("status" in error && typeof error.status === "number" && Object.prototype.hasOwnProperty.call(byStatus, error.status)) {
    return byStatus[error.status] ?? "unknown";
  }
  if ("code" in error && typeof error.code === "string" && Object.prototype.hasOwnProperty.call(byCode, error.code)) {
    return byCode[error.code] ?? "unknown";
  }
  if (error instanceof TypeError && /fetch|network|load failed/i.test(error.message)) return "connection";
  return "unknown";
}

function readable(error: unknown, kind: Kind) {
  if (["canceled", "response", "timeout", "connection"].includes(kind)) return "";
  const text = error instanceof ConnectError ? error.rawMessage
    : error instanceof Error ? error.message : typeof error === "string" ? error : "";
  if (/^(?:unexpected \d+ response|\s*[<{[])|(?:https?:\/\/|[\\/]home\/|[\\/]Users\/|traceback|bearer\s)/i.test(text)) return "";
  return text.trim().slice(0, 360);
}

export function explainError(error: unknown) {
  const kind = classify(error);
  const [title, fallback, retryable] = problems[kind];
  const message = readable(error, kind) || fallback;
  return { kind, title, message, retryable };
}
