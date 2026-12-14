import { describe, it, expect, vi, beforeEach } from "vitest";
import type { ConversationEvent } from "../../api/conversation";
import { apiBaseMock } from "../../test-utils";

vi.mock("@vrooli/api-base", () => apiBaseMock());

import { threadAnchors } from "../../components/messages/threadAnchors";
import { refreshConversationSession } from "../useConversationSession";
import { useConversationStore } from "../../stores/useConversationStore";
import type { MessageCaptureStatus } from "../../api/conversation";
import * as api from "../../api/conversation";

const makeEvent = (id: string, sequence: number, text = "t"): ConversationEvent => ({
  id,
  sessionId: "s1",
  source: "codex_tailer",
  role: "assistant",
  text,
  speechParagraphs: [text],
  summarized: false,
  createdAt: new Date().toISOString(),
  sequence,
  deliveryState: "pending",
  ttsState: "idle",
  consumptionState: "unseen",
});

const CAPTURING: MessageCaptureStatus = {
  state: "capturing",
  reasonCode: "",
  summary: "Messages are being captured.",
  detail: "",
  remediation: "",
  transcriptPath: "",
  lastCapturedAt: "",
};

describe("refreshConversationSession", () => {
  beforeEach(() => {
    useConversationStore.setState({ sessions: {} });
  });

  it("keeps live thread anchors across delayed initial and reconnect snapshots", async () => {
    const store = useConversationStore.getState();
    const snapshot = {
      sessionId: "s1", capture: CAPTURING,
      cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
      events: [makeEvent("main", 1)], threads: [],
    };
    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValueOnce(snapshot);
    try {
      const initial = refreshConversationSession("s1");
      store.appendEvent({ ...makeEvent("a2", 2), threadId: "a" });
      await initial;
      const loaded = () => useConversationStore.getState().sessions.s1!;
      const groups = () => [...threadAnchors(loaded().events, loaded().threads ?? []).values()].flat();
      expect(groups().map(t => t.threadId)).toEqual(["a"]);
      const older = { ...groups()[0]!, label: "Reviewer", kind: "review" as const };
      spy.mockResolvedValueOnce({ ...snapshot, events: [], threads: [older] });
      const reconnect = refreshConversationSession("s1");
      store.appendEvent({ ...makeEvent("a3", 3), threadId: "a" });
      store.appendEvent({ ...makeEvent("b4", 4), threadId: "b" });
      await reconnect;
      expect(groups()).toMatchObject([
        { threadId: "a", label: "Reviewer", kind: "review", messageCount: 2, lastSequence: 3 },
        { threadId: "b", messageCount: 1, lastSequence: 4 },
      ]);
      // A summary query may also be ahead of the events page.
      spy.mockResolvedValueOnce({ ...snapshot, events: [], threads: [
        { ...older, lastSequence: 5, messageCount: 3 }, groups()[1]!,
      ] });
      await refreshConversationSession("s1");
      store.appendEvent({ ...makeEvent("a5", 5), threadId: "a" });
      expect(groups()[0]?.messageCount).toBe(3);
    } finally {
      spy.mockRestore();
    }
  });

  it("[REQ:P0-017b] a refresh while the first load is still in flight asks for a page, not the whole history", async () => {
    // Another caller has started the first load: the entry exists but holds no history yet.
    useConversationStore.getState().beginLoad("s1");
    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValue({
      sessionId: "s1",
      capture: CAPTURING,
      events: [makeEvent("e743", 743), makeEvent("e744", 744)],
      cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
      oldestSequence: 743,
      hasMore: true,
      totalCount: 744,
    });

    await refreshConversationSession("s1");

    expect(spy).toHaveBeenCalledWith("s1", { limit: 50, projection: "messages" });
    spy.mockRestore();
  });

  it("requests since_sequence=<max local sequence> when the local store is gap-free and merges only missing events", async () => {
    useConversationStore.getState().hydrateSession("s1", [
      makeEvent("e1", 1, "one"),
      makeEvent("e2", 2, "two"),
    ], { lastSeenSequence: 0, lastListenedSequence: 0 });

    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValue({
      sessionId: "s1",
      capture: CAPTURING,
      events: [makeEvent("e3", 3, "three"), makeEvent("e4", 4, "four")],
      cursor: { lastSeenSequence: 2, lastListenedSequence: 1 },
    });

    const outcome = await refreshConversationSession("s1");
    expect(outcome.ok).toBe(true);
    expect(spy).toHaveBeenCalledWith("s1", { sinceSequence: 2, projection: "messages" });

    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events.map((e) => e.id)).toEqual(["e1", "e2", "e3", "e4"]);
    expect(useConversationStore.getState().sessions["s1"]?.cursor).toEqual({
      lastSeenSequence: 2,
      lastListenedSequence: 1,
    });
  });

  it("is idempotent: server returning already-known events does not duplicate", async () => {
    useConversationStore.getState().hydrateSession("s1", [
      makeEvent("e1", 1),
      makeEvent("e2", 2),
    ], { lastSeenSequence: 0, lastListenedSequence: 0 });

    vi.spyOn(api, "getConversationSession").mockResolvedValue({
      sessionId: "s1",
      capture: CAPTURING,
      events: [makeEvent("e1", 1), makeEvent("e2", 2)],
      cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
    });

    await refreshConversationSession("s1");
    await refreshConversationSession("s1");

    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events).toHaveLength(2);
  });

  it("backfills internal sequence gaps by refetching from before the gap", async () => {
    // Local store has 1, 2, 4, 5 — sequence 3 is missing (e.g., from a
    // hydrate/append race or a dropped WS event the resync didn't recover).
    useConversationStore.getState().hydrateSession("s1", [
      makeEvent("e1", 1),
      makeEvent("e2", 2),
      makeEvent("e4", 4),
      makeEvent("e5", 5),
    ], { lastSeenSequence: 0, lastListenedSequence: 0 });

    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValue({
      sessionId: "s1",
      capture: CAPTURING,
      events: [makeEvent("e3", 3), makeEvent("e4", 4), makeEvent("e5", 5), makeEvent("e6", 6)],
      cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
    });

    const outcome = await refreshConversationSession("s1");
    expect(outcome.ok).toBe(true);
    // since_sequence must be 2 (the last contiguous sequence before the gap),
    // not 5 (the max), so the server returns the missing #3.
    expect(spy).toHaveBeenCalledWith("s1", { sinceSequence: 2, projection: "messages" });

    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events.map((e) => e.sequence)).toEqual([1, 2, 3, 4, 5, 6]);
  });

  it("keeps older messages reachable after an empty conversation fills offline", async () => {
    const cursor = { lastSeenSequence: 0, lastListenedSequence: 0 };
    useConversationStore.getState().hydrateSession("s1", [], cursor);
    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValueOnce({
      sessionId: "s1", capture: CAPTURING, cursor,
      events: [makeEvent("e743", 743), makeEvent("e744", 744)],
      oldestSequence: 743, hasMore: true, totalCount: 744,
    });
    await refreshConversationSession("s1");
    expect(spy).toHaveBeenCalledTimes(1);
    expect(useConversationStore.getState().sessions.s1).toMatchObject({
      windowOldestSequence: 743, hasOlder: true, totalCount: 744, hasSequenceGap: false,
    });
    spy.mockRestore();
  });

  it("requests a bounded snapshot when the local store is missing the prefix", async () => {
    useConversationStore.getState().hydrateSession("s1", [
      makeEvent("e3", 3),
      makeEvent("e4", 4),
    ], { lastSeenSequence: 0, lastListenedSequence: 0 });

    const spy = vi.spyOn(api, "getConversationSession").mockResolvedValue({
      sessionId: "s1",
      capture: CAPTURING,
      events: [makeEvent("e1", 1), makeEvent("e2", 2), makeEvent("e3", 3), makeEvent("e4", 4)],
      cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
    });

    await refreshConversationSession("s1");
    expect(spy).toHaveBeenCalledWith("s1", { limit: 50, projection: "messages" });
    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events.map((e) => e.sequence)).toEqual([1, 2, 3, 4]);
  });

  it("hydrateSession preserves WS-appended events that arrived during the in-flight GET", () => {
    // Simulate the race: WS event offset=3 lands first via appendEvent.
    useConversationStore.getState().appendEvent(makeEvent("e3", 3, "live"));

    // Then the initial GET response returns events 1..2 — these were the only
    // events that existed when the request was issued. Without merge-aware
    // hydrate, e3 would be wiped out, leaving a permanent gap.
    useConversationStore.getState().hydrateSession("s1", [
      makeEvent("e1", 1),
      makeEvent("e2", 2),
    ], { lastSeenSequence: 0, lastListenedSequence: 0 });

    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events.map((e) => e.sequence)).toEqual([1, 2, 3]);
  });

  it("reports a typed failure and preserves the store on fetch error", async () => {
    useConversationStore.getState().hydrateSession("s1", [makeEvent("e1", 1)], {
      lastSeenSequence: 0,
      lastListenedSequence: 0,
    });
    vi.spyOn(api, "getConversationSession").mockRejectedValue(new Error("network"));

    const outcome = await refreshConversationSession("s1");
    expect(outcome.ok).toBe(false);

    const events = useConversationStore.getState().sessions["s1"]?.events ?? [];
    expect(events).toHaveLength(1);
  });
});
