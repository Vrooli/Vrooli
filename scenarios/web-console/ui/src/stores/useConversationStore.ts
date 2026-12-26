import { create } from "zustand";
import type { ConversationCursor, ConversationEvent, ConversationThreadSummary, ConversationUnreadReplies } from "../api/conversation";
import type { MessageCaptureStatus } from "../api/messageCapture";
import { UNKNOWN_CAPTURE } from "../api/messageCapture";
import { echoMatches, type OutboxState, type SentEcho } from "../lib/echoMatch";
import { firstSequence, foldLiveRow, foldThreadRow, isAgentReply, isConversationRow, mergeProjectedRows, mergeThreadSummaries } from "../lib/conversationRows";

/**
 * How the last attempt to load this session's history ended. The Messages view
 * renders from this, never from `events.length`: an empty array is produced by
 * a load in flight, a failed request, an unreadable transcript, and a genuinely
 * new session, and those need four different answers.
 */
export type ConversationLoadStatus = "unloaded" | "loading" | "loaded" | "failed";

export interface ConversationLoadError {
  /** Message safe to show a user. */
  message: string;
  /** Connect code or "network" — drives copy selection, not display. */
  code: string;
  /** False for faults retrying cannot fix, e.g. an unknown session. */
  retryable: boolean;
}

/**
 * A session's loaded rows are the Messages projection of its main thread
 * (lib/conversationRows): conversation rows and the "work" rows between them,
 * contiguous by sequence. Raw tool rows never enter the store.
 */
export type SessionConversationState = {
  events: ConversationEvent[];
  /** The session's agent threads (subagents, teammates), shown as groups in the list. */
  threads?: ConversationThreadSummary[];
  cursor: ConversationCursor;
  hydrated: boolean;
  knownEventIds?: ReadonlySet<string>;
  unreadCount?: number;
  /** Last server summary, adjusted for reads observed since it arrived. */
  unreadReplies?: ConversationUnreadReplies;
  /** Unread replies beyond the server summary, keyed by sequence across page swaps. */
  liveUnreadReplies?: ReadonlyMap<number, string>;
  maxSequence?: number;
  hasSequenceGap?: boolean;
  refetchSinceSequence?: number;
  windowOldestSequence?: number;
  hasOlder?: boolean;
  totalCount?: number;
  /** The server's explanation for the event list. */
  capture: MessageCaptureStatus;
  status: ConversationLoadStatus;
  error?: ConversationLoadError;
};

interface ConversationStoreState {
  sessions: Record<string, SessionConversationState>;
  /**
   * Sends acknowledged but not yet recorded by the harness, per session.
   * Transient and local: never persisted, never part of `events`; a matching
   * user event removes one (see lib/echoMatch).
   */
  echoes: Record<string, SentEcho[]>;
}

/** Paging metadata that accompanies a windowed fetch. */
export interface ConversationPage {
  oldestSequence: number;
  hasOlder: boolean;
  totalCount: number;
  capture?: MessageCaptureStatus;
  threads?: ConversationThreadSummary[];
  unreadReplies?: ConversationUnreadReplies;
}

interface ConversationStoreActions {
  hydrateSession: (sessionId: string, events: ConversationEvent[], cursor: ConversationCursor, page?: ConversationPage) => void;
  /** Marks a load in flight so the view can show progress instead of emptiness. */
  beginLoad: (sessionId: string) => void;
  /** Records a failed load. The previously loaded events, if any, are kept. */
  failLoad: (sessionId: string, error: ConversationLoadError) => void;
  /** Stores a fresh capture diagnosis without touching events. */
  setCapture: (sessionId: string, capture: MessageCaptureStatus) => void;
  setSessionWindow: (sessionId: string, events: ConversationEvent[], cursor: ConversationCursor, page: ConversationPage) => void;
  prependEvents: (sessionId: string, events: ConversationEvent[], page: ConversationPage) => void;
  appendEvent: (event: ConversationEvent) => void;
  /**
   * Merge a batch of events into a session, skipping any whose id already
   * exists. Used by reconnect / view-open / out-of-sync refresh paths to
   * fill gaps without disturbing the tail the live WS already delivered.
   */
  mergeEvents: (sessionId: string, events: ConversationEvent[], cursor?: ConversationCursor, capture?: MessageCaptureStatus, threads?: ConversationThreadSummary[], unreadReplies?: ConversationUnreadReplies) => void;
  /** Merge updated fields (e.g. summarization) into an existing event by ID. */
  updateEvent: (sessionId: string, eventId: string, patch: { speechParagraphs?: string[]; originalSpeechParagraphs?: string[]; summarized?: boolean }) => void;
  updateCursor: (sessionId: string, cursor: Partial<ConversationCursor>) => void;
  clearSession: (sessionId: string) => void;
  /**
   * Shows an acknowledged send in Messages until the harness records it, and
   * drives the composer's "Press Enter" affordance. Returns the affected
   * entry's id. Consecutive staged sends coalesce into one entry — one input
   * box holds one unsubmitted message. See {@link OutboxSend}.
   */
  addEcho: (sessionId: string, send: OutboxSend) => string;
  /**
   * Records that the session's staged send was submitted (the user pressed
   * Enter, or Send-and-Enter ran). `agentBusy` decides whether it starts a turn
   * (submitted) or waits behind the current one (queued).
   */
  markSubmitted: (sessionId: string, opts: { agentBusy: boolean }) => void;
  /**
   * Upgrades a still-staged send to "submitted" once the agent is observed to
   * start working after it was staged — so a message submitted outside the
   * console (typed Enter straight into xterm) stops reading as "Press Enter".
   */
  reconcileOutboxWithActivity: (sessionId: string, activityState: string, since: string) => void;
  /** Drops an echo that was never matched. */
  expireEcho: (sessionId: string, echoId: string) => void;
}

/** One send handed to {@link ConversationStoreActions.addEcho}. */
export interface OutboxSend {
  /** Prompt answers are delivered separately from text staged in the composer. */
  kind?: "prompt-answer";
  /** What the user sees as the message (attachment paths excluded). */
  text: string;
  /** The exact bytes sent to the terminal; defaults to `text`. */
  payload?: string;
  /** How many attachments `payload` carries; defaults to 0. */
  attachmentCount?: number;
  /** True for Send-and-Enter: the send is submitted immediately, not staged. */
  submitted?: boolean;
  /** When `submitted`, whether the agent was already working (→ queued). */
  agentBusy?: boolean;
}

/** Index of the newest entry still awaiting submission, or -1. */
function newestStagedIndex(list: readonly SentEcho[] | undefined): number {
  if (!list) return -1;
  for (let i = list.length - 1; i >= 0; i--) {
    if (list[i]?.state === "staged") return i;
  }
  return -1;
}

/** Prefer the send the operator can still submit over newer acknowledgement rows. */
export function getPendingOutbox(echoes: readonly SentEcho[]): SentEcho | null {
  return echoes[newestStagedIndex(echoes)] ?? echoes.at(-1) ?? null;
}

function joinOutboxText(previous: string, addition: string): string {
  if (previous === "") return addition;
  if (addition === "") return previous;
  return `${previous}\n${addition}`;
}

const defaultCursor = (): ConversationCursor => ({
  lastSeenSequence: 0,
  lastListenedSequence: 0,
});

// Every site that lazily creates a session must produce the same shape;
// spreading this keeps a partially-initialized session from reaching the view
// with an undefined status and rendering as "loaded and empty". Exported so
// tests seeding the store cannot drift from the real shape either.
export const createConversationSessionState = (
  overrides: Partial<SessionConversationState> = {},
): SessionConversationState => ({ ...blankSession(), ...overrides });

const blankSession = (): SessionConversationState => ({
  events: [],
  cursor: defaultCursor(),
  hydrated: true,
  capture: UNKNOWN_CAPTURE,
  status: "loaded",
});

// Shared frozen empty array so selectors for sessions with no events return a
// referentially-stable value. Returning a fresh `[]` each call would defeat
// Zustand's Object.is short-circuit and re-render the subscriber on every
// unrelated store update.
const EMPTY_EVENTS: readonly ConversationEvent[] = Object.freeze([]);

/**
 * Derived bookkeeping for a session's loaded events. `windowOldestSequence` is
 * where the server said the loaded page starts: history before it is known to
 * exist but is not a gap to refetch. Without it, events that do not start at
 * sequence 1 are treated as a prefix gap.
 */
function sessionMetadata(events: ConversationEvent[], cursor: ConversationCursor, windowOldestSequence?: number) {
  const knownEventIds = new Set(events.map((event) => event.id));
  let maxSequence = 0;
  let previous = 0;
  let hasSequenceGap = false;
  let refetchSinceSequence = 0;
  let unreadCount = 0;
  for (const event of events) {
    maxSequence = Math.max(maxSequence, event.sequence);
    // A work row covers its whole range, so it continues from its first sequence.
    if (previous > 0 && firstSequence(event) !== previous + 1) {
      hasSequenceGap = true;
      if (refetchSinceSequence === 0) refetchSinceSequence = previous;
    }
    previous = event.sequence;
    if (isAgentReply(event) && event.sequence > cursor.lastSeenSequence) unreadCount += 1;
  }
  const head = events[0];
  const prefixGap = !startsAtWindow(head ? firstSequence(head) : 1, windowOldestSequence);
  if (prefixGap) refetchSinceSequence = 0;
  return { knownEventIds, unreadCount, maxSequence, hasSequenceGap: hasSequenceGap || prefixGap, refetchSinceSequence };
}

/** True when nothing is missing before `firstSequence`: it is sequence 1, or where the loaded page starts. */
function startsAtWindow(firstSequence: number, windowOldestSequence?: number): boolean {
  if (firstSequence <= 1) return true;
  return windowOldestSequence != null && windowOldestSequence > 0 && firstSequence <= windowOldestSequence;
}

function unreadMetadata(
  events: ConversationEvent[],
  cursor: ConversationCursor,
  existing?: SessionConversationState,
  received?: ConversationUnreadReplies,
) {
  let receipt = existing?.unreadReplies;
  if (received && (!receipt || received.throughSequence >= receipt.throughSequence)) {
    receipt = received;
  } else if (receipt && existing && cursor.lastSeenSequence > existing.cursor.lastSeenSequence) {
    const seen = cursor.lastSeenSequence;
    const through = receipt.throughSequence;
    const crossed = new Set([...existing.events, ...events]
      .filter(event => isAgentReply(event) && event.sequence > existing.cursor.lastSeenSequence &&
        event.sequence <= Math.min(seen, through))
      .map(event => event.sequence));
    if (receipt.firstSequence > 0 && receipt.firstSequence <= seen) crossed.add(receipt.firstSequence);
    const count = seen >= receipt.throughSequence ? 0 : Math.max(0, receipt.count - crossed.size);
    const next = receipt.firstSequence > seen ? { sequence: receipt.firstSequence, id: receipt.firstEventId }
      : count > 0 && !existing.hasSequenceGap && existing.events.length > 0 &&
        firstSequence(existing.events[0]!) <= seen + 1
        ? existing.events.find(event => isAgentReply(event) && event.sequence > seen && event.sequence <= through)
        : undefined;
    receipt = { ...receipt, count, firstSequence: next?.sequence ?? 0, firstEventId: next?.id ?? "" };
  }
  if (!receipt) return {};
  const floor = Math.max(receipt.throughSequence, cursor.lastSeenSequence);
  const live = new Map(existing?.liveUnreadReplies);
  for (const sequence of live.keys()) {
    if (sequence <= floor) live.delete(sequence);
  }
  for (const event of events) {
    if (event.sequence > floor && isAgentReply(event)) live.set(event.sequence, event.id);
  }
  return { unreadReplies: receipt, liveUnreadReplies: live, unreadCount: receipt.count + live.size };
}

function newestCursor(receipt: ConversationCursor, previous?: ConversationCursor): ConversationCursor {
  return {
    lastSeenSequence: Math.max(receipt.lastSeenSequence, previous?.lastSeenSequence ?? 0),
    lastListenedSequence: Math.max(receipt.lastListenedSequence, previous?.lastListenedSequence ?? 0),
  };
}

let nextEchoSequence = 0;

/** Removes the first echo a newly recorded user turn matches, if any. */
function withoutMatchedEcho(echoes: Record<string, SentEcho[]>, event: ConversationEvent): Record<string, SentEcho[]> {
  const pending = echoes[event.sessionId];
  if (!pending || event.role !== "user" || !isConversationRow(event)) return echoes;
  const submitted = pending.findIndex(echo => echo.state !== "staged" && echoMatches(echo, event));
  const index = submitted >= 0 ? submitted : pending.findIndex(echo => echoMatches(echo, event));
  if (index < 0) return echoes;
  return { ...echoes, [event.sessionId]: pending.filter((_, position) => position !== index) };
}

export const useConversationStore = create<ConversationStoreState & ConversationStoreActions>((set, get) => ({
  sessions: {},
  echoes: {},

  hydrateSession: (sessionId, events, receivedCursor, page) => set((state) => {
    // Merge with anything appendEvent already added while the GET was in
    // flight — naively replacing would drop live WS events that arrived
    // after the request but before the response, leaving a permanent
    // sequence gap (refresh uses max offset as since_sequence and never
    // backfills lower events). See useConversationSession mount effect.
    const existing = state.sessions[sessionId];
    const capture = page?.capture ?? existing?.capture ?? UNKNOWN_CAPTURE;
    const cursor = newestCursor(receivedCursor, existing?.cursor);
    const unread = (loaded: ConversationEvent[]) => unreadMetadata(loaded, cursor, existing,
      receivedCursor.lastSeenSequence === cursor.lastSeenSequence ? page?.unreadReplies : undefined);
    if (!existing || existing.events.length === 0) {
      return {
        sessions: {
          ...state.sessions,
          [sessionId]: { events, threads: mergeThreadSummaries(existing?.threads, page?.threads), cursor, hydrated: true, ...sessionMetadata(events, cursor, page?.oldestSequence), ...unread(events), windowOldestSequence: page?.oldestSequence, hasOlder: page?.hasOlder, totalCount: page?.totalCount, capture, status: "loaded", error: undefined },
        },
      };
    }
    // A live work fragment may start midway through a server span and
    // therefore carry a different id. Reconcile ranges as on reconnect.
    const { events: merged } = mergeProjectedRows(events, existing.events);
    const first = merged[0];
    const oldest = first && page?.oldestSequence
      ? Math.min(firstSequence(first), page.oldestSequence)
      : page?.oldestSequence;
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: { events: merged, threads: mergeThreadSummaries(existing.threads, page?.threads), cursor, hydrated: true, ...sessionMetadata(merged, cursor, oldest), ...unread(merged), windowOldestSequence: oldest, hasOlder: oldest === 1 ? false : page?.hasOlder, totalCount: page?.totalCount, capture, status: "loaded", error: undefined },
      },
    };
  }),

  beginLoad: (sessionId) => set((state) => {
    const existing = state.sessions[sessionId];
    // A reload of an already-loaded session keeps rendering its events; only a
    // session with nothing on screen shows a loading state.
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: existing
          ? { ...existing, status: "loading", error: undefined }
          : { ...blankSession(), hydrated: false, status: "loading" },
      },
    };
  }),

  failLoad: (sessionId, error) => set((state) => {
    const existing = state.sessions[sessionId] ?? { ...blankSession(), hydrated: false };
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: { ...existing, status: "failed", error },
      },
    };
  }),

  setCapture: (sessionId, capture) => set((state) => {
    const existing = state.sessions[sessionId];
    if (!existing) {
      return { sessions: { ...state.sessions, [sessionId]: { ...blankSession(), hydrated: false, status: "unloaded", capture } } };
    }
    if (existing.capture === capture) return state;
    return { sessions: { ...state.sessions, [sessionId]: { ...existing, capture } } };
  }),

  setSessionWindow: (sessionId, events, receivedCursor, page) => set((state) => {
    const existing = state.sessions[sessionId];
    const cursor = newestCursor(receivedCursor, existing?.cursor);
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: {
          events,
          threads: mergeThreadSummaries(existing?.threads, page.threads),
          cursor,
          hydrated: true,
          ...sessionMetadata(events, cursor, page.oldestSequence),
          ...unreadMetadata(events, cursor, existing,
            receivedCursor.lastSeenSequence === cursor.lastSeenSequence ? page.unreadReplies : undefined),
          windowOldestSequence: page.oldestSequence,
          hasOlder: page.hasOlder,
          totalCount: page.totalCount,
          capture: page.capture ?? existing?.capture ?? UNKNOWN_CAPTURE,
          status: "loaded",
          error: undefined,
        },
      },
    };
  }),

  prependEvents: (sessionId, incoming, page) => set((state) => {
    const existing = state.sessions[sessionId] ?? blankSession();
    const known = existing.knownEventIds ?? new Set(existing.events.map((event) => event.id));
    const added = incoming.filter((event) => !known.has(event.id));
    const events = added.length > 0 ? [...added, ...existing.events].sort((a, b) => a.sequence - b.sequence) : existing.events;
    return { sessions: { ...state.sessions, [sessionId]: { ...existing, events, ...sessionMetadata(events, existing.cursor, page.oldestSequence), ...unreadMetadata(events, existing.cursor, existing), windowOldestSequence: page.oldestSequence, hasOlder: page.hasOlder, totalCount: page.totalCount } } };
  }),

  appendEvent: (event) => set((state) => {
    const existing = state.sessions[event.sessionId] ?? { ...blankSession(), hydrated: false };
    const knownEventIds = existing.knownEventIds ?? new Set(existing.events.map((candidate) => candidate.id));
    if (knownEventIds.has(event.id)) {
      return state;
    }
    // A live row that is not this thread's conversation folds into the work
    // row at the tail; one already covered (a replay) changes nothing.
    const folds = !isConversationRow(event) || Boolean(event.threadId);
    if (folds && event.sequence <= (existing.maxSequence ?? 0)) {
      return state;
    }
    const nextEvents = foldLiveRow(existing.events, event);
    const events = event.sequence < (existing.maxSequence ?? 0)
      ? nextEvents.sort((left, right) => left.sequence - right.sequence)
      : nextEvents;
    const tail = events[events.length - 1];
    const nextKnownEventIds = new Set(knownEventIds);
    if (tail) nextKnownEventIds.add(folds ? tail.id : event.id);
    // A first event with nothing loaded before it leaves the whole prefix
    // missing; a later out-of-order event opens a gap after the current end.
    const opensPrefixGap = existing.events.length === 0 && !startsAtWindow(event.sequence, existing.windowOldestSequence);
    const opensGap = (existing.maxSequence ?? 0) > 0 && event.sequence !== (existing.maxSequence ?? 0) + 1;
    const hasSequenceGap = (existing.hasSequenceGap ?? false) || opensGap || opensPrefixGap;
    // The first gap decides where a refetch starts: just before it.
    const refetchSinceSequence = existing.hasSequenceGap
      ? existing.refetchSinceSequence
      : opensPrefixGap ? 0 : opensGap ? existing.maxSequence : existing.refetchSinceSequence;
    const unread = isAgentReply(event) && event.sequence > existing.cursor.lastSeenSequence
      ? existing.unreadReplies
        ? unreadMetadata([event], existing.cursor, existing)
        : { unreadCount: getSessionUnreadCount(state, event.sessionId) + 1 }
      : {};
    return {
      echoes: withoutMatchedEcho(state.echoes, event),
      sessions: {
        ...state.sessions,
        [event.sessionId]: {
          ...existing,
          events,
          ...(event.threadId ? { threads: foldThreadRow(existing.threads ?? [], event) } : {}),
          knownEventIds: nextKnownEventIds,
          ...unread,
          maxSequence: Math.max(existing.maxSequence ?? 0, event.sequence),
          hasSequenceGap,
          refetchSinceSequence,
        },
      },
    };
  }),

  mergeEvents: (sessionId, incoming, receivedCursor, capture, threads, unreadReplies) => set((state) => {
    const existing = state.sessions[sessionId] ?? blankSession();
    if (incoming.length === 0 && !receivedCursor && !capture && !threads && !unreadReplies) {
      // Still mark hydrated so UI stops showing "not loaded" states.
      if (existing.hydrated && existing.status === "loaded") return state;
      return {
        sessions: {
          ...state.sessions,
          [sessionId]: { ...existing, hydrated: true, status: "loaded", error: undefined },
        },
      };
    }
    const { events: merged, added } = mergeProjectedRows(existing.events, incoming);
    const cursor = receivedCursor ? newestCursor(receivedCursor, existing.cursor) : existing.cursor;
    const unread = unreadMetadata(merged, cursor, existing,
      receivedCursor?.lastSeenSequence === cursor.lastSeenSequence ? unreadReplies : undefined);
    return {
      echoes: added.reduce(withoutMatchedEcho, state.echoes),
      sessions: {
        ...state.sessions,
        // Spreading `existing` is load-bearing, not tidiness. Rebuilding the
        // session from scratch here dropped windowOldestSequence/hasOlder/
        // totalCount on every merge, and because the pane refreshes on mount
        // and on every window focus, "load older messages" stopped working
        // almost immediately and stayed broken.
        [sessionId]: {
          ...existing,
          events: merged,
          threads: mergeThreadSummaries(existing.threads, threads),
          cursor,
          hydrated: true,
          status: "loaded",
          error: undefined,
          capture: capture ?? existing.capture,
          ...sessionMetadata(merged, cursor, existing.windowOldestSequence),
          ...unread,
        },
      },
    };
  }),

  updateEvent: (sessionId, eventId, patch) => set((state) => {
    const session = state.sessions[sessionId];
    if (!session) return state;
    const idx = session.events.findIndex((e) => e.id === eventId);
    if (idx === -1) return state;
    const updatedEvents = [...session.events];
    const existing = updatedEvents[idx] as ConversationEvent;
    const ev: ConversationEvent = { ...existing };
    if (patch.speechParagraphs != null) ev.speechParagraphs = patch.speechParagraphs;
    if (patch.originalSpeechParagraphs != null) ev.originalSpeechParagraphs = patch.originalSpeechParagraphs;
    if (patch.summarized != null) ev.summarized = patch.summarized;
    updatedEvents[idx] = ev;
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: { ...session, events: updatedEvents },
      },
    };
  }),

  updateCursor: (sessionId, cursor) => set((state) => {
    const existing = state.sessions[sessionId] ?? { ...blankSession(), hydrated: false, status: "unloaded" as const };
    const nextCursor = newestCursor({
      lastSeenSequence: cursor.lastSeenSequence ?? 0,
      lastListenedSequence: cursor.lastListenedSequence ?? 0,
    }, existing.cursor);
    return {
      sessions: {
        ...state.sessions,
        [sessionId]: {
          ...existing,
          cursor: nextCursor,
          ...sessionMetadata(existing.events, nextCursor, existing.windowOldestSequence),
          ...unreadMetadata(existing.events, nextCursor, existing),
        },
      },
    };
  }),

  clearSession: (sessionId) => set((state) => {
    const sessions = { ...state.sessions };
    delete sessions[sessionId];
    const { [sessionId]: _dropped, ...echoes } = state.echoes;
    return { sessions, echoes };
  }),

  addEcho: (sessionId, send) => {
    const payload = send.payload ?? send.text;
    const attachmentCount = send.attachmentCount ?? 0;
    const promptAnswer = send.kind === "prompt-answer";
    const submittedState: OutboxState = send.agentBusy && !promptAnswer ? "queued" : "submitted";
    const now = Date.now();
    const list = get().echoes[sessionId] ?? [];
    const newestStaged = promptAnswer ? -1 : newestStagedIndex(list);

    // One input box holds one unsubmitted message: a fresh send while a staged
    // entry already exists folds into it rather than opening a second row. A
    // Send-and-Enter resolves the coalesced entry in the same step.
    if (newestStaged >= 0) {
      const target = list[newestStaged] as SentEcho;
      const merged: SentEcho = {
        ...target,
        text: joinOutboxText(target.text, send.text),
        payload: joinOutboxText(target.payload, payload),
        attachmentCount: target.attachmentCount + attachmentCount,
        sentAt: now,
        state: send.submitted ? submittedState : "staged",
      };
      const next = list.map((entry, index) => (index === newestStaged ? merged : entry));
      set((state) => ({ echoes: { ...state.echoes, [sessionId]: next } }));
      return target.id;
    }

    nextEchoSequence += 1;
    const echo: SentEcho = {
      id: `echo-${String(now)}-${String(nextEchoSequence)}`,
      sessionId,
      text: send.text,
      payload,
      attachmentCount,
      sentAt: now,
      state: send.submitted || promptAnswer ? submittedState : "staged",
    };
    set((state) => ({ echoes: { ...state.echoes, [sessionId]: [...(state.echoes[sessionId] ?? []), echo] } }));
    return echo.id;
  },

  markSubmitted: (sessionId, { agentBusy }) => set((state) => {
    const list = state.echoes[sessionId];
    const index = newestStagedIndex(list);
    if (!list || index < 0) return state;
    const next = list.map((entry, position) => (
      position === index ? { ...entry, state: (agentBusy ? "queued" : "submitted") as OutboxState } : entry
    ));
    return { echoes: { ...state.echoes, [sessionId]: next } };
  }),

  reconcileOutboxWithActivity: (sessionId, activityState, since) => set((state) => {
    if (activityState !== "working") return state;
    const list = state.echoes[sessionId];
    const index = newestStagedIndex(list);
    if (!list || index < 0) return state;
    const entry = list[index] as SentEcho;
    const workingSince = Date.parse(since);
    // Working that predates the send is the agent still on an earlier turn, not
    // our message being taken up; only a turn that began after we staged counts.
    if (Number.isFinite(workingSince) && workingSince < entry.sentAt) return state;
    const next = list.map((item, position) => (
      position === index ? { ...item, state: "submitted" as OutboxState } : item
    ));
    return { echoes: { ...state.echoes, [sessionId]: next } };
  }),

  expireEcho: (sessionId, echoId) => {
    set((state) => {
      const pending = state.echoes[sessionId];
      if (!pending?.some((echo) => echo.id === echoId)) return state;
      return { echoes: { ...state.echoes, [sessionId]: pending.filter((echo) => echo.id !== echoId) } };
    });
  },
}));

export function getSessionConversationEvents(state: ConversationStoreState, sessionId: string): ConversationEvent[] {
  return state.sessions[sessionId]?.events ?? (EMPTY_EVENTS as ConversationEvent[]);
}

/**
 * What the Messages view should render, resolved in one place.
 *
 * "messages"     — there is history to show.
 * "loading"      — a first load is in flight; show progress, never emptiness.
 * "failed"       — the request did not complete; retryable.
 * "unavailable"  — the server can't capture this session's messages; has a cause.
 * "not-applicable" — no agent runs here, so there is nothing to capture.
 * "empty"        — capture works and nobody has said anything yet.
 *
 * The ordering below is the whole point: every condition that explains an empty
 * list is checked before falling through to "empty". Previously the view tested
 * `events.length === 0` first, so all six of these rendered the same sentence.
 */
export type ConversationViewState =
  | { kind: "messages" }
  | { kind: "loading" }
  | { kind: "failed"; error: ConversationLoadError }
  | { kind: "unavailable"; capture: MessageCaptureStatus }
  | { kind: "not-applicable"; capture: MessageCaptureStatus }
  | { kind: "empty"; capture: MessageCaptureStatus };

const LOADING_VIEW: ConversationViewState = { kind: "loading" };
const MESSAGES_VIEW: ConversationViewState = { kind: "messages" };

/**
 * resolveConversationView is a pure function of one session slice rather than a
 * store selector, because three of its results allocate. Subscribing to a
 * selector that returns a fresh object on every call defeats Zustand's Object.is
 * short-circuit and re-renders the pane on every unrelated store write; callers
 * subscribe to the slice (which is referentially stable) and memoize this.
 */
export function resolveConversationView(session: SessionConversationState | undefined): ConversationViewState {
  if (!session) return LOADING_VIEW;
  if (session.events.length > 0) return MESSAGES_VIEW;
  if (session.status === "loading" || session.status === "unloaded") return LOADING_VIEW;
  if (session.status === "failed" && session.error) return { kind: "failed", error: session.error };
  const capture = session.capture ?? UNKNOWN_CAPTURE;
  if (capture.state === "unavailable") return { kind: "unavailable", capture };
  if (capture.state === "not_applicable") return { kind: "not-applicable", capture };
  return { kind: "empty", capture };
}

/** Referentially-stable slice selector; pair with resolveConversationView. */
export function getSessionSlice(state: ConversationStoreState, sessionId: string): SessionConversationState | undefined {
  return state.sessions[sessionId];
}

/** Convenience for tests and non-render callers. */
export function getSessionConversationView(state: ConversationStoreState, sessionId: string): ConversationViewState {
  return resolveConversationView(state.sessions[sessionId]);
}

export function getSessionCapture(state: ConversationStoreState, sessionId: string): MessageCaptureStatus {
  return state.sessions[sessionId]?.capture ?? UNKNOWN_CAPTURE;
}

export function getSessionConversationCursor(state: ConversationStoreState, sessionId: string): ConversationCursor {
  return state.sessions[sessionId]?.cursor ?? defaultCursor();
}

export function getSessionUnreadCount(state: ConversationStoreState, sessionId: string): number {
  const session = state.sessions[sessionId];
  if (!session) return 0;
  return session.unreadCount ?? session.events.filter((event) => isAgentReply(event) && event.sequence > session.cursor.lastSeenSequence).length;
}

/** Earliest unread agent reply, including a position outside the retained window. */
export function getFirstUnreadReply(session?: SessionConversationState): Pick<ConversationEvent, "id" | "sequence"> | undefined {
  if (session?.unreadReplies) {
    const { firstEventId, firstSequence: firstUnreadSequence } = session.unreadReplies;
    if (session.unreadReplies.count > 0) {
      return firstEventId && firstUnreadSequence > session.cursor.lastSeenSequence ? { id: firstEventId, sequence: firstUnreadSequence } : undefined;
    }
    let earliest: Pick<ConversationEvent, "id" | "sequence"> | undefined;
    for (const [sequence, id] of session.liveUnreadReplies ?? []) {
      if (!earliest || sequence < earliest.sequence) earliest = { id, sequence };
    }
    if (!earliest) return undefined;
    // A delivered reply beyond a hole is unread, but jumping to it could
    // acknowledge an earlier unseen reply. Require coverage before the target.
    let covered = Math.max(session.cursor.lastSeenSequence, session.unreadReplies.throughSequence);
    for (const event of session.events) {
      if (event.sequence <= covered) continue;
      if (covered + 1 >= earliest.sequence || firstSequence(event) > covered + 1) break;
      covered = event.sequence;
    }
    return covered + 1 >= earliest.sequence ? earliest : undefined;
  }
  return session?.events.find(event => isAgentReply(event) && event.sequence > session.cursor.lastSeenSequence);
}

/** Only preview the exact reply Messages will open. An unread receipt may
 * refer to a position outside the loaded window, even with newer replies here. */
export function getFirstUnreadReplyEvent(session?: SessionConversationState): ConversationEvent | undefined {
  const target = getFirstUnreadReply(session);
  if (!session || !target) return undefined;
  return session.events.find(event => event.sequence === target.sequence &&
    event.id === target.id && isAgentReply(event));
}

export function getSessionUnlistenedEvents(state: ConversationStoreState, sessionId: string): ConversationEvent[] {
  const session = state.sessions[sessionId];
  if (!session) return [];
  return session.events.filter((event) => isAgentReply(event) && event.sequence > session.cursor.lastListenedSequence);
}

/**
 * Returns the `since_sequence` value to use for a refetch that will both pull
 * any new tail events AND backfill any gap in the local sequence. Strategy:
 *   - empty store → 0 (full hydrate)
 *   - first event's sequence > 1 → 0 (we may be missing the prefix)
 *   - first internal gap at events[i] → events[i-1].sequence (refetch from before the gap)
 *   - no gap → max sequence (current tail-only behaviour)
 */
export function getSessionRefetchSinceSequence(state: ConversationStoreState, sessionId: string): number {
  const session = state.sessions[sessionId];
  const events = session?.events;
  if (!events || events.length === 0) return 0;
  if (session?.maxSequence != null && session.hasSequenceGap != null) {
    return session.hasSequenceGap ? (session.refetchSinceSequence ?? 0) : session.maxSequence;
  }
  const sorted = [...events].sort((a, b) => a.sequence - b.sequence);
  const first = sorted[0];
  if (!first || !startsAtWindow(firstSequence(first), session?.windowOldestSequence)) return 0;
  for (let i = 1; i < sorted.length; i++) {
    const prev = sorted[i - 1];
    const cur = sorted[i];
    if (!prev || !cur) continue;
    if (firstSequence(cur) !== prev.sequence + 1) {
      return prev.sequence;
    }
  }
  const last = sorted[sorted.length - 1];
  return last ? last.sequence : 0;
}
