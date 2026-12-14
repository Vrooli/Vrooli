import { useCallback, useEffect } from "react";
import type { ConversationEvent, ConversationCursor } from "../api/conversation";
import { getConversationSession, updateConversationCursor } from "../api/conversation";
import { getSessionRefetchSinceSequence, useConversationStore } from "../stores/useConversationStore";
import { describeLoadFailure, PAGE_SIZE, type RefreshOutcome } from "../lib/conversationLoad";
import { coversSequence } from "../lib/conversationRows";
import { logActionFailure } from "../lib/errors";

export { PAGE_SIZE, describeLoadFailure } from "../lib/conversationLoad";
export type { RefreshOutcome } from "../lib/conversationLoad";

const olderPageLoads = new Set<string>();
const refreshLoads = new Map<string, Promise<RefreshOutcome>>();
const targetedPageLoads = new Map<string, { sequence: number; promise: Promise<boolean> }>();

/**
 * refreshConversationSession fetches the events the local store is missing
 * and merges them. Uses gap-aware since_sequence: if a sequence gap exists
 * (e.g., from a hydrate/append race or a dropped WS event), refetch starts
 * from before the gap so it gets backfilled — not just the tail. Safe to
 * call from any trigger — reconnect, view-open, visibility change, or a
 * server-sent conversation_out_of_sync notice.
 *
 * Both outcomes are recorded in the store: a success clears any prior error
 * and stores the server's capture diagnosis, and a failure is kept so the view
 * can explain itself rather than falling back to an empty state.
 */
export function refreshConversationSession(sessionId: string): Promise<RefreshOutcome> {
  const pending = refreshLoads.get(sessionId);
  if (pending) return pending;
  const request = fetchConversationSession(sessionId).finally(() => {
    refreshLoads.delete(sessionId);
  });
  refreshLoads.set(sessionId, request);
  return request;
}

// A pre-disconnect snapshot cannot cover a later stream gap. Share one
// follow-up per in-flight read, even if several gap notices arrive together.
const repairs = new WeakMap<Promise<RefreshOutcome>, Promise<RefreshOutcome>>();

export function repairConversationSession(sessionId: string): Promise<RefreshOutcome> {
  const pending = refreshLoads.get(sessionId);
  if (!pending) return refreshConversationSession(sessionId);
  const queued = repairs.get(pending);
  if (queued) return queued;
  const repair = pending.then(result => useConversationStore.getState().sessions[sessionId]
    ? refreshConversationSession(sessionId)
    : result);
  repairs.set(pending, repair);
  return repair;
}

async function fetchConversationSession(sessionId: string): Promise<RefreshOutcome> {
  const state = useConversationStore.getState();
  const existing = state.sessions[sessionId];
  const since = getSessionRefetchSinceSequence(state, sessionId);
  const before = existing?.events.length ?? 0;
  state.beginLoad(sessionId);
  // beginLoad creates a slice even for an empty thread. If it disappears
  // during I/O the session was deleted, so discard the outstanding read.
  const removed = () => !useConversationStore.getState().sessions[sessionId];
  try {
    // Zero selects the newest page. Even a previously loaded empty
    // session needs its older-page boundary if it filled while offline.
    let from = existing?.hydrated ? since : 0;
    let rechecked = false;
    for (;;) {
      const data = await getConversationSession(sessionId, from
        ? { sinceSequence: from, projection: "messages" }
        : { limit: PAGE_SIZE, projection: "messages" });
      if (removed()) return { ok: true, addedEvents: 0 };
      if (!from) {
        state.hydrateSession(sessionId, data.events, data.cursor, {
          oldestSequence: data.oldestSequence ?? data.events[0]?.sequence ?? 0,
          hasOlder: data.hasMore ?? false,
          totalCount: data.totalCount ?? data.events.length,
          capture: data.capture,
          unreadReplies: data.unreadReplies,
          ...(data.threads ? { threads: data.threads } : {}),
        });
      } else {
        state.mergeEvents(sessionId, data.events, data.cursor, data.capture, data.threads, data.unreadReplies);
        // Only forward reads use hasMore for newer rows. Never advance past
        // a cut page using a live tail that may itself have skipped events.
        if (data.hasMore) {
          const next = data.events[data.events.length - 1]?.sequence;
          if (!next || next <= from) throw new Error("Message history stopped advancing. Retry to reconnect.");
          from = next;
          continue;
        }
      }
      // The stream signals only the first gap in a burst. Another gap can
      // open behind it, even while the server returns its last page. Recheck
      // once, then let the repair queue back off instead of polling forever.
      const session = useConversationStore.getState().sessions[sessionId];
      if (!session?.hasSequenceGap) {
        // A disconnected read can advance the local cursor without reaching
        // the server. Reconcile once after a complete refresh. Never infer
        // consumption from the fetched tail or overwrite playback progress.
        const seen = session?.cursor.lastSeenSequence ?? 0;
        if (seen > data.cursor.lastSeenSequence) {
          void updateConversationCursor(sessionId, { lastSeenSequence: seen }).catch(error => {
            logActionFailure("conversation.cursor.update", error, { session_id: sessionId });
          });
        }
        break;
      }
      if (rechecked) throw new Error("Some messages are still missing. Retry to reconnect.");
      rechecked = true;
      from = session.refetchSinceSequence ?? 0;
    }
    const after = useConversationStore.getState().sessions[sessionId]?.events.length ?? 0;
    return { ok: true, addedEvents: Math.max(0, after - before) };
  } catch (error) {
    if (removed()) return { ok: true, addedEvents: 0 };
    const described = describeLoadFailure(error);
    logActionFailure("conversation.session.refresh", error, { session_id: sessionId });
    useConversationStore.getState().failLoad(sessionId, described);
    return { ok: false, error: described };
  }
}

export async function loadOlderConversationPage(sessionId: string): Promise<boolean> {
  const state = useConversationStore.getState();
  const session = state.sessions[sessionId];
  if (!session?.hasOlder || !session.windowOldestSequence || olderPageLoads.has(sessionId)) return false;
  olderPageLoads.add(sessionId);
  try {
    const data = await getConversationSession(sessionId, { limit: PAGE_SIZE, beforeSequence: session.windowOldestSequence, projection: "messages" });
    // A jump can replace the window while this page is in flight. Live
    // appends keep its leading boundary and must not invalidate pagination.
    const current = useConversationStore.getState().sessions[sessionId];
    if (!current?.hasOlder || current.windowOldestSequence !== session.windowOldestSequence) return false;
    const knownEventIds = current.knownEventIds ?? new Set(current.events.map((event) => event.id));
    const added = data.events.some((event) => !knownEventIds.has(event.id));
    state.prependEvents(sessionId, data.events, { oldestSequence: data.oldestSequence ?? 0, hasOlder: data.hasMore ?? false, totalCount: data.totalCount ?? session.totalCount ?? session.events.length, capture: data.capture });
    return added;
  } catch (error) {
    // Pagination is deliberately an in-band miss for the reader, but the
    // failed request still needs a diagnostic record for network-only errors
    // that never reach the API logs.
    logActionFailure("conversation.history.older_page", error, { session_id: sessionId });
    return false;
  } finally {
    olderPageLoads.delete(sessionId);
  }
}

/**
 * Replaces the bounded window with the page that contains sequence (a
 * message, or a work row whose range covers it). The page ends at the first
 * conversation row at or after it, so the target sits at its bottom with the
 * messages leading up to it above; a target in the newest work loads the
 * newest page.
 */
export function loadConversationPageContaining(sessionId: string, sequence: number): Promise<boolean> {
  if (sequence <= 0) return Promise.resolve(false);
  const pending = targetedPageLoads.get(sessionId);
  if (pending?.sequence === sequence) return pending.promise;
  const request: Promise<boolean> = fetchConversationPageContaining(sessionId, sequence, () => targetedPageLoads.get(sessionId)?.promise === request)
    .finally(() => {
      if (targetedPageLoads.get(sessionId)?.promise === request) targetedPageLoads.delete(sessionId);
    });
  targetedPageLoads.set(sessionId, { sequence, promise: request });
  return request;
}

async function fetchConversationPageContaining(sessionId: string, sequence: number, isCurrent: () => boolean): Promise<boolean> {
  const state = useConversationStore.getState();
  try {
    // A direct jump can open an unread session. Once a slice exists,
    // deletion must win over either of the two outstanding reads.
    const valid = () => isCurrent() && (!state.sessions[sessionId] || !!useConversationStore.getState().sessions[sessionId]);
    // The first conversation row at or after the target closes its page: the
    // target itself, or the message right after the work that holds it.
    const after = await getConversationSession(sessionId, { sinceSequence: sequence - 1, limit: 1, projection: "messages" });
    const closing = after.hasMore ? after.events.find((event) => event.kind !== "work") : undefined;
    const beforeSequence = closing ? closing.sequence + 1 : 0;
    if (!valid()) return false;
    const data = await getConversationSession(sessionId, { limit: PAGE_SIZE, projection: "messages", ...(beforeSequence > 0 ? { beforeSequence } : {}) });
    if (!valid() || !data.events.some((event) => coversSequence(event, sequence))) return false;
    // A history jump normally replaces a bounded window. If the stream
    // advanced while either read was pending, keep the newer tail too.
    // Otherwise the last live reply can disappear with no gap signal.
    const current = useConversationStore.getState().sessions[sessionId];
    const tail = current?.maxSequence ?? 0;
    // Before the first hydration every cached row came from the stream.
    const initial = state.sessions[sessionId];
    const previousTail = initial?.hydrated ? initial.maxSequence ?? 0 : 0;
    const preserveTail = tail > Math.max(previousTail, data.events.at(-1)?.sequence ?? 0);
    const apply = preserveTail ? state.hydrateSession : state.setSessionWindow;
    apply(sessionId, data.events, data.cursor, {
      oldestSequence: data.oldestSequence ?? data.events[0]?.sequence ?? 0,
      hasOlder: data.hasMore ?? false,
      totalCount: data.totalCount ?? data.events.length,
      capture: data.capture,
      threads: data.threads ?? after.threads,
      // Historical pages omit the whole-session summary. The forward probe
      // can supply it only while both responses describe the same read cursor.
      unreadReplies: data.unreadReplies ?? (data.cursor.lastSeenSequence === after.cursor.lastSeenSequence
        ? after.unreadReplies : undefined),
    });
    // The stream saw the append before the historical window existed.
    // Only now can we tell whether there is a hole between the two.
    if (preserveTail && useConversationStore.getState().sessions[sessionId]?.hasSequenceGap) {
      void repairConversationSession(sessionId);
    }
    return true;
  } catch (error) {
    logActionFailure("conversation.history.target_page", error, { session_id: sessionId });
    return false;
  }
}

export function useConversationSession(sessionId: string, options: { hydrate?: boolean } = {}) {
  const appendEvent = useConversationStore((state) => state.appendEvent);
  const setCursor = useConversationStore((state) => state.updateCursor);

  useEffect(() => {
    if (options.hydrate === false) return;
    // refreshConversationSession already owns the loading, success and failure
    // transitions, and writes them to the shared store. Hydrating through it
    // means a failed first load reports a failure instead of installing an
    // empty session, which is what previously made a server error look like an
    // empty conversation. No unmount guard is needed: the writes are keyed by
    // session id and idempotent, so a late resolution is still correct.
    void refreshConversationSession(sessionId);
  }, [options.hydrate, sessionId]);

  const appendConversationEvent = useCallback((event: ConversationEvent) => {
    appendEvent(event);
  }, [appendEvent]);

  const persistCursor = useCallback(async (cursor: Partial<ConversationCursor>) => {
    setCursor(sessionId, cursor);
    try {
      const updated = await updateConversationCursor(sessionId, cursor);
      setCursor(sessionId, updated);
    } catch (error) {
      // Best effort: keep local optimistic state.
      logActionFailure("conversation.cursor.update", error, { session_id: sessionId });
    }
  }, [sessionId, setCursor]);

  const refresh = useCallback(() => refreshConversationSession(sessionId), [sessionId]);

  return {
    appendConversationEvent,
    persistCursor,
    refresh,
  };
}
