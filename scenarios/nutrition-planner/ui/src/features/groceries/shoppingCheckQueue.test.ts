import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ShoppingLine } from "../../api/planning";
import {
  checkAlreadyApplied,
  checkEvidence,
  readShoppingChecks,
  shoppingCheckKey,
  storeShoppingCheck,
  type QueuedShoppingCheck,
} from "./shoppingCheckQueue";

const scope = { workspaceId: "w1", fromDate: "2026-12-01", toDate: "2026-12-07" };
const line = (overrides: Partial<ShoppingLine> = {}): ShoppingLine => ({
  key: "tofu", label: "Tofu", need: "400", stock: "unknown", missing: "300", checked: false, haveThis: false,
  pickupAmount: "", pickupUnit: "", sourceRecipeIds: [], packageCount: "1", price: "unknown",
  actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
  ...overrides,
});
const entry = (overrides: Partial<QueuedShoppingCheck> = {}): QueuedShoppingCheck => ({
  id: "op-1", key: "tofu", label: "Tofu", checked: true, baseRevision: "4",
  evidence: "evidence", ...overrides,
});

beforeEach(() => localStorage.clear());

describe("offline shopping checklist queue", () => {
  it("scopes saved checklist work to the workspace and date range", () => {
    storeShoppingCheck(scope, "tofu", entry());
    expect([...readShoppingChecks(scope).keys()]).toEqual(["tofu"]);
    expect(readShoppingChecks({ ...scope, toDate: "2026-12-08" }).size).toBe(0);
    expect(readShoppingChecks({ ...scope, workspaceId: "w2" }).size).toBe(0);
    expect(shoppingCheckKey(scope)).toContain('"w1","2026-12-01","2026-12-07"');
  });

  it("migrates valid legacy checks and lets a current draft override its old value", () => {
    localStorage.setItem("nutrition-planner.groceries.checks:w1", JSON.stringify([
      ["tofu", false], ["rice", true], ["invalid", "yes"], [12, true],
    ]));
    const key = shoppingCheckKey(scope) + "tofu";
    localStorage.setItem(key, JSON.stringify(entry({ checked: true })));

    const pending = readShoppingChecks(scope);
    expect(pending.get("tofu")).toMatchObject({ id: "op-1", checked: true, evidence: "evidence" });
    expect(pending.get("rice")).toMatchObject({ id: "legacy:rice", checked: true, evidence: "" });

    storeShoppingCheck(scope, "tofu");
    expect(localStorage.getItem("nutrition-planner.groceries.checks:w1")).toBe(JSON.stringify([["rice", true]]));
    expect(readShoppingChecks(scope).has("tofu")).toBe(false);
  });

  it("rejects malformed and mismatched drafts while preserving valid siblings", () => {
    const prefix = shoppingCheckKey(scope);
    localStorage.setItem(prefix + "valid", JSON.stringify(entry({ key: "valid" })));
    localStorage.setItem(prefix + "wrong-key", JSON.stringify(entry({ key: "other" })));
    localStorage.setItem(prefix + "bad-pickup", JSON.stringify(entry({ pickup: { amount: "-1", unit: "g" } })));
    localStorage.setItem(prefix + "bad-shape", "not json");
    localStorage.setItem(prefix + "too-large", "x".repeat(1601));
    expect([...readShoppingChecks(scope).keys()]).toEqual(["valid"]);

    localStorage.setItem("nutrition-planner.groceries.checks:w1", "not json");
    expect(readShoppingChecks(scope).size).toBe(1);
  });

  it("detects whether checked and measured pickup drafts have already reached the server", () => {
    const original = line();
    expect(checkEvidence(original)).toBe(JSON.stringify(["400", "300", "", "", false, undefined]));
    expect(checkAlreadyApplied(entry({ pickup: undefined }), line({ checked: true }))).toBe(true);
    expect(checkAlreadyApplied(entry({ pickup: undefined }), original)).toBe(false);
    expect(checkAlreadyApplied(entry({ checked: false, pickup: { amount: "1", unit: "kg" } }), line())).toBe(true);
    expect(checkAlreadyApplied(entry({ pickup: { amount: "1", unit: "kg" } }), line({ pickup: { id: "op-1", amount: "1", unit: "kg", stockCompatible: true } }))).toBe(true);
    expect(checkAlreadyApplied(entry({ pickup: { amount: "1", unit: "kg" } }), line({ pickup: { id: "other", amount: "2", unit: "kg", stockCompatible: true } }))).toBe(false);
  });

  it("keeps storage failures isolated from the rest of the page", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("storage disabled"); });
    vi.spyOn(Storage.prototype, "key").mockImplementation(() => { throw new Error("storage disabled"); });
    expect(readShoppingChecks(scope).size).toBe(0);
    vi.restoreAllMocks();
  });
});
