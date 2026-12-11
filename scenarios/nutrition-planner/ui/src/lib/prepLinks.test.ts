import { describe, expect, it } from "vitest";
import { plannedCookSessionSource } from "./prepLinks";

describe("plannedCookSessionSource", () => {
  it("recovers the saved date and slot from a planned cooking session ID", () => {
    expect(plannedCookSessionSource("planned.2026-11-30.64696e6e6572.session-id"))
      .toEqual({ date: "2026-11-30", slot: "dinner" });
  });

  it("rejects malformed dates and encoded slots", () => {
    expect(plannedCookSessionSource("planned.2026-02-30.64696e6e6572.session-id")).toBeUndefined();
    expect(plannedCookSessionSource("planned.2026-11-30.6.session-id")).toBeUndefined();
    expect(plannedCookSessionSource("not-planned.2026-11-30.64696e6e6572.session-id")).toBeUndefined();
  });
});
