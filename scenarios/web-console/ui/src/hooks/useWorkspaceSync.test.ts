import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { saveWorkspaceLayout } from "../api/workspace";
import { useWorkspaceSync } from "./useWorkspaceSync";

vi.mock("../api/workspace", () => ({
  saveWorkspaceLayout: vi.fn(), updateWorkspacePane: vi.fn(), createTabGroup: vi.fn(),
  updateTabGroup: vi.fn(), deleteTabGroup: vi.fn(),
}));

describe("workspace reorder persistence lifecycle", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(saveWorkspaceLayout).mockReset().mockResolvedValue(undefined);
  });
  afterEach(() => { vi.useRealTimers(); });

  it("does not overwrite another device's order on focus", async () => {
    const { result } = renderHook(() => useWorkspaceSync());
    await act(async () => result.current.syncActivePane(["a", "b"], "b"));
    expect(saveWorkspaceLayout).toHaveBeenCalledWith({ active_pane: "b", pane_order: [] });
  });

  it("debounces to the latest order and does not save twice after completion", async () => {
    const { result, unmount } = renderHook(() => useWorkspaceSync());
    act(() => {
      result.current.syncPaneOrder(["a", "b"], "a");
      result.current.syncPaneOrder(["b", "a"], "b");
    });
    expect(saveWorkspaceLayout).not.toHaveBeenCalled();
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(saveWorkspaceLayout).toHaveBeenCalledTimes(1);
    expect(saveWorkspaceLayout).toHaveBeenCalledWith({ active_pane: "b", pane_order: ["b", "a"] });
    unmount();
    expect(saveWorkspaceLayout).toHaveBeenCalledTimes(1);
  });

  it("flushes the final order on unmount and leaves no delayed backend write", async () => {
    const { result, unmount } = renderHook(() => useWorkspaceSync());
    act(() => { result.current.syncPaneOrder(["b", "a"], "b"); });
    unmount();
    expect(saveWorkspaceLayout).toHaveBeenCalledTimes(1);
    expect(saveWorkspaceLayout).toHaveBeenCalledWith({ active_pane: "b", pane_order: ["b", "a"] });
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(saveWorkspaceLayout).toHaveBeenCalledTimes(1);
  });

  it("handles a failed final flush without leaving an unhandled rejection", async () => {
    const error = new Error("offline");
    vi.mocked(saveWorkspaceLayout).mockRejectedValueOnce(error);
    const log = vi.spyOn(console, "error").mockImplementation(() => {});
    const { result, unmount } = renderHook(() => useWorkspaceSync());
    act(() => { result.current.syncPaneOrder(["a"], "a"); });
    await act(async () => { unmount(); await Promise.resolve(); });
    const record = JSON.parse(String(log.mock.calls[0]?.[0])) as Record<string, unknown>;
    expect(record).toMatchObject({
      event: "web_console_action_failure",
      operation: "workspace.pane_order.sync",
      category: "internal",
    });
    log.mockRestore();
  });
});

it("serializes edits to a pane across separate workspace surfaces", async () => {
  const { updateWorkspacePane } = await import("../api/workspace");
  const { waitForWorkspaceWrites } = await import("./workspaceWrites");
  let finish = () => {};
  const first = new Promise<void>(resolve => { finish = () => resolve(); });
  const pane = {
    session_id: "a", name: "Build", group_id: "team", sort_order: 0,
    header_color: "", theme_id: "", font_size: 14, supports_messages_view: false, manually_unread: false,
  };
  vi.mocked(updateWorkspacePane).mockImplementationOnce(async () => {
    await first;
    return pane;
  }).mockResolvedValueOnce(pane);
  const sidebar = renderHook(() => useWorkspaceSync());
  const settings = renderHook(() => useWorkspaceSync());
  sidebar.result.current.syncPaneUpdate("a", { group_id: "team" });
  settings.result.current.syncPaneUpdate("a", { name: "Build" });
  expect(updateWorkspacePane).toHaveBeenCalledTimes(1);
  finish();
  await waitForWorkspaceWrites();
  expect(updateWorkspacePane).toHaveBeenLastCalledWith("a", { name: "Build" });
});
