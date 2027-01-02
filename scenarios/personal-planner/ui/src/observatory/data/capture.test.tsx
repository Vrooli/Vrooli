import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { WorkItemListScope, WorkTriageState } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useCommitCapture, useRecentCaptures } from "./capture";
import { calendarKeys, captureKeys, inboxKeys, PLAN_FRESH_MS, reviewKeys, workKeys } from "./queryKeys";
import { useActiveWork } from "./work";
import { useWorkspaceProfile } from "./settings";

const rpc = vi.hoisted(() => ({
  captureWork: vi.fn(), undoWorkCommand: vi.fn(), listWorkItems: vi.fn(), getProfile: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (original) => ({
  ...await original<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

let client: QueryClient;
function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

const item = (id: string, seconds: bigint) => ({
  id, title: id, createdAt: { seconds, nanos: 0 }, triageState: WorkTriageState.INBOX,
});

beforeEach(() => {
  vi.resetAllMocks();
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", revision: 1n } });
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
});
afterEach(() => { cleanup(); client.clear(); });

describe("capture over the active plan", () => {
  it("projects recent editable Inbox items from the same active read as Today", async () => {
    rpc.listWorkItems.mockResolvedValue({ workItems: [
      item("old", 1n), item("new", 4n), item("middle", 3n), item("older", 2n),
      { ...item("external", 10n), originRef: "source" }, { ...item("locked", 11n), readOnly: true },
      { ...item("placed", 12n), triageState: WorkTriageState.PLANNED },
    ] });
    const page = renderHook(useActiveWork, { wrapper });
    await waitFor(() => expect(page.result.current.data?.size).toBe(7));
    const palette = renderHook(useRecentCaptures, { wrapper });
    expect(palette.result.current.map((v) => v.id)).toEqual(["new", "middle", "older"]);
    expect(rpc.listWorkItems).toHaveBeenCalledTimes(1);
    expect(rpc.listWorkItems).toHaveBeenCalledWith({ scope: WorkItemListScope.ACTIVE, limit: 1000 });
    expect(page.result.current.data?.get("external")?.title).toBe("external");
  });

  it("rechecks invalidated, aged and previously unobserved reads", async () => {
    const page = renderHook(useWorkspaceProfile, { wrapper });
    await waitFor(() => expect(page.result.current.isSuccess).toBe(true));
    const first = renderHook(useWorkspaceProfile, { wrapper });
    expect(rpc.getProfile).toHaveBeenCalledTimes(1);
    first.unmount();
    const key = ["workspace", "profile"];
    await act(async () => { await client.invalidateQueries({ queryKey: key, refetchType: "none" }); });
    const invalid = renderHook(useWorkspaceProfile, { wrapper });
    await waitFor(() => expect(invalid.result.current.isFetching).toBe(false));
    expect(rpc.getProfile).toHaveBeenCalledTimes(2);
    invalid.unmount();
    client.setQueryData(key, client.getQueryData(key), { updatedAt: Date.now() - PLAN_FRESH_MS - 1000 });
    const old = renderHook(useWorkspaceProfile, { wrapper });
    await waitFor(() => expect(old.result.current.isFetching).toBe(false));
    expect(rpc.getProfile).toHaveBeenCalledTimes(3);
    old.unmount();
    page.unmount();
    renderHook(useWorkspaceProfile, { wrapper });
    expect(rpc.getProfile).toHaveBeenCalledTimes(4);
  });

  it("refreshes changed projections after capture and undo without rereading settings", async () => {
    rpc.listWorkItems.mockResolvedValueOnce({ workItems: [] }).mockResolvedValueOnce({ workItems: [item("saved", 2n)] });
    rpc.captureWork.mockResolvedValue({ workItem: item("saved", 2n), undoToken: "undo" });
    rpc.undoWorkCommand.mockResolvedValue({});
    const keep = [reviewKeys.reminderSettings, workKeys.finished, workKeys.promises, ["workspace", "profile"], ["workspace", "preferences"]];
    const refresh = [calendarKeys.capacityAll, calendarKeys.feedAll, inboxKeys.count, reviewKeys.root, captureKeys.fit, captureKeys.search];
    for (const key of [...refresh, ...keep]) client.setQueryData(key, "cached");
    const page = renderHook(useActiveWork, { wrapper });
    await waitFor(() => expect(page.result.current.data?.size).toBe(0));
    const palette = renderHook(() => ({ commit: useCommitCapture(), recent: useRecentCaptures() }), { wrapper });
    const captured = await act(() => palette.result.current.commit({ title: "saved", minutes: 30, dueDate: "", goalId: "" }));
    await waitFor(() => {
      expect(palette.result.current.recent[0]?.id).toBe("saved");
      expect(page.result.current.data?.has("saved")).toBe(true);
    });
    for (const key of refresh) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    for (const key of keep) expect(client.getQueryState(key)?.isInvalidated).toBe(false);
    expect(rpc.listWorkItems).toHaveBeenCalledTimes(2);
    await act(async () => { await captured.undo?.(); });
    await waitFor(() => {
      expect(page.result.current.data?.size).toBe(0);
      expect(palette.result.current.recent).toEqual([]);
    });
    expect(rpc.listWorkItems).toHaveBeenCalledTimes(3);
    expect(rpc.undoWorkCommand).toHaveBeenCalledWith({ undoToken: "undo" });
  });
});
