import { beforeEach, describe, expect, it } from "vitest";

import { clearPendingPurchase, immutablePurchase, readPendingPurchase, readPurchaseDraft, storePendingPurchase, storePurchaseDraft, type PurchaseDraft } from "./purchaseDraft";

const draft: PurchaseDraft = {
  reviewId: "trip-1", baseRevision: "3",
  rows: [{ key: "ingredient:rice", label: "Rice", amount: "40", unit: "g", price: "1.20", omitted: false }],
};

describe("local purchase draft", () => {
  beforeEach(() => localStorage.clear());

  it("[REQ:SYS-006] isolates captured quantities by workspace and list dates", () => {
    expect(storePurchaseDraft("w1", "2026-10-11", "2026-10-17", draft)).toBe(true);
    expect(readPurchaseDraft("w1", "2026-10-11", "2026-10-17")).toEqual(draft);
    expect(readPurchaseDraft("w2", "2026-10-11", "2026-10-17")).toBeUndefined();
    expect(readPurchaseDraft("w1", "2026-10-12", "2026-10-17")).toBeUndefined();
  });

  it("[REQ:SYS-006] does not evict a prior draft when all local list scopes are in use", () => {
    for (let day = 11; day <= 20; day += 1) {
      expect(storePurchaseDraft("w1", `2026-10-${day}`, undefined, draft)).toBe(true);
    }
    expect(storePurchaseDraft("w1", "2026-10-21", undefined, draft)).toBe(false);
    expect(readPurchaseDraft("w1", "2026-10-21")).toBeUndefined();
    expect(readPurchaseDraft("w1", "2026-10-11")).toEqual(draft);
    expect(storePurchaseDraft("w2", "2026-10-21", undefined, draft)).toBe(true);
    expect(storePurchaseDraft("w1", "2026-10-11", undefined)).toBe(true);
    expect(storePurchaseDraft("w1", "2026-10-21", undefined, draft)).toBe(true);
  });

  it("clears the resolved confirmation without removing a newer confirmation from another tab", () => {
    const line = { lineKey: "ingredient:rice", itemId: "rice", amount: "40", unit: "g", price: "", omitted: false };
    const earlier = immutablePurchase("w1", "earlier", [line]);
    const later = immutablePurchase("w1", "later", [line]);
    expect(storePendingPurchase(earlier)).toBe(true);
    expect(storePendingPurchase(later)).toBe(true);
    clearPendingPurchase(earlier);
    expect(readPendingPurchase("w1")).toEqual(later);
    clearPendingPurchase(later);
    expect(readPendingPurchase("w1")).toBeUndefined();
  });

  it("restores the reviewed stock separately from the immutable confirmation lines", () => {
    const line = { lineKey: "ingredient:rice", itemId: "rice", amount: "40", unit: "g", price: "", omitted: false };
    const stockBefore = { [line.lineKey]: "100 g" };
    const request = immutablePurchase("w1", "earlier", [line], stockBefore);
    stockBefore[line.lineKey] = "500 g";
    expect(storePendingPurchase(request)).toBe(true);
    const restored = readPendingPurchase("w1");
    expect(restored?.stockBefore).toEqual({ [line.lineKey]: "100 g" });
    expect(restored?.lines).toEqual([line]);
  });
});
