import type { SessionActivityView } from "../../api/sessionActivity";
import { sessionAttentionState, sessionNeedsAttentionInbox } from "../../lib/sessionAttention";

export type SessionAttentionCategory = "needs-you" | "done" | "unread";

export interface SessionAttentionEntry {
  sessionId: string;
  name: string;
  groupName?: string;
  category: SessionAttentionCategory;
  destination: "messages" | "terminal";
  unreadCount: number;
  manuallyUnread: boolean;
  activity?: SessionActivityView;
}

interface AttentionPane {
  sessionId: string;
  name: string;
  groupId: string | null;
  manuallyUnread?: boolean;
  supportsMessagesView?: boolean;
}

/** Build actionable session rows only from the shipped activity and unread signals. */
export function buildSessionAttentionQueue(
  panes: readonly AttentionPane[],
  activities: Readonly<Record<string, SessionActivityView | undefined>>,
  unreadCounts: Readonly<Record<string, number>>,
  groupNames: Readonly<Record<string, string>> = {},
): SessionAttentionEntry[] {
  const categoryRank: Record<SessionAttentionCategory, number> = { "needs-you": 0, done: 1, unread: 2 };
  return panes.flatMap<SessionAttentionEntry>((pane) => {
    const activity = activities[pane.sessionId];
    const unreadCount = Math.max(0, unreadCounts[pane.sessionId] ?? 0);
    const manuallyUnread = pane.manuallyUnread === true;
    const status = sessionAttentionState(activity?.state, unreadCount, activity?.confidence, activity?.source);
    if (!sessionNeedsAttentionInbox(status, unreadCount, manuallyUnread)) return [];
    const category: SessionAttentionCategory = status === "needs-you"
      ? "needs-you"
      : status === "done"
        ? "done"
        : "unread";
    return [{
      sessionId: pane.sessionId,
      name: pane.name,
      ...(pane.groupId && groupNames[pane.groupId] ? { groupName: groupNames[pane.groupId] } : {}),
      category,
      destination: pane.supportsMessagesView ? "messages" : "terminal",
      unreadCount,
      manuallyUnread,
      ...(activity ? { activity } : {}),
    }];
  }).sort((a, b) => categoryRank[a.category] - categoryRank[b.category]);
}
