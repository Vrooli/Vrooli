import { beforeEach, describe, expect, it } from "vitest";

import { readPurchaseDraft, storePurchaseDraft, type PurchaseDraft } from "./purchaseDraft";

const draft: PurchaseDraft = {
  reviewId: "trip-1", baseRevision: "3",
  rows: [{ key: "ingredient:rice", label: "Rice", amount: "40", unit: "g", price: "1.20", omitted: false }],
};

describe("local purchase draft", () => {
  beforeEach(() => localStorage.clear());

  it("isolates captured quantities by workspace and list dates", () => {
    expect(storePurchaseDraft("w1", "2026-10-11", "2026-10-17", draft)).toBe(true);
    expect(readPurchaseDraft("w1", "2026-10-11", "2026-10-17")).toEqual(draft);
    expect(readPurchaseDraft("w2", "2026-10-11", "2026-10-17")).toBeUndefined();
    expect(readPurchaseDraft("w1", "2026-10-12", "2026-10-17")).toBeUndefined();
  });

  it("does not evict a prior draft when all local list scopes are in use", () => {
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
});
