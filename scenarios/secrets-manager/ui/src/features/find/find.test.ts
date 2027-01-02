import { describe, expect, it } from "vitest";
import type { VaultItem } from "../../lib/passwordManagerApi";
import { searchFind } from "./find";

function item(overrides: Partial<VaultItem> = {}): VaultItem {
  return {
    id: "i1",
    vault_id: "personal",
    type: "login",
    name: "GitHub",
    username: "alice",
    uri: "https://github.com",
    tags: [],
    favorite: false,
    trashed: false,
    revision: 1,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    ...overrides
  };
}

describe("find", () => {
  // [REQ:SEC-FIND-001]
  it("puts a name that starts with the words first", () => {
    const results = searchFind("git", [item({ id: "i2", name: "DigitalGit" }), item()]);
    expect(results.map((result) => result.name).slice(0, 2)).toEqual(["GitHub", "DigitalGit"]);
  });

  // [REQ:SEC-FIND-001]
  it("ranks a name match above a username or origin match", () => {
    const results = searchFind("figma", [item({ id: "i2", name: "Other", username: "figma-user", uri: "" }), item({ id: "i3", name: "Figma", username: "", uri: "" })]);
    expect(results[0]?.name).toBe("Figma");
  });

  // [REQ:SEC-FIND-001]
  it("is not case sensitive", () => {
    expect(searchFind("GITHUB", [item()])[0]?.name).toBe("GitHub");
  });

  // [REQ:SEC-FIND-001]
  it("finds a login by its origin", () => {
    const results = searchFind("github.com", [item(), item({ id: "i2", name: "Stripe", username: "", uri: "https://stripe.com" })]);
    expect(results.map((result) => result.name)).toEqual(["GitHub"]);
  });

  // [REQ:SEC-FIND-001]
  it("finds a page by name", () => {
    const results = searchFind("checkup", []);
    expect(results[0]?.kind).toBe("page");
    expect(results[0]?.name).toBe("Checkup");
  });

  // [REQ:SEC-FIND-001]
  it("shows pages and logins when nothing is typed, so Find is never blank", () => {
    const results = searchFind("", [item()]);
    expect(results.some((result) => result.kind === "page")).toBe(true);
    expect(results.some((result) => result.kind === "login")).toBe(true);
  });

  // [REQ:SEC-FIND-001]
  it("returns nothing when nothing matches", () => {
    expect(searchFind("zzzzz", [item()])).toHaveLength(0);
  });
});
