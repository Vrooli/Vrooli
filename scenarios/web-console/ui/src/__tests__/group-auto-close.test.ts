import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";

import { useGroupActions } from "../hooks/useGroupActions";
import { useWorkspaceStore, type PaneMetadata, type RoleMeta, type TabGroupMeta } from "../stores/useWorkspaceStore";

// [REQ:P0-014f] Group Auto-Close With Undo

const mockRestoreTabGroup = vi.fn();
const mockDeleteTabGroup = vi.fn().mockResolvedValue(undefined);
const mockUpdateWorkspacePane = vi.fn().mockResolvedValue(undefined);

vi.mock("../api/workspace", () => ({
  saveWorkspaceLayout: vi.fn().mockResolvedValue(undefined),
  updateWorkspacePane: (...args: unknown[]) => mockUpdateWorkspacePane(...args) as unknown,
  restoreTabGroup: (...args: unknown[]) => mockRestoreTabGroup(...args) as unknown,
  updateTabGroup: vi.fn().mockResolvedValue(undefined),
  deleteTabGroup: (...args: unknown[]) => mockDeleteTabGroup(...args) as unknown,
}));

vi.mock("../api/workspaceRoles", () => ({
  createRole: vi.fn().mockResolvedValue({}),
  updateRole: vi.fn().mockResolvedValue({}),
  deleteRole: vi.fn().mockResolvedValue(undefined),
  listRoles: vi.fn().mockResolvedValue([]),
}));

const pane = (sessionId: string, groupId: string | null): PaneMetadata => ({
  sessionId,
  name: sessionId,
  headerColor: "transparent",
  themeId: "default",
  fontSize: 14,
  groupId,
  supportsMessagesView: false,
  manuallyUnread: false,
});

const role = (id: string, groupId: string, sessionId: string | null = null): RoleMeta => ({
  id,
  groupId,
  label: id,
  command: "agent",
  workingDir: "",
  incomingPrompt: "Do {{payload}}",
  backend: "",
  targetId: "",
  sessionId,
  sortOrder: 0,
});

const group: TabGroupMeta = { id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false };

function seed(overrides: Partial<ReturnType<typeof useWorkspaceStore.getState>> = {}) {
  useWorkspaceStore.setState({
    panes: [],
    groups: [group],
    roles: [],
    activePane: null,
    closedGroupUndo: null,
    autoCloseEmptyGroups: true,
    ...overrides,
  });
}

describe("auto-close", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockRestoreTabGroup.mockImplementation((input: { group: { id: string; name: string; color: string; sort_order: number; is_collapsed: boolean }; roles: Array<Record<string, unknown>>; member_session_ids: string[] }) => Promise.resolve({
      group: input.group,
      roles: input.roles,
      panes: input.member_session_ids.map((session_id) => ({ session_id })),
    }));
    seed();
  });

  it("closes a group with no panes and no waiting roles", async () => {
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished("g1"); });
    await waitFor(() => { expect(useWorkspaceStore.getState().groups).toHaveLength(0); });
    expect(mockDeleteTabGroup).toHaveBeenCalledWith("g1");
  });

  // The exemption is the whole safety argument for closing without asking.
  it("keeps a group that still holds a waiting role", () => {
    seed({ roles: [role("r1", "g1")] });
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished("g1"); });
    expect(useWorkspaceStore.getState().groups).toHaveLength(1);
    expect(mockDeleteTabGroup).not.toHaveBeenCalled();
  });

  it("keeps a group that still holds a pane", () => {
    seed({ panes: [pane("s1", "g1")] });
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished("g1"); });
    expect(useWorkspaceStore.getState().groups).toHaveLength(1);
  });

  it("does nothing when the preference is off", () => {
    seed({ autoCloseEmptyGroups: false });
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished("g1"); });
    expect(useWorkspaceStore.getState().groups).toHaveLength(1);
  });

  it("still closes by hand when the preference is off", async () => {
    seed({ autoCloseEmptyGroups: false });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });
    expect(useWorkspaceStore.getState().groups).toHaveLength(0);
  });

  it("ignores a group id that is already gone", () => {
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished("missing"); });
    expect(mockDeleteTabGroup).not.toHaveBeenCalled();
  });

  it("ignores a null group id", () => {
    const { result } = renderHook(() => useGroupActions());
    act(() => { result.current.closeGroupIfFinished(null); });
    expect(mockDeleteTabGroup).not.toHaveBeenCalled();
  });
});

describe("undo", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockRestoreTabGroup.mockImplementation((input: {
      group: { id: string; name: string; color: string; sort_order: number; is_collapsed: boolean };
      roles: Array<Record<string, unknown>>;
      member_session_ids: string[];
    }) => Promise.resolve({
      group: input.group,
      roles: input.roles,
      panes: input.member_session_ids.map((session_id) => ({ session_id })),
    }));
    seed();
  });

  it("captures the group, its roles, and its members before deleting", async () => {
    seed({ panes: [pane("s1", "g1")], roles: [role("r1", "g1"), role("r2", "g1")] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });

    const snapshot = useWorkspaceStore.getState().closedGroupUndo;
    expect(snapshot?.group.name).toBe("Ship it");
    expect(snapshot?.roles.map((r) => r.id)).toEqual(["r1", "r2"]);
    expect(snapshot?.memberSessionIds).toEqual(["s1"]);
  });

  it("restores the group, every role, and the pane assignments", async () => {
    seed({ panes: [pane("s1", "g1")], roles: [role("r1", "g1"), role("r2", "g1")] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });

    await act(async () => { await result.current.restoreClosedGroup(); });

    const state = useWorkspaceStore.getState();
    expect(state.groups.map((g) => g.name)).toEqual(["Ship it"]);
    expect(state.roles).toHaveLength(2);
    expect(state.panes[0]?.groupId).toBe("g1");
    expect(state.closedGroupUndo).toBeNull();
  });

  it("keeps the snapshot when the replay fails, so the operator can retry", async () => {
    mockRestoreTabGroup.mockRejectedValueOnce(new Error("offline"));
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });
    seed({ roles: [role("r1", "g1")] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });

    await act(async () => { await result.current.restoreClosedGroup(); });
    // The snapshot is the only copy of the group; dropping it here would
    // lose it for good.
    const snapshot = useWorkspaceStore.getState().closedGroupUndo;
    expect(snapshot).not.toBeNull();
    const firstOperationKey = (mockRestoreTabGroup.mock.calls[0]?.[0] as { operation_key: string } | undefined)?.operation_key;
    await act(async () => { await result.current.restoreClosedGroup(); });
    expect((mockRestoreTabGroup.mock.calls[1]?.[0] as { operation_key: string } | undefined)?.operation_key).toBe(firstOperationKey);
    expect(useWorkspaceStore.getState().closedGroupUndo).toBeNull();
    consoleError.mockRestore();
  });

  it("does not resurrect a session that closed during the undo window", async () => {
    seed({ panes: [pane("s1", "g1")], roles: [] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });
    // The session goes away while the banner is up.
    act(() => { useWorkspaceStore.setState({ panes: [] }); });

    await act(async () => { await result.current.restoreClosedGroup(); });
    expect(useWorkspaceStore.getState().panes).toHaveLength(0);
  });

  it("brings a role back waiting when its session is gone", async () => {
    seed({ panes: [], roles: [role("r1", "g1", "dead-session")] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });

    await act(async () => { await result.current.restoreClosedGroup(); });
    expect(mockRestoreTabGroup).toHaveBeenCalledWith(expect.objectContaining({
      roles: [expect.objectContaining({ session_id: null })],
    }));
  });

  it("replaces the undo slot rather than stacking two banners", async () => {
    seed({ groups: [group, { id: "g2", name: "Second", color: "#f00", isCollapsed: false }] });
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });
    await act(async () => { await result.current.closeGroup("g2"); });
    expect(useWorkspaceStore.getState().closedGroupUndo?.group.id).toBe("g2");
  });

  it("clears the slot when dismissed", async () => {
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.closeGroup("g1"); });
    act(() => { result.current.dismissClosedGroupUndo(); });
    expect(useWorkspaceStore.getState().closedGroupUndo).toBeNull();
  });

  it("is a no-op when there is nothing to restore", async () => {
    const { result } = renderHook(() => useGroupActions());
    await act(async () => { await result.current.restoreClosedGroup(); });
    expect(useWorkspaceStore.getState().closedGroupUndo).toBeNull();
  });
});
