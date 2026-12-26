import { describe, expect, it } from "vitest";
import { buildChores, type Chore } from "./checkup";
import type { CheckupReport } from "../../lib/passwordManagerApi";

function report(overrides: Partial<CheckupReport> = {}): CheckupReport {
  return { scanned: 3, reused_passwords: [], old_passwords: [], generated_at: "2026-01-01T00:00:00Z", ...overrides };
}

function first(chores: Chore[]): Chore {
  const chore = chores[0];
  if (!chore) {
    throw new Error("expected at least one chore");
  }
  return chore;
}

describe("what to put right", () => {
  // [REQ:SEC-CHECKUP-002]
  it("names the logins that share a password", () => {
    const chores = buildChores(report({ reused_passwords: [{ item_ids: ["a", "b"], count: 2 }] }), new Map([["a", "Notion"], ["b", "Figma"]]));
    expect(chores).toHaveLength(1);
    expect(first(chores).title).toBe("2 logins share one password");
    expect(first(chores).detail).toContain("Notion and Figma");
    expect(first(chores).items.map((item) => item.name)).toEqual(["Notion", "Figma"]);
  });

  // [REQ:SEC-CHECKUP-002]
  it("says how many passwords are old", () => {
    const chores = buildChores(report({ old_passwords: ["a"] }), new Map([["a", "Bank"]]));
    expect(first(chores).title).toBe("1 password is over a year old");
    expect(first(chores).items[0]?.name).toBe("Bank");
  });

  // [REQ:SEC-CHECKUP-002]
  it("puts shared passwords before old ones", () => {
    const chores = buildChores(report({ reused_passwords: [{ item_ids: ["a", "b"], count: 2 }], old_passwords: ["c"] }), new Map());
    expect(chores.map((chore) => chore.id)).toEqual(["reused-0", "old"]);
  });

  // [REQ:SEC-CHECKUP-002]
  it("falls back to a plain description for an unknown login", () => {
    const chores = buildChores(report({ old_passwords: ["missing"] }), new Map());
    expect(first(chores).items[0]?.name).toBe("a login");
  });

  // [REQ:SEC-CHECKUP-002]
  it("shows nothing when there is nothing to put right", () => {
    expect(buildChores(report(), new Map())).toHaveLength(0);
  });
});
