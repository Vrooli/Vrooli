import { beforeEach, describe, expect, it } from "vitest";
import type { ConversationEvent } from "../api/conversation";
import { getFirstUnreadReply, getFirstUnreadReplyEvent, getSessionRefetchSinceSequence, getSessionUnreadCount, useConversationStore } from "./useConversationStore";

const cursor = { lastSeenSequence: 0, lastListenedSequence: 0 };

function range(from: number, to: number): ConversationEvent[] {
  return Array.from({ length: to - from + 1 }, (_, index) => {
    const sequence = from + index;
    return {
      id: `e${String(sequence)}`, sessionId: "s", source: "claude_hook", role: "assistant", text: `m${String(sequence)}`,
      speechParagraphs: [], summarized: false, createdAt: "now", sequence, deliveryState: "received", ttsState: "idle",
      consumptionState: "seen",
    };
  });
}

const since = () => getSessionRefetchSinceSequence(useConversationStore.getState(), "s");

describe("refetch point for a paged (windowed) session", () => {
  beforeEach(() => { useConversationStore.setState({ sessions: {} }); });

  it("reconciles a live work fragment covered by the first history page", () => {
    const store = useConversationStore.getState();
    store.appendEvent({ ...range(3, 3)[0]!, kind: "tool_call" });
    store.hydrateSession("s", [
      range(1, 1)[0]!,
      { ...range(3, 3)[0]!, id: "work-2", kind: "work",
        work: { fromSequence: 2, toSequence: 3, toolCalls: 2, toolResults: 0, reasoning: 0, context: 0 } },
    ], cursor, { oldestSequence: 1, hasOlder: false, totalCount: 3 });
    expect(useConversationStore.getState().sessions.s?.events.map(row => row.id)).toEqual(["e1", "work-2"]);
    expect(since()).toBe(3);
  });

  it("only previews a retained main-thread reply matching both receipt coordinates", () => {
    const store = useConversationStore.getState();
    const reply = range(1, 1)[0]!;
    store.hydrateSession("s", [reply], cursor, {
      oldestSequence: 1, totalCount: 1, hasOlder: false,
      unreadReplies: { count: 1, firstEventId: reply.id, firstSequence: reply.sequence, throughSequence: 1 },
    });
    const session = useConversationStore.getState().sessions.s!;
    expect(getFirstUnreadReplyEvent(session)).toEqual(reply);
    for (const other of [
      { ...reply, id: "unrelated" },
      { ...reply, sequence: 2 },
      { ...reply, threadId: "side-thread" },
      { ...reply, role: "user" as const },
    ]) {
      expect(getFirstUnreadReplyEvent({ ...session, events: [other] })).toBeUndefined();
    }
  });

  it("keeps a whole-session unread position through a historical window and a live replay", () => {
    const store = useConversationStore.getState();
    const receipt = { count: 4, firstSequence: 1, firstEventId: "e1", throughSequence: 4 };
    store.hydrateSession("s", range(3, 4), cursor, {
      oldestSequence: 3, hasOlder: true, totalCount: 4, unreadReplies: receipt,
    });
    expect(getFirstUnreadReply(useConversationStore.getState().sessions.s)).toEqual({ id: "e1", sequence: 1 });
    store.appendEvent(range(5, 5)[0]!);
    store.setSessionWindow("s", range(1, 1), cursor, { oldestSequence: 1, hasOlder: false, totalCount: 5 });
    store.appendEvent(range(5, 5)[0]!);
    expect(getSessionUnreadCount(useConversationStore.getState(), "s")).toBe(5);
    store.updateCursor("s", { lastSeenSequence: 1 });
    store.mergeEvents("s", [], cursor, undefined, undefined, receipt);
    expect(getSessionUnreadCount(useConversationStore.getState(), "s")).toBe(4);
    expect(getFirstUnreadReply(useConversationStore.getState().sessions.s)).toBeUndefined();
    store.mergeEvents("s", range(2, 5), { ...cursor, lastSeenSequence: 1 }, undefined, undefined,
      { count: 4, firstSequence: 2, firstEventId: "e2", throughSequence: 5 });
    expect(getFirstUnreadReply(useConversationStore.getState().sessions.s)).toEqual({ id: "e2", sequence: 2 });
  });

  it("counts out-of-order replies once and waits for coverage before naming a read target", () => {
    const store = useConversationStore.getState();
    const seen = { ...cursor, lastSeenSequence: 4 };
    const receipt = { count: 0, firstSequence: 0, firstEventId: "", throughSequence: 4 };
    const unread = () => getSessionUnreadCount(useConversationStore.getState(), "s");
    const first = () => getFirstUnreadReply(useConversationStore.getState().sessions.s);
    store.hydrateSession("s", range(3, 4), seen, {
      oldestSequence: 3, hasOlder: true, totalCount: 4, unreadReplies: receipt,
    });
    store.appendEvent(range(6, 6)[0]!);
    expect(unread()).toBe(1);
    expect(first()).toBeUndefined();
    store.setSessionWindow("s", range(1, 2), seen, { oldestSequence: 1, hasOlder: false, totalCount: 6 });
    store.appendEvent(range(6, 6)[0]!);
    store.appendEvent(range(5, 5)[0]!);
    expect(unread()).toBe(2);
    expect(first()).toEqual({ id: "e5", sequence: 5 });
    expect(useConversationStore.getState().sessions.s?.events.map(event => event.sequence)).toEqual([1, 2, 5, 6]);

    store.mergeEvents("s", range(5, 6), seen, undefined, undefined,
      { count: 2, firstSequence: 5, firstEventId: "e5", throughSequence: 6 });
    store.mergeEvents("s", [], seen, undefined, undefined, receipt);
    expect(unread()).toBe(2);
    store.updateCursor("s", { lastSeenSequence: 6 });
    expect(unread()).toBe(0);
    expect(first()).toBeUndefined();
  });

  it("[REQ:P0-017b] a tail window refetches only what is newer than its end", () => {
    // The server returned the newest page: 743..1242 of 1,242, with older history available.
    useConversationStore.getState().hydrateSession("s", range(743, 1242), cursor, { oldestSequence: 743, hasOlder: true, totalCount: 1242 });
    expect(since()).toBe(1242);
  });

  it("[REQ:P0-017b] a page loaded around a saved place refetches from its end, not from 0", () => {
    useConversationStore.getState().setSessionWindow("s", range(1, 500), cursor, { oldestSequence: 1, hasOlder: false, totalCount: 1242 });
    expect(since()).toBe(500);
    useConversationStore.getState().setSessionWindow("s", range(300, 799), cursor, { oldestSequence: 300, hasOlder: true, totalCount: 1242 });
    expect(since()).toBe(799);
  });

  it("[REQ:P0-017b] an older page prepended to a tail window keeps the tail refetch point", () => {
    const store = useConversationStore.getState();
    store.hydrateSession("s", range(743, 1242), cursor, { oldestSequence: 743, hasOlder: true, totalCount: 1242 });
    store.prependEvents("s", range(243, 742), { oldestSequence: 243, hasOlder: true, totalCount: 1242 });
    expect(since()).toBe(1242);
  });

  it("[REQ:P0-017b] a real gap inside the window is still backfilled from before the gap", () => {
    const store = useConversationStore.getState();
    store.hydrateSession("s", range(743, 1242), cursor, { oldestSequence: 743, hasOlder: true, totalCount: 1250 });
    for (const event of range(1245, 1245)) store.appendEvent(event);
    expect(since()).toBe(1242);
  });

  it("[REQ:P0-017b] events that do not start at the window start are still a prefix gap", () => {
    // Live events arrived before any page: nothing says where history starts.
    const store = useConversationStore.getState();
    for (const event of range(5, 5)) store.appendEvent(event);
    expect(since()).toBe(0);
  });
});
