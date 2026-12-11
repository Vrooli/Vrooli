import { describe, expect, it } from "vitest";
import { errorReference } from "./errors";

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
