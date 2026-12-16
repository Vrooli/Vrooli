import { useCallback, useEffect, useRef } from "react";
import {
  saveWorkspaceLayout,
  updateWorkspacePane,
  createTabGroup,
  updateTabGroup,
  deleteTabGroup,
  type WorkspacePaneDTO,
  type TabGroupDTO,
} from "../api/workspace";
import { enqueueWorkspaceWrite } from "./workspaceWrites";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { publishActionFailureNotice } from "../lib/errors";

function syncInBackground(
  operation: string,
  write: () => Promise<unknown>,
  context: Record<string, string | number | boolean>,
  retry?: () => Promise<unknown>,
): void {
  void write().catch((error: unknown) => {
    publishActionFailureNotice(operation, error, context, retry);
  });
}

function syncLatestGroupState(id: string): Promise<unknown> {
  return enqueueWorkspaceWrite(`group:${id}`, async () => {
    const group = useWorkspaceStore.getState().groups.find((item) => item.id === id);
    if (!group) return;
    return updateTabGroup(id, {
      name: group.name,
      color: group.color,
      is_collapsed: group.isCollapsed,
    });
  });
}

function savePane(id: string, update: Partial<Omit<WorkspacePaneDTO, "session_id">>) {
  return enqueueWorkspaceWrite(`pane:${id}`, () => updateWorkspacePane(id, update));
}

/** Debounce delay (ms) for pane reorder saves. */
const REORDER_DEBOUNCE_MS = 300;

/**
 * Syncs optimistic workspace preferences and ordering, logging every rejected
 * write through the shared client failure contract. Lifecycle operations that
 * gate a visible state transition remain awaitable.
 */
export function useWorkspaceSync() {
  const reorderTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pendingOrder = useRef<{ active_pane: string | null; pane_order: string[] } | null>(null);
  const flushPaneOrder = useCallback(() => {
    const pending = pendingOrder.current;
    pendingOrder.current = null;
    if (!pending) return;
    syncInBackground("workspace.pane_order.sync", () => enqueueWorkspaceWrite("order", () => saveWorkspaceLayout(pending)), {
      pane_count: pending.pane_order.length,
    });
  }, []);
  useEffect(() => () => {
    if (reorderTimer.current) clearTimeout(reorderTimer.current);
    reorderTimer.current = null;
    // Persist the user's last reorder even when changing the navigation
    // surface unmounts its owner before the debounce interval expires.
    flushPaneOrder();
  }, [flushPaneOrder]);

  /** Debounced save of pane order + active pane to backend. */
  const syncPaneOrder = useCallback((paneOrder: string[], activePane: string | null) => {
    if (reorderTimer.current) clearTimeout(reorderTimer.current);
    pendingOrder.current = { active_pane: activePane, pane_order: paneOrder };
    reorderTimer.current = setTimeout(() => {
      reorderTimer.current = null;
      flushPaneOrder();
    }, REORDER_DEBOUNCE_MS);
  }, [flushPaneOrder]);

  /**
   * Persist the outcome of a pane move: the new order, plus the moved pane's
   * group and color, which a drop can change (see the store's
   * groupIdForDropPosition / withGroupAssigned).
   *
   * Every reorder surface — sidebar grip, tab strip, grid arrange-drag, the
   * touch context menu's Move Up/Down — funnels through here so none of them
   * can persist an order while silently dropping the membership change that
   * came with it. Reads the store directly because the caller has just
   * mutated it and any props it holds are a render behind.
   */
  const syncPaneMove = useCallback((sessionId: string) => {
    const { panes, activePane } = useWorkspaceStore.getState();
    syncPaneOrder(panes.map((pane) => pane.sessionId), activePane);
    const moved = panes.find((pane) => pane.sessionId === sessionId);
    if (!moved) return;
    const update = {
      group_id: moved.groupId,
      header_color: moved.headerColor,
    };
    syncInBackground("workspace.pane_move.sync", () => savePane(sessionId, update), { session_id: sessionId });
  }, [syncPaneOrder]);

  /** Immediate save of a single pane's metadata. */
  const syncPaneUpdate = useCallback(
    (sessionId: string, update: Partial<Omit<WorkspacePaneDTO, "session_id">>) => {
      syncInBackground("workspace.pane_update.sync", () => savePane(sessionId, update), { session_id: sessionId });
    },
    [],
  );

  /** Awaitable bulk save of the same metadata patch to many panes. Returns
   *  the session ids whose save failed so the caller can surface the partial
   *  failure (unlike the fire-and-forget single-pane path). */
  const syncPaneUpdates = useCallback(
    async (
      sessionIds: string[],
      update: Partial<Omit<WorkspacePaneDTO, "session_id">>,
    ): Promise<string[]> => {
      const results = await Promise.allSettled(
        sessionIds.map((id) => savePane(id, update)),
      );
      const failed: string[] = [];
      results.forEach((result, i) => {
        if (result.status === "rejected") {
          const id = sessionIds[i];
          if (id) failed.push(id);
          if (id) publishActionFailureNotice("workspace.pane_updates.sync", result.reason, { session_id: id });
        }
      });
      return failed;
    },
    [],
  );

  /** Immediate save of active pane change. */
  const syncActivePane = useCallback((paneOrder: string[], activePane: string | null) => {
    // Focusing a pane must never replay an old order from this device.
    if (pendingOrder.current) pendingOrder.current.active_pane = activePane;
    const layout = { active_pane: activePane, pane_order: [] };
    syncInBackground("workspace.active_pane.sync", () => enqueueWorkspaceWrite("order", () => saveWorkspaceLayout(layout)), { pane_count: paneOrder.length });
  }, []);

  /** Create a group on the backend and return the server-generated group. */
  const syncCreateGroup = useCallback(
    async (name: string, color: string): Promise<TabGroupDTO> => {
      return createTabGroup({ name, color });
    },
    [],
  );

  /** Persist the latest local group state in order, so retries cannot replay stale edits. */
  const syncUpdateGroup = useCallback(
    (id: string) => {
      const write = () => syncLatestGroupState(id);
      syncInBackground("workspace.group_update.sync", write, { group_id: id }, write);
    },
    [],
  );

  /** Delete a group on the backend. */
  const syncDeleteGroup = useCallback((id: string) => {
    return deleteTabGroup(id);
  }, []);

  return {
    syncPaneOrder,
    syncPaneMove,
    syncPaneUpdate,
    syncPaneUpdates,
    syncActivePane,
    syncCreateGroup,
    syncUpdateGroup,
    syncDeleteGroup,
  };
}
