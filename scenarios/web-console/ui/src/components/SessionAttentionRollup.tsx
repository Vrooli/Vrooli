import { memo } from "react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { strings } from "../consts/strings";
import { sessionAttentionRollup, sessionAttentionState, type SessionAttentionState } from "../lib/sessionAttention";
import { getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";

const ORDER: SessionAttentionState[] = ["needs-you", "done", "working", "idle", "unknown"];
const LABELS = {
  "needs-you": strings.sessionAttention.needsYou,
  done: strings.sessionAttention.done,
  working: strings.sessionAttention.working,
  idle: strings.sessionAttention.idle,
  unknown: strings.sessionAttention.unknown,
} as const;
const MARKS: Record<Exclude<SessionAttentionState, "unknown">, string> = {
  "needs-you": "!", done: "✓", working: "↻", idle: "·",
};

/** Compact, text-coded group counts; subscriptions are limited to member sessions. */
export const SessionAttentionRollup = memo(function SessionAttentionRollup({
  sessions,
}: {
  sessions: Array<{ sessionId: string; manuallyUnread: boolean }>;
}) {
  const { t } = useTranslation();
  const ids = sessions.map((session) => session.sessionId);
  const activities = useSessionActivityStore(useShallow((state) => ids.flatMap((id) => {
    const activity = state.activities[id];
    return [activity?.state, activity?.confidence, activity?.source];
  })));
  const unreadCounts = useConversationStore(useShallow((state) => ids.map((id) => getSessionUnreadCount(state, id))));
  const rollup = sessionAttentionRollup(sessions.map((session, index) => ({
    state: sessionAttentionState(
      activities[index * 3] as Parameters<typeof sessionAttentionState>[0],
      unreadCounts[index] ?? 0,
      Number(activities[index * 3 + 1] ?? 0),
      activities[index * 3 + 2] as Parameters<typeof sessionAttentionState>[3],
    ),
    unreadCount: unreadCounts[index] ?? 0,
    manuallyUnread: session.manuallyUnread,
  })));
  if (!sessions.length) return null;
  const description = ORDER.filter((state) => rollup.counts[state] > 0)
    .map((state) => `${t(LABELS[state])} ${String(rollup.counts[state])}`).join(", ");
  const unreadDescription = rollup.unreadSessions > 0
    ? `, ${t(strings.sessionAttention.unreadReplies, { count: rollup.unreadReplies })}, ${t(strings.sessionAttention.manualUnread)} ${String(rollup.manuallyUnreadSessions)}`
    : "";
  return (
    <span
      data-testid="session-attention-rollup"
      role="img"
      aria-label={`${description}${unreadDescription}`}
      title={`${description}${unreadDescription}`}
      className="inline-flex shrink-0 items-center gap-1 text-[10px] font-medium text-current"
    >
      {ORDER.filter((state) => rollup.counts[state] > 0).map((state) => (
        <span key={state} data-attention-state={state} aria-hidden="true">
          {state === "unknown" ? `${t(LABELS.unknown)} ${String(rollup.counts[state])}` : `${MARKS[state]}${String(rollup.counts[state])}`}
        </span>
      ))}
      {rollup.unreadSessions > 0 && <span data-testid="attention-rollup-unread" aria-hidden="true">U{String(rollup.unreadSessions)}</span>}
    </span>
  );
});
