import { SESSION_ACTIVITY_CONFIDENCE_FLOOR, type ActivitySource, type ActivityState } from "../api/sessionActivity";

export type SessionAttentionState = "needs-you" | "done" | "working" | "idle" | "unknown";

export interface SessionAttentionSignal {
  state: SessionAttentionState;
  unreadCount: number;
  manuallyUnread: boolean;
}

export interface SessionAttentionRollup {
  counts: Record<SessionAttentionState, number>;
  unreadReplies: number;
  unreadSessions: number;
  manuallyUnreadSessions: number;
}

/** A session appears once in the inbox when it is blocked, done, or unread. */
export function sessionNeedsAttentionInbox(state: SessionAttentionState, unreadCount: number, manuallyUnread: boolean): boolean {
  return state === "needs-you" || state === "done" || unreadCount > 0 || manuallyUnread;
}

export function countSessionAttentionInboxItems(signals: readonly SessionAttentionSignal[]): number {
  return signals.filter((signal) => sessionNeedsAttentionInbox(signal.state, signal.unreadCount, signal.manuallyUnread)).length;
}

export function sessionAttentionRollup(signals: SessionAttentionSignal[]): SessionAttentionRollup {
  const counts: SessionAttentionRollup["counts"] = {
    "needs-you": 0, done: 0, working: 0, idle: 0, unknown: 0,
  };
  let unreadReplies = 0;
  let unreadSessions = 0;
  let manuallyUnreadSessions = 0;
  for (const signal of signals) {
    counts[signal.state] += 1;
    unreadReplies += signal.unreadCount;
    if (signal.unreadCount > 0 || signal.manuallyUnread) unreadSessions += 1;
    if (signal.manuallyUnread) manuallyUnreadSessions += 1;
  }
  return { counts, unreadReplies, unreadSessions, manuallyUnreadSessions };
}

/** Map server activity and the existing unread count to the one UI status. */
export function sessionAttentionState(
  activity: ActivityState | undefined,
  unreadCount: number,
  confidence = 1,
  source?: ActivitySource,
): SessionAttentionState {
  if (!activity || confidence < SESSION_ACTIVITY_CONFIDENCE_FLOOR) return "unknown";
  // Recent output by itself is not proof of agent work. Treating it as working
  // made dots and badges flicker on every terminal write at an idle prompt.
  const effective = activity === "working" && source === "output_clock" ? "idle" : activity;
  if (effective === "waiting") return "needs-you";
  if (effective === "idle" && unreadCount > 0) return "done";
  if (effective === "working") return "working";
  if (effective === "idle") return "idle";
  return "unknown";
}
