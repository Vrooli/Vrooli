import { useShallow } from "zustand/react/shallow";
import { countSessionAttentionInboxItems, sessionAttentionState } from "../lib/sessionAttention";
import { getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";

export interface AttentionInboxCounts {
  totalCount: number;
  approvalsPendingCount: number;
  sessionAttentionCount: number;
}

/** Shared attention-inbox totals for the sidebar entry and its collapsed badge. */
export function useAttentionInboxCounts(approvalsPendingCount: number): AttentionInboxCounts {
  const panes = useWorkspaceStore((state) => state.panes);
  const activity = useSessionActivityStore(useShallow((state) => panes.flatMap(({ sessionId }) => {
    const session = state.activities[sessionId];
    return [session?.state, session?.confidence, session?.source];
  })));
  const unreadCounts = useConversationStore(useShallow((state) => panes.map((pane) => getSessionUnreadCount(state, pane.sessionId))));
  const sessionAttentionCount = countSessionAttentionInboxItems(panes.map((pane, index) => ({
    state: sessionAttentionState(
      activity[index * 3] as Parameters<typeof sessionAttentionState>[0],
      unreadCounts[index] ?? 0,
      Number(activity[index * 3 + 1] ?? 0),
      activity[index * 3 + 2] as Parameters<typeof sessionAttentionState>[3],
    ),
    unreadCount: unreadCounts[index] ?? 0,
    manuallyUnread: pane.manuallyUnread,
  })));
  return {
    totalCount: approvalsPendingCount + sessionAttentionCount,
    approvalsPendingCount,
    sessionAttentionCount,
  };
}
