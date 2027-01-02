import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it, vi } from "vitest";
import { decodeApiError, makeApiError } from "../api/client";
import { jsonRequest } from "../photos/data";
import { explainError } from "./problems";

describe("the same recovery meaning across the library, RPC and the editor", () => {
  it.each([
    [new DOMException("stopped", "AbortError"), "canceled", false],
    [new DOMException("no reply", "TimeoutError"), "timeout", true],
    [new TypeError("Failed to fetch"), "connection", true],
    [new TypeError("Load failed"), "connection", true],
    [new TypeError("bad setting"), "unknown", false],
    [makeApiError("invalid_request", "Review your limit", 402), "limit", false],
    [makeApiError("rate_limited", "Slow down"), "busy", true],
    [makeApiError("internal", "Stopping", 503), "unavailable", true],
    [new ConnectError("Denied", Code.PermissionDenied), "refused", false],
    [new ConnectError("Removed", Code.NotFound), "missing", false],
    [new ConnectError("Not ready", Code.Unavailable), "unavailable", true],
    [new ConnectError("No session", Code.Unauthenticated), "access", false],
    [{ status: 507 }, "space", false],
    [{ code: "constructor" }, "unknown", false],
    [null, "unknown", false],
  ])("classifies %s", (error, kind, retryable) => {
    expect(explainError(error)).toMatchObject({ kind, retryable });
  });

  it("retains structured remedies but shows readable text without technical prefixes", async () => {
    const request = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      Response.json({ code: "conflict", message: "Refresh this album", details: { field: "revision" } }, { status: 409 }),
    );
    const error: unknown = await jsonRequest("/albums").catch((reason: unknown) => reason);
    request.mockRestore();
    expect(error).toMatchObject({ status: 409, code: "conflict", details: { field: "revision" } });
    expect(explainError(error)).toMatchObject({ kind: "conflict", message: "Refresh this album" });
  });

  it("keeps plain file errors and discards gateway bodies, credentials and local paths", async () => {
    const plain = await decodeApiError(new Response("Transfer expired", { status: 410 }));
    expect(explainError(plain).message).toBe("Transfer expired");
    for (const text of ["<html>gateway</html>", "Bearer secret", "/home/name/secret", "https://secret/path"]) {
      expect(explainError(new Error(text)).message).not.toContain(text);
    }
    expect(explainError(new ConnectError("Review this file", Code.InvalidArgument)).message).toBe("Review this file");
  });
});
