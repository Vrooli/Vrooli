import type { SessionInfo } from "../api/sessions";
import type { WorkspaceLayoutDTO } from "../api/workspace";
import { defaultPaneName } from "../lib/paneName";
import { orderPanesByGroupBlocks } from "../lib/workspaceNavigation";
import { useWorkspaceStore, type PaneMetadata } from "../stores/useWorkspaceStore";
import { roleFromDTO } from "./useRoleActions";

type Workspace = ReturnType<typeof useWorkspaceStore.getState>;

// Keep local changes made after a read began. Unchanged rows take the
// server's values, including an explicit move out of a group.
function mergeRows<T extends object>(remote: T[], current: T[], baseline: T[], key: (item: T) => string) {
  const before = new Map(baseline.map(item => [key(item), item]));
  const now = new Map(current.map(item => [key(item), item]));
  const result: T[] = [];
  for (const row of remote) {
    const id = key(row);
    const local = now.get(id);
    const original = before.get(id);
    if (!original) result.push(local ?? row);
    else if (local === original) result.push(row);
    else if (local) {
      // A concurrent local rename must not mask a remote group move.
      const merged = { ...row };
      for (const field of Object.keys(local) as (keyof T)[]) {
        if (local[field] !== original[field]) merged[field] = local[field];
      }
      result.push(merged);
    }
    now.delete(id);
  }
  for (const [id, local] of now) {
    if (local !== before.get(id)) result.push(local);
  }
  return result;
}

function paneName(session: SessionInfo, name: string) {
  const saved = name?.trim();
  const shell = session.shell.split("/").pop();
  // Legacy clients wrote these defaults even for explicitly labelled sessions.
  if (!saved || saved === "terminal" || saved === shell || saved === session.shell) {
    return defaultPaneName(session);
  }
  return saved;
}

export function applyWorkspaceLayout(
  layout: WorkspaceLayoutDTO | null,
  sessions: SessionInfo[],
  { initial, deepLinkSession, supportsMessages, baseline }: {
    initial: boolean;
    deepLinkSession?: string | null;
    supportsMessages: (session: SessionInfo) => boolean;
    baseline?: Workspace;
  },
) {
  const store = useWorkspaceStore.getState();
  const live = new Map(sessions.map(session => [session.id, session]));
  const current = new Map(store.panes.map(p => [p.sessionId, p]));
  const panes: PaneMetadata[] = [];
  const seen = new Set<string>();
  for (const pane of layout?.panes ?? []) {
    const session = live.get(pane.session_id);
    if (!session) continue;
    seen.add(session.id);

    panes.push({
      sessionId: session.id,
      name: paneName(session, pane.name),
      headerColor: pane.header_color || store.defaultHeaderColor,
      themeId: pane.theme_id || store.defaultThemeId,
      fontSize: pane.font_size || store.defaultFontSize,
      groupId: pane.group_id,
      supportsMessagesView: pane.supports_messages_view || supportsMessages(session),
      manuallyUnread: pane.manually_unread ?? false,
    });
  }
  // Session and layout reads are separate snapshots. Absence of a row
  // cannot establish a rename or ungroup, and must never trigger a write.
  for (const session of sessions) {
    if (seen.has(session.id)) continue;
    const local = current.get(session.id);
    panes.push(local ? { ...local, name: paneName(session, local.name) } : {
      sessionId: session.id,
      name: defaultPaneName(session),
      headerColor: store.defaultHeaderColor,
      themeId: store.defaultThemeId,
      fontSize: store.defaultFontSize,
      groupId: null,
      supportsMessagesView: supportsMessages(session),
      manuallyUnread: false,
    });
  }
  // Workspace owns removal so it can clean up input buffers, roles and
  // empty groups. Scratch panes are device-local and absent from live.
  if (!initial) panes.push(...store.panes.filter(p => !live.has(p.sessionId)));
  const merged = mergeRows(panes, store.panes, baseline?.panes ?? (initial ? [] : store.panes), p => p.sessionId);
  const activePane = initial
    ? deepLinkSession || store.activePane || (layout && live.has(layout.active_pane) ? layout.active_pane : null) || merged[0]?.sessionId || null
    : store.activePane;
  const next: Partial<Workspace> = { panes: orderPanesByGroupBlocks(merged), activePane };
  if (layout) {
    const groups = layout.groups.map(g => ({
      id: g.id, name: g.name, color: g.color, isCollapsed: g.is_collapsed,
    }));
    const roles = layout.roles.map(dto => {
      const role = roleFromDTO(dto);
      return role.sessionId && !live.has(role.sessionId) ? { ...role, sessionId: null } : role;
    });
    next.groups = mergeRows(groups, store.groups, baseline?.groups ?? (initial ? [] : store.groups), g => g.id);
    next.roles = mergeRows(roles, store.roles, baseline?.roles ?? (initial ? [] : store.roles), r => r.id);
  }
  useWorkspaceStore.setState(next);
}
