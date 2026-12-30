import { Code, ConnectError } from "@connectrpc/connect";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import type { ManualShoppingInput } from "../../api/planning";
import { strings } from "../../consts/strings";

const addManualShoppingItem = vi.hoisted(() => vi.fn<(workspaceId: string, item: ManualShoppingInput) => Promise<void>>());
vi.mock("../../api/planning", () => ({ addManualShoppingItem }));

import { useManualShoppingOutbox } from "./useManualShoppingOutbox";

const item = { lineKey: "manual:soap", label: "Dish soap", amount: "2", unit: "bottle", aisle: "household" };
const rawKey = (workspace: string, lineKey: string) => `nooch.manual-shopping.v1:${encodeURIComponent(workspace)}:${lineKey}`;

describe("manual grocery outbox", () => {
  let refresh: Mock<() => Promise<void>>;
  let connected: boolean;

  beforeEach(() => {
    localStorage.clear();
    addManualShoppingItem.mockReset().mockResolvedValue(undefined);
    refresh = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
    connected = false;
    vi.spyOn(navigator, "onLine", "get").mockImplementation(() => connected);
  });

  afterEach(() => { vi.restoreAllMocks(); });

  it("[REQ:SYS-006] retains offline additions through reload, partitions by workspace, and reconciles on reconnect", async () => {
    const { result, unmount } = renderHook(() => useManualShoppingOutbox("one", false, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    expect(result.current.entries).toMatchObject([{ item, status: "queued" }]);
    expect(addManualShoppingItem).not.toHaveBeenCalled();
    unmount();

    const reopened = renderHook(({ workspace }) => useManualShoppingOutbox(workspace, connected, true, refresh), { initialProps: { workspace: "two" } });
    expect(reopened.result.current.entries).toHaveLength(0);
    reopened.rerender({ workspace: "one" });
    expect(reopened.result.current.entries).toMatchObject([{ item, status: "queued" }]);
    connected = true;
    reopened.rerender({ workspace: "one" });
    await waitFor(() => expect(reopened.result.current.entries).toHaveLength(0));
    expect(addManualShoppingItem.mock.calls).toEqual([["one", item]]);
    expect(refresh).toHaveBeenCalledOnce();
  });

  it("stores one shared-format record per line key and keeps the pending limit", () => {
    const { result } = renderHook(() => useManualShoppingOutbox("one two", false, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    const raw = localStorage.getItem(rawKey("one two", item.lineKey));
    expect(JSON.parse(raw!)).toEqual({ item, status: "queued", createdAt: expect.any(Number) });
    expect(localStorage.length).toBe(1);
    act(() => { expect(result.current.add(item)).toBe(true); });
    expect(localStorage.length).toBe(1);
    for (let index = 1; index < 40; index += 1) {
      act(() => { expect(result.current.add({ ...item, lineKey: `manual:bulk-${index}`, label: `Bulk ${index}` })).toBe(true); });
    }
    expect(result.current.entries).toHaveLength(40);
    act(() => { expect(result.current.add({ ...item, lineKey: "manual:overflow", label: "Overflow" })).toBe(false); });
    expect(result.current.error).toBe(strings.manualGroceries.outboxFull);
    expect(localStorage.getItem(rawKey("one two", "manual:overflow"))).toBeNull();
  });

  it("retries the original identity after a lost response and acknowledges a write only once", async () => {
    connected = true;
    addManualShoppingItem.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    refresh.mockRejectedValueOnce(new Error("list unavailable"));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(result.current.error).toBe(strings.manualGroceries.outboxRetryFailed));
    expect(result.current.entries).toMatchObject([{ item, status: "sent" }]);

    await act(async () => result.current.sync());
    expect(result.current.entries).toMatchObject([{ item, status: "acknowledged" }]);
    expect(addManualShoppingItem.mock.calls).toEqual([["one", item], ["one", item]]);
    await act(async () => result.current.sync());
    expect(result.current.entries).toHaveLength(0);
    expect(addManualShoppingItem).toHaveBeenCalledTimes(2);
  });

  it("retains rejected details and sends only the user's corrected replacement", async () => {
    connected = true;
    addManualShoppingItem.mockRejectedValueOnce(new ConnectError("invalid", Code.InvalidArgument));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(result.current.entries).toMatchObject([{ item, status: "rejected" }]));
    const corrected = { ...item, lineKey: "manual:soap-corrected", amount: "3" };
    act(() => { expect(result.current.add(corrected, item.lineKey)).toBe(true); });
    await waitFor(() => expect(result.current.entries).toHaveLength(0));
    expect(addManualShoppingItem.mock.calls).toEqual([["one", item], ["one", corrected]]);
  });

  it("continues with a new item queued while the previous item is refreshing", async () => {
    connected = true;
    let finishRefresh: () => void = () => undefined;
    refresh.mockImplementationOnce(() => new Promise<void>((resolve) => { finishRefresh = resolve; }));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
    const second = { ...item, lineKey: "manual:tissues", label: "Tissues" };
    act(() => { expect(result.current.add(second)).toBe(true); });
    act(finishRefresh);
    await waitFor(() => expect(result.current.entries).toHaveLength(0));
    expect(addManualShoppingItem.mock.calls).toEqual([["one", item], ["one", second]]);
  });

  it("does not retry automatically after a retryable failure", async () => {
    connected = true;
    addManualShoppingItem.mockRejectedValueOnce(new ConnectError("down", Code.Unavailable));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(result.current.error).toBe(strings.manualGroceries.outboxRetryFailed));
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(addManualShoppingItem).toHaveBeenCalledTimes(1);
    expect(result.current.entries).toMatchObject([{ item, status: "sent" }]);
  });

  it("never shows or continues the old workspace's in-flight sync after a workspace switch", async () => {
    connected = true;
    let resolveOne: () => void = () => undefined;
    let resolveTwo: () => void = () => undefined;
    addManualShoppingItem.mockImplementation((workspace) => new Promise<void>((resolve) => {
      if (workspace === "one") resolveOne = resolve;
      else resolveTwo = resolve;
    }));
    const { result, rerender } = renderHook(({ workspace }) => useManualShoppingOutbox(workspace, true, true, refresh), { initialProps: { workspace: "one" } });
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledTimes(1));
    const twoItem = { ...item, lineKey: "manual:two", label: "Two" };
    localStorage.setItem(rawKey("two", twoItem.lineKey), JSON.stringify({ item: twoItem, status: "queued", createdAt: 2 }));
    rerender({ workspace: "two" });
    expect(result.current.entries).toEqual([{ item: twoItem, status: "queued", createdAt: 2 }]);
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledWith("two", twoItem));

    await act(async () => { resolveOne(); await Promise.resolve(); });
    expect(JSON.parse(localStorage.getItem(rawKey("one", item.lineKey))!)).toMatchObject({ item, status: "sent" });
    expect(addManualShoppingItem.mock.calls.filter(([workspace]) => workspace === "one")).toHaveLength(1);
    expect(result.current.entries).toMatchObject([{ item: twoItem }]);

    await act(async () => { resolveTwo(); await Promise.resolve(); });
    await waitFor(() => expect(result.current.entries).toHaveLength(0));
    expect(refresh).toHaveBeenCalled();
  });

  it("ignores a delayed ack after another tab removes the pending item", async () => {
    connected = true;
    let resolve: () => void = () => undefined;
    addManualShoppingItem.mockImplementationOnce(() => new Promise<void>((done) => { resolve = done; }));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledOnce());
    const key = rawKey("one", item.lineKey);
    expect(JSON.parse(localStorage.getItem(key)!)).toMatchObject({ status: "sent" });
    act(() => {
      localStorage.removeItem(key);
      window.dispatchEvent(new StorageEvent("storage", { key }));
    });
    expect(result.current.entries).toHaveLength(0);
    await act(async () => { resolve(); await Promise.resolve(); });
    expect(localStorage.getItem(key)).toBeNull();
    expect(result.current.entries).toHaveLength(0);
    expect(addManualShoppingItem).toHaveBeenCalledTimes(1);
    expect(refresh).not.toHaveBeenCalled();
  });

  it("does not let a delayed ack overwrite a newer pending value with the same line key", async () => {
    connected = true;
    let resolveFirst: () => void = () => undefined;
    let resolveSecond: () => void = () => undefined;
    addManualShoppingItem.mockImplementationOnce(() => new Promise<void>((done) => { resolveFirst = done; }));
    const { result } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledTimes(1));
    const key = rawKey("one", item.lineKey);
    const newer = { ...item, label: "Newer value", amount: "3" };
    act(() => {
      localStorage.setItem(key, JSON.stringify({ item: newer, status: "queued", createdAt: 999 }));
      window.dispatchEvent(new StorageEvent("storage", { key }));
    });
    expect(result.current.entries).toMatchObject([{ item: newer, status: "queued" }]);
    addManualShoppingItem.mockImplementationOnce(() => new Promise<void>((done) => { resolveSecond = done; }));
    await act(async () => { resolveFirst(); await Promise.resolve(); });
    expect(JSON.parse(localStorage.getItem(key)!)).toMatchObject({ item: newer, status: "sent" });
    expect(addManualShoppingItem.mock.calls).toEqual([["one", item], ["one", newer]]);
    await act(async () => { resolveSecond(); await Promise.resolve(); });
    await waitFor(() => expect(result.current.entries).toHaveLength(0));
  });

  it("stops an in-flight sync when view access is disabled", async () => {
    connected = true;
    let resolve: () => void = () => undefined;
    addManualShoppingItem.mockImplementationOnce(() => new Promise<void>((done) => { resolve = done; }));
    const { result, rerender } = renderHook(({ enabled }) => useManualShoppingOutbox("one", true, enabled, refresh), { initialProps: { enabled: true } });
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledOnce());
    rerender({ enabled: false });
    await act(async () => { resolve(); await Promise.resolve(); });
    expect(addManualShoppingItem).toHaveBeenCalledTimes(1);
    expect(result.current.syncing).toBe(false);
    expect(JSON.parse(localStorage.getItem(rawKey("one", item.lineKey))!)).toMatchObject({ item, status: "sent" });
    expect(refresh).not.toHaveBeenCalled();
  });

  it("stops resubmits and writes after unmount", async () => {
    connected = true;
    let resolve: () => void = () => undefined;
    addManualShoppingItem.mockImplementationOnce(() => new Promise<void>((done) => { resolve = done; }));
    const { result, unmount } = renderHook(() => useManualShoppingOutbox("one", true, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    await waitFor(() => expect(addManualShoppingItem).toHaveBeenCalledOnce());
    unmount();
    await act(async () => { resolve(); await Promise.resolve(); });
    expect(addManualShoppingItem).toHaveBeenCalledTimes(1);
    expect(JSON.parse(localStorage.getItem(rawKey("one", item.lineKey))!)).toMatchObject({ item, status: "sent" });
    expect(refresh).not.toHaveBeenCalled();
  });

  it("updates on another tab clearing storage", () => {
    const { result } = renderHook(() => useManualShoppingOutbox("one", false, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    expect(result.current.entries).toHaveLength(1);
    act(() => {
      localStorage.clear();
      window.dispatchEvent(new StorageEvent("storage", { key: null }));
    });
    expect(result.current.entries).toHaveLength(0);
  });

  it("preserves entries and reports storage failures without overwriting malformed records", () => {
    const { result } = renderHook(() => useManualShoppingOutbox("one", false, true, refresh));
    act(() => { expect(result.current.add(item)).toBe(true); });
    const second = { ...item, lineKey: "manual:tissues", label: "Tissues" };
    const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new DOMException("denied", "SecurityError"); });
    act(() => { expect(result.current.add(second)).toBe(false); });
    expect(result.current.error).toBe(strings.manualGroceries.outboxStorage);
    expect(result.current.entries).toMatchObject([{ item, status: "queued" }]);
    expect(localStorage.getItem(rawKey("one", item.lineKey))).not.toBeNull();
    setItem.mockRestore();

    const malformedKey = rawKey("one", "manual:broken");
    localStorage.setItem(malformedKey, "{broken");
    act(() => { expect(result.current.add({ ...item, lineKey: "manual:broken", label: "Broken" })).toBe(false); });
    expect(result.current.error).toBe(strings.manualGroceries.outboxStorage);
    expect(localStorage.getItem(malformedKey)).toBe("{broken");
    expect(result.current.entries).toMatchObject([{ item, status: "queued" }]);
  });

  it("reports denied storage reads without erasing pending data", () => {
    localStorage.setItem(rawKey("one", item.lineKey), JSON.stringify({ item, status: "queued", createdAt: 1 }));
    const getItem = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("denied"); });
    const { result, unmount } = renderHook(() => useManualShoppingOutbox("one", false, true, refresh));
    expect(result.current.entries).toHaveLength(0);
    expect(result.current.error).toBe(strings.manualGroceries.outboxStorage);
    unmount();
    getItem.mockRestore();
    expect(JSON.parse(localStorage.getItem(rawKey("one", item.lineKey))!)).toMatchObject({ item, status: "queued" });
  });
});
