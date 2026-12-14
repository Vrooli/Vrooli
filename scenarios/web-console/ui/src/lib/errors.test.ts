import { describe, expect, it } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { APIError, interruptsBatch, errorReference, extractAPIError, toErrorInfo } from "./errors";

describe("errorReference", () => {
  it("keeps request identifiers while omitting transport taxonomy from operator copy", () => {
    expect(errorReference({
      message: "The service is unavailable",
      code: "unavailable",
      category: "dependency",
      retry: true,
      requestId: "req-42",
      operationId: "op-7",
    })).toBe("request req-42 · operation op-7");
  });

  it("does not create a reference from only machine-readable error fields", () => {
    expect(errorReference({ message: "The service is unavailable", code: "dependency_unavailable", category: "dependency", retry: true })).toBeUndefined();
  });
});

describe("failure categories", () => {
  it.each(["", "0invalid", "not-a-category", "A", "a".repeat(33), ["dependency"], 1])(
    "rejects malformed categories from upstream clients (%j)",
    (category) => {
      expect(toErrorInfo({ category }).category).toBe("internal");
    },
  );

  it("preserves a new category at the wire limit", () => {
    const category = "new_catalog2_" + "x".repeat(19);
    expect(new APIError(503, { category }).category).toBe(category);
  });

  it("normalizes malformed REST and Connect headers", async () => {
    const headers = new Headers({ "X-Web-Console-Error-Category": "bad-category" });
    const response = new Response(JSON.stringify({ message: "Failed", category: "dependency" }), { status: 503, headers });
    expect((await extractAPIError(response, "Failed")).category).toBe("internal");
    expect(toErrorInfo(new ConnectError("Failed", Code.Unavailable, headers)).category).toBe("internal");
  });
});

describe("interruptsBatch", () => {
  it("stops on a browser fetch failure wrapped by Connect", () => {
    expect(interruptsBatch(ConnectError.from(new TypeError("Failed to fetch")))).toBe(true);
  });

  it("keeps a catalogued provider outage local to its session", () => {
    expect(interruptsBatch(new ConnectError("offline", Code.Unavailable, {
      "X-Web-Console-Error-Code": "provider_offline",
    }))).toBe(false);
  });
});
