import { describe, it, expect, vi, beforeEach } from "vitest";
import { apiBaseMock } from "../test-utils";

// Mock api-base before importing api module
vi.mock("@vrooli/api-base", () => apiBaseMock());

// [REQ:P0-002a] PTY Session Backend - API client
// [REQ:P0-004a] api-base HTTP Integration
describe("api module", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  // Session CRUD + APIError-shape tests previously lived here but exercised
  // a fake REST surface (mocked globalThis.fetch). The real implementation
  // is Connect-RPC; behavior is covered by component/hook tests against
  // ../api/sessions. The error envelope is now ConnectError, not APIError.

  // [REQ:P0-004b] api-base WebSocket Integration
  it("buildSessionWsUrl constructs correct WebSocket URL", async () => {
    const { buildSessionWsUrl } = await import("../api/sessions");
    const url = buildSessionWsUrl("session-abc");

    expect(url).toContain("/sessions/session-abc/ws");
    expect(url).toMatch(/^ws/);
  });

  // File-preview resolve/text/blob now live in the dedicated file_preview
  // domain (src/api/filePreview.ts); they are covered by
  // src/api/__tests__/filePreview.test.ts and the file-preview component tests.
});

describe("toErrorInfo", () => {
  it("extracts fields from APIError", async () => {
    const { APIError, toErrorInfo } = await import("../lib/errors");
    const err = new APIError(429, {
      error: "Limit reached",
      code: "session_limit_reached",
      category: "resource_limit",
      recovery: "Close a session",
      retry: true,
    });
    const info = toErrorInfo(err);
    expect(info.message).toBe("Limit reached");
    expect(info.recovery).toBe("Close a session");
    expect(info.retry).toBe(true);
  });

  it("normalizes a malformed JSON category to the internal category", async () => {
    const { extractAPIError } = await import("../lib/errors");
    const error = await extractAPIError({
      status: 422,
      headers: new Headers(),
      json: () => Promise.resolve({ message: "Request rejected", category: "credential-dump" }),
    } as Response, "request failed");

    expect(error.category).toBe("internal");
  });

  it("defaults plain Error to no retry", async () => {
    const { toErrorInfo } = await import("../lib/errors");
    const info = toErrorInfo(new Error("network failed"));
    expect(info.message).toBe("network failed");
    expect(info.recovery).toBeUndefined();
    expect(info.retry).toBe(false);
  });

  it("preserves message and classification from a structured local failure", async () => {
    const { toErrorInfo } = await import("../lib/errors");
    const info = toErrorInfo({
      message: "Terminal send failed",
      code: "dependency_unavailable",
      category: "dependency",
      retry: false,
    });

    expect(info).toMatchObject({
      message: "Terminal send failed",
      code: "dependency_unavailable",
      category: "dependency",
      retry: false,
    });
  });

  it("handles non-Error values", async () => {
    const { toErrorInfo } = await import("../lib/errors");
    const info = toErrorInfo("string error");
    expect(info.message).toBe("Unknown error");
  });

  it("preserves the no-retry default for APIError", async () => {
    const { APIError, toErrorInfo } = await import("../lib/errors");
    const err = new APIError(400, {
      error: "Bad input",
      code: "invalid_body",
    });
    const info = toErrorInfo(err);
    expect(info.message).toBe("Bad input");
    expect(info.recovery).toBeUndefined();
    expect(info.retry).toBe(false);
  });
});

describe("browser failure reporting", () => {
  it("labels React Query failures that omit operation metadata", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });
    try {
      const { reportFailureMeta } = await import("../lib/errors");
      reportFailureMeta(new Error("private detail"), undefined, "mutation");
      const log = JSON.parse(String(consoleError.mock.calls[0]?.[0])) as Record<string, unknown>;
      expect(log).toMatchObject({
        operation: "react_query.mutation.unclassified",
        operation_metadata_missing: true,
      });
      expect(JSON.stringify(log)).not.toContain("private detail");
    } finally {
      consoleError.mockRestore();
    }
  });

  it("logs status and a safe message summary without copying arbitrary error or context values", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });
    try {
      const { APIError, logActionFailure } = await import("../lib/errors");
      logActionFailure(
        "sessions.delete",
        new APIError(503, { message: "Bearer private-token password=hunter2", code: "unavailable" }, "request-safe"),
        { api_key: "do-not-log", session_id: "session-42", region: "workspace.sessions" },
      );

      const log = JSON.parse(String(consoleError.mock.calls[0]?.[0])) as Record<string, unknown>;
      expect(log).toMatchObject({ status: 503, failure_message: "Service request failed (HTTP 503)", resource_id: "session-42", region: "workspace.sessions" });
      expect(JSON.stringify(log)).not.toContain("private-token");
      expect(JSON.stringify(log)).not.toContain("hunter2");
      expect(JSON.stringify(log)).not.toContain("do-not-log");

      logActionFailure("sessions.list", new Error("Bearer second-private-token password=second-secret"));
      const transportLog = JSON.parse(String(consoleError.mock.calls[1]?.[0])) as Record<string, unknown>;
      expect(transportLog.failure_message).toBe("Request failed");
      expect(JSON.stringify(transportLog)).not.toContain("second-private-token");
      expect(JSON.stringify(transportLog)).not.toContain("second-secret");

      logActionFailure("sessions.connect", new APIError(0, { code: "dependency_unavailable", category: "dependency" }, "request-zero"));
      const invalidStatusLog = JSON.parse(String(consoleError.mock.calls[2]?.[0])) as Record<string, unknown>;
      expect(invalidStatusLog).not.toHaveProperty("status");
    } finally {
      consoleError.mockRestore();
    }
  });

  it("preserves provider failure fields while keeping its supplied message out of logs", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });
    try {
      const { logActionFailure } = await import("../lib/errors");
      const rawMessage = "private provider payload: api_key=provider-secret";
      const failure = logActionFailure("voice.transcription.failure", {
        source: "transcription",
        code: "transcription_failed",
        category: "dependency",
        retry: true,
        message: rawMessage,
      });

      expect(failure).toMatchObject({
        message: rawMessage,
        code: "transcription_failed",
        category: "dependency",
        retry: true,
      });
      const log = JSON.parse(String(consoleError.mock.calls[0]?.[0])) as Record<string, unknown>;
      expect(log).toMatchObject({ code: "transcription_failed", category: "dependency", retry: true });
      expect(JSON.stringify(log)).not.toContain(rawMessage);
      expect(JSON.stringify(log)).not.toContain("provider-secret");
    } finally {
      consoleError.mockRestore();
    }
  });

  it("uses the outbox for unobserved failures and correlated WebSocket failures", async () => {
    const online = Object.getOwnPropertyDescriptor(navigator, "onLine");
    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
    const reportRequest = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", reportRequest);
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });
    try {
      const { APIError, logActionFailure } = await import("../lib/errors");
      logActionFailure("sessions.delete", new Error("private detail"), { session_id: "session-42", region: "workspace.sessions" });
      logActionFailure("sessions.delete", new APIError(503, { code: "unavailable" }, "request-42"), { session_id: "session-42" });
      logActionFailure(
        "terminal.transport.connection",
        new APIError(0, { code: "dependency_unavailable", category: "dependency", retry: true }, "ws-request-42"),
        { session_id: "session-42" },
        { ensureClientReport: true },
      );
      await vi.waitFor(() => { expect(reportRequest).toHaveBeenCalledTimes(2); });

      const reports = reportRequest.mock.calls.map(([, init]) => {
        const body = (init as RequestInit | undefined)?.body;
        expect(typeof body).toBe("string");
        return JSON.parse(body as string) as Record<string, unknown>;
      });
      expect(reports[0]).toMatchObject({ operation: "sessions.delete", category: "internal", retry: false, resource_id: "session-42" });
      expect(reports[1]).toMatchObject({ operation: "terminal.transport.connection", category: "dependency", retry: true, request_id: "ws-request-42" });
      for (const report of reports) {
        expect(report.event_id).toEqual(expect.any(String));
        expect(report).not.toHaveProperty("message");
        expect(report).not.toHaveProperty("failure_message");
        expect(report).not.toHaveProperty("session_id");
        expect(report).not.toHaveProperty("region");
      }
    } finally {
      consoleError.mockRestore();
      vi.unstubAllGlobals();
      if (online) Object.defineProperty(navigator, "onLine", online);
      else Reflect.deleteProperty(navigator, "onLine");
    }
  });
});
