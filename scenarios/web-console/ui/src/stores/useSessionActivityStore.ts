import { create } from "zustand";
import type { SessionActivityView } from "../api/sessionActivity";
import { useConversationStore } from "./useConversationStore";

// DOC: docs/internal/MESSAGES-VIEW-PROJECTION-UX.md#session-activity-contract

/**
 * What each session's agent is doing between messages, as pushed by the
 * server (`session_activity` on the event stream) and seeded from the sessions
 * list. Not persisted: activity is only true now.
 */
interface SessionActivityStoreState {
  activities: Record<string, SessionActivityView>;
  /** Take a pushed activity unless it is older or cannot be ordered. */
  apply: (sessionId: string, activity: SessionActivityView) => void;
  /** Seed from the sessions list; a newer or unorderable push is retained. */
  hydrate: (sessions: readonly { id: string; activity?: SessionActivityView }[]) => void;
  forget: (sessionId: string) => void;
}

function shouldKeepStoredActivity(next: SessionActivityView, stored: SessionActivityView | undefined): boolean {
  if (!stored) return false;
  const nextAt = Date.parse(next.since);
  const storedAt = Date.parse(stored.since);
  // A list response can race a newer pushed event. Comparable timestamps keep
  // the newer state; when the incoming timestamp is malformed or absent, keep
  // the known reading instead of letting an unorderable snapshot erase it.
  if (!Number.isFinite(nextAt)) return true;
  if (!Number.isFinite(storedAt)) return false;
  return nextAt < storedAt;
}

export const useSessionActivityStore = create<SessionActivityStoreState>()((set) => ({
  activities: {},
  apply: (sessionId, activity) => {
    set((state) => {
      if (shouldKeepStoredActivity(activity, state.activities[sessionId])) return state;
      return { activities: { ...state.activities, [sessionId]: activity } };
    });
    // A session the agent just started working on may hold a staged send that
    // was in fact submitted; let the outbox settle it against this reading.
    useConversationStore.getState().reconcileOutboxWithActivity(sessionId, activity.state, activity.since);
  },
  hydrate: (sessions) => {
    set((state) => {
      let activities = state.activities;
      for (const session of sessions) {
        if (!session.activity || shouldKeepStoredActivity(session.activity, activities[session.id])) continue;
        if (activities === state.activities) activities = { ...activities };
        activities[session.id] = session.activity;
      }
      return activities === state.activities ? state : { activities };
    });
  },
  forget: (sessionId) => {
    set((state) => {
      if (!(sessionId in state.activities)) return state;
      const { [sessionId]: _forgotten, ...activities } = state.activities;
      return { activities };
    });
  },
}));
