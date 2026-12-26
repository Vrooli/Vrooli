import { describe, expect, it } from "vitest";
import type { CheckupReport } from "../../lib/passwordManagerApi";
import { benchFromReport } from "./bench";

function report(overrides: Partial<CheckupReport> = {}): CheckupReport {
  return { scanned: 3, reused_passwords: [], old_passwords: [], generated_at: "2026-01-01T00:00:00Z", ...overrides };
}

const NAMES = new Map([["a", "Notion"], ["b", "Figma"], ["c", "Bank"]]);

describe("the bench", () => {
  // [REQ:SEC-PICTURE-003]
  it("shows a cracked door for each login that shares a password", () => {
    const bench = benchFromReport(report({ reused_passwords: [{ item_ids: ["a", "b"], count: 2 }] }), NAMES);
    expect(bench.doors.map((door) => [door.name, door.flaw])).toEqual([["Notion", "shares-a-password"], ["Figma", "shares-a-password"]]);
    expect(bench.toPutRight).toBe(2);
  });

  // [REQ:SEC-PICTURE-003]
  it("shows a worn door for each login whose password is old", () => {
    const bench = benchFromReport(report({ old_passwords: ["c"] }), NAMES);
    expect(bench.doors).toEqual([{ id: "c", name: "Bank", flaw: "old-password" }]);
  });

  // [REQ:SEC-PICTURE-003]
  it("shows a login once, as the worse flaw, when it is both shared and old", () => {
    const bench = benchFromReport(report({ reused_passwords: [{ item_ids: ["a"], count: 1 }], old_passwords: ["a"] }), NAMES);
    expect(bench.doors).toEqual([{ id: "a", name: "Notion", flaw: "shares-a-password" }]);
    expect(bench.toPutRight).toBe(1);
  });

  // [REQ:SEC-PICTURE-003]
  it("leaves the bench bare when nothing needs attention, and invents nothing", () => {
    const bench = benchFromReport(report(), NAMES);
    expect(bench.doors).toEqual([]);
    expect(bench.toPutRight).toBe(0);
  });

  // [REQ:SEC-PICTURE-003]
  it("names an unknown login plainly rather than showing an id", () => {
    const bench = benchFromReport(report({ old_passwords: ["zzz"] }), NAMES);
    expect(bench.doors[0]?.name).toBe("a login");
  });
});
