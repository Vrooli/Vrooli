import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { i18n } from "../../i18n";
import { isPending, useActualDrafts, type StockDraft } from "./actualDrafts";

const entry: StockDraft = {
  id: "assertion-1", kind: "stock", workspaceId: "main", itemId: "rice", lotId: "lot-1",
  amount: "20", unit: "g", amountMode: "exact", storage: "pantry", expression: "",
  bestBeforeDate: "", useSoon: false, baseEventId: "", matchingEventIds: [],
};

describe("offline stock and portion outbox", () => {
  beforeEach(async () => {
    localStorage.clear();
    await i18n.changeLanguage("en");
  });

  it("[REQ:SYS-006] restores valid drafts by workspace and ignores malformed or misfiled entries", () => {
    const source = renderHook(() => useActualDrafts("main", "stock"));
    act(() => { expect(source.result.current.save(entry)).toBe(true); });
    source.unmount();

    localStorage.setItem("nooch.actual-drafts.v1:main:stock:corrupt", "{broken");
    localStorage.setItem("nooch.actual-drafts.v1:elsewhere:stock:assertion-1", JSON.stringify(entry));
    const other = renderHook(() => useActualDrafts("elsewhere", "stock"));
    const restored = renderHook(() => useActualDrafts("main", "stock"));
    expect(other.result.current.drafts).toEqual([]);
    expect(restored.result.current.drafts).toEqual([entry]);
    act(() => restored.result.current.remove(entry));
    expect(isPending(entry)).toBe(false);
  });

  it("[REQ:SYS-006] keeps existing drafts when the local outbox reaches capacity", async () => {
    const { result } = renderHook(() => useActualDrafts("main", "stock"));
    act(() => {
      for (let index = 0; index < 20; index++) {
        expect(result.current.save({ ...entry, id: `assertion-${index}` })).toBe(true);
      }
      expect(result.current.save({ ...entry, id: "assertion-overflow" })).toBe(false);
    });
    await waitFor(() => expect(result.current.error).toMatch(/20 pending drafts/));
    expect(result.current.drafts).toHaveLength(20);
    expect(result.current.drafts.some(({ id }) => id === "assertion-overflow")).toBe(false);
  });
});
