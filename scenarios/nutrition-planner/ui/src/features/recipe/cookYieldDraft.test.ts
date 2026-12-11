import { create } from "@bufbuild/protobuf";
import { CookingSessionSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { beforeEach, describe, expect, it } from "vitest";

import { matchesYieldReceipt, readCookYieldDraft, saveCookYieldDraft, type CookYieldDraft } from "./cookYieldDraft";

const draft: CookYieldDraft = {
  amount: "5.0", unit: "bowls", recipeId: "soup", recipeRevision: "2",
  methodId: "stove", startedAt: "2026-10-01T10:00:00Z", baseVersion: "1", eventId: "finish-1", awaitingReceipt: true,
};

describe("local measured-yield drafts", () => {
  beforeEach(() => localStorage.clear());

  it("keeps yield private to a workspace and cooking session", () => {
    expect(saveCookYieldDraft("one", "cook-1", draft)).toBe(true);
    expect(readCookYieldDraft("one", "cook-1")).toEqual(draft);
    expect(readCookYieldDraft("two", "cook-1")).toBeUndefined();
    expect(readCookYieldDraft("one", "cook-2")).toBeUndefined();
  });

  it("recognizes only a finished receipt with the pinned method, quantity, and unit", () => {
    const receipt = create(CookingSessionSchema, {
      recipeId: "soup", recipeRevision: 2n, methodId: "stove", startedAt: draft.startedAt,
      status: "finished", actualYield: "5.00", yieldUnit: "bowls", version: 2n,
    });
    expect(matchesYieldReceipt(draft, receipt)).toBe(true);
    expect(matchesYieldReceipt(draft, { ...receipt, methodId: "oven" })).toBe(false);
    expect(matchesYieldReceipt(draft, { ...receipt, actualYield: "4" })).toBe(false);
    expect(matchesYieldReceipt(draft, { ...receipt, yieldUnit: "plates" })).toBe(false);
  });
});
