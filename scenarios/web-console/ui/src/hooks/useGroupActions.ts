import { useCallback } from "react";
import { useWorkspaceStore, type RoleMeta, type TabGroupMeta } from "../stores/useWorkspaceStore";
import { useWorkspaceSync } from "./useWorkspaceSync";
import { nextGroupColor } from "../lib/paneColor";
import { captureGroupSnapshot, isGroupClosable } from "../lib/groupLifecycle";
import { logActionFailure, publishActionFailureNotice } from "../lib/errors";
import { restoreTabGroup } from "../api/workspace";

// [REQ:P0-014c] Group Assignment And Administration Split
// [REQ:P0-014f] Group Auto-Close With Undo

/** How long a closed group stays undoable. */
export const UNDO_WINDOW_MS = 10_000;

/**
 * Shared tab-group operations, each pairing the local store mutation with its
 * backend sync. One implementation serves the Manage Groups drawer, sidebar,
 * SessionSidebar, and launcher, so group lifecycle rules stay in one place.
 */
export function useGroupActions() {
  const addGroup = useWorkspaceStore((s) => s.addGroup);
  const removeGroup = useWorkspaceStore((s) => s.removeGroup);
  const setPaneGroup = useWorkspaceStore((s) => s.setPaneGroup);
  const setClosedGroupUndo = useWorkspaceStore((s) => s.setClosedGroupUndo);
  const setGroupCloseFailure = useWorkspaceStore((s) => s.setGroupCloseFailure);
  const setGroupRestoreFailure = useWorkspaceStore((s) => s.setGroupRestoreFailure);
  const applyRestoredGroup = useWorkspaceStore((s) => s.applyRestoredGroup);
  const toggleCollapsedInStore = useWorkspaceStore((s) => s.toggleGroupCollapsed);
  const { syncCreateGroup, syncDeleteGroup, syncUpdateGroup, syncPaneMove } = useWorkspaceSync();

  /**
   * Flip a group's collapsed state and persist it.
   *
   * Collapse is server-hydrated on reload (useSessionManager reads
   * group.is_collapsed), so a toggle that only touched the store looked like
   * it had not persisted at all: every group sprang back open on refresh.
   * Reads the group back from the store rather than negating a prop, because
   * the caller has just mutated it and any value it holds is a render behind.
   */
  const toggleGroupCollapsed = useCallback((groupId: string) => {
    toggleCollapsedInStore(groupId);
    const group = useWorkspaceStore.getState().groups.find((g) => g.id === groupId);
    if (!group) return;
    syncUpdateGroup(groupId);
  }, [toggleCollapsedInStore, syncUpdateGroup]);

  /**
   * Assign a pane to a group. The store repositions it into the group's block
   * and may seed its color from the group, so this syncs the order and the
   * pane patch together via syncPaneMove.
   */
  const assignPaneToGroup = useCallback((sessionId: string, groupId: string) => {
    setPaneGroup(sessionId, groupId);
    syncPaneMove(sessionId);
  }, [setPaneGroup, syncPaneMove]);

  /**
   * Clear one pane's group membership. Also a move: the pane leaves the
   * group's block, so the surviving members must stay contiguous.
   */
  const removePaneFromGroup = useCallback((sessionId: string) => {
    setPaneGroup(sessionId, null);
    syncPaneMove(sessionId);
  }, [setPaneGroup, syncPaneMove]);

  /**
   * Server-first group creation with a caller-chosen name.
   *
   * The name is a parameter because a group named for its work is the whole
   * point: creating "New Group" and making the operator rename it is two
   * steps where one would do.
   */
  const createNamedGroup = useCallback(async (name: string): Promise<TabGroupMeta> => {
    const existing = useWorkspaceStore.getState().groups;
    try {
      const serverGroup = await syncCreateGroup(
        name.trim() || "New Group",
        nextGroupColor(existing.map((g) => g.color)),
      );
      const group: TabGroupMeta = {
        id: serverGroup.id,
        name: serverGroup.name,
        color: serverGroup.color,
        isCollapsed: false,
      };
      addGroup(group);
      return group;
    } catch (error) {
      publishActionFailureNotice("workspace.group.create", error, {});
      throw error;
    }
  }, [syncCreateGroup, addGroup]);

  /** The unnamed case the drawer's "New group" button still wants. */
  const createGroup = useCallback(() => createNamedGroup("New Group"), [createNamedGroup]);

  /**
   * Close a group, keeping everything needed to put it back.
   *
   * The snapshot is captured BEFORE anything is deleted. Deleting first and
   * reconstructing afterwards would lose the roles, which cascade in the
   * database and cannot be read back once the group is gone.
   */
  const closeGroup = useCallback(async (groupId: string): Promise<boolean> => {
    const { groups, panes, roles } = useWorkspaceStore.getState();
    const snapshot = captureGroupSnapshot(groupId, groups, panes, roles);
    if (!snapshot) return true;
    try {
      // DeleteGroup clears pane membership and cascades roles in one server
      // transaction. Wait for confirmation before removing the local copy or
      // offering undo, so a refused delete cannot look like success.
      await syncDeleteGroup(groupId);
    } catch (error) {
      setGroupCloseFailure({ groupId, error: logActionFailure("workspace.group.close", error, { group_id: groupId }) });
      return false;
    }
    const failure = useWorkspaceStore.getState().groupCloseFailure;
    if (failure?.groupId === groupId) setGroupCloseFailure(null);
    removeGroup(groupId);
    setClosedGroupUndo(snapshot);
    return true;
  }, [removeGroup, setClosedGroupUndo, setGroupCloseFailure, syncDeleteGroup]);

  /**
   * Put back the most recently closed group.
   *
   * Sends one aggregate operation. The snapshot's stable group ID is also the
   * idempotency key, and role IDs remain stable across a retry after a lost
   * response. Local state changes only after canonical server state returns.
   */
  const restoreClosedGroup = useCallback(async (): Promise<void> => {
    const snapshot = useWorkspaceStore.getState().closedGroupUndo;
    if (!snapshot) return;

    try {
      const restored = await restoreTabGroup({
        operation_key: snapshot.operationKey,
        group: {
          id: snapshot.group.id,
          name: snapshot.group.name,
          color: snapshot.group.color,
          sort_order: snapshot.sortIndex,
          is_collapsed: snapshot.group.isCollapsed,
        },
        roles: snapshot.roles.map((role) => ({
          id: role.id,
          group_id: snapshot.group.id,
          label: role.label,
          command: role.command,
          working_dir: role.workingDir,
          incoming_prompt: role.incomingPrompt,
          backend: role.backend,
          target_id: role.targetId,
          // A role whose pane disappeared returns to waiting.
          session_id: livePaneFor(role) ? role.sessionId : null,
          sort_order: role.sortOrder,
        })),
        member_session_ids: snapshot.memberSessionIds,
      });
      const group: TabGroupMeta = {
        id: restored.group.id,
        name: restored.group.name,
        color: restored.group.color,
        isCollapsed: restored.group.is_collapsed,
      };
      const roles: RoleMeta[] = restored.roles.map((role) => ({
        id: role.id,
        groupId: role.group_id,
        label: role.label,
        command: role.command,
        workingDir: role.working_dir,
        incomingPrompt: role.incoming_prompt,
        backend: role.backend,
        targetId: role.target_id,
        sessionId: role.session_id,
        sortOrder: role.sort_order,
      }));
      applyRestoredGroup(group, roles, restored.panes.map((pane) => pane.session_id), snapshot.sortIndex);
    } catch (error) {
      setGroupRestoreFailure({
        operationKey: snapshot.operationKey,
        error: logActionFailure("workspace.group.restore", error, { operation_id: snapshot.operationKey }),
      });
    }
  }, [applyRestoredGroup, setGroupRestoreFailure]);

  const dismissClosedGroupUndo = useCallback(() => {
    setClosedGroupUndo(null);
    setGroupRestoreFailure(null);
  }, [setClosedGroupUndo, setGroupRestoreFailure]);

  /**
   * Close a group if, and only if, it is finished.
   *
   * Scoped to ONE group id on purpose: this runs whenever a pane goes away,
   * and a scan across every group would cost on every session change.
   */
  const closeGroupIfFinished = useCallback((groupId: string | null) => {
    if (!groupId) return;
    const { autoCloseEmptyGroups, groups, panes, roles } = useWorkspaceStore.getState();
    if (!autoCloseEmptyGroups) return;
    if (!groups.some((g) => g.id === groupId)) return;
    if (!isGroupClosable(groupId, panes, roles)) return;
    void closeGroup(groupId);
  }, [closeGroup]);

  return {
    assignPaneToGroup,
    removePaneFromGroup,
    closeGroup,
    closeGroupIfFinished,
    restoreClosedGroup,
    dismissClosedGroupUndo,
    createGroup,
    createNamedGroup,
    toggleGroupCollapsed,
  };
}

/** True when the role's session still has a pane, so it can come back running. */
function livePaneFor(role: RoleMeta): boolean {
  if (!role.sessionId) return false;
  return useWorkspaceStore.getState().panes.some((p) => p.sessionId === role.sessionId);
}
