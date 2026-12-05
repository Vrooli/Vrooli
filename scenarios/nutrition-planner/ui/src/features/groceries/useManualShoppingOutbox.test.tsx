import { Code, ConnectError } from "@connectrpc/connect";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import type { ManualShoppingInput } from "../../api/planning";
import { strings } from "../../consts/strings";

const addManualShoppingItem = vi.hoisted(() => vi.fn<(workspaceId: string, item: ManualShoppingInput) => Promise<void>>());
vi.mock("../../api/planning", () => ({ addManualShoppingItem }));

import { useManualShoppingOutbox } from "./useManualShoppingOutbox";

const item = { lineKey: "manual:soap", label: "Dish soap", amount: "2", unit: "bottle", aisle: "household" };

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
});
