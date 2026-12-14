import { describe, it, expect, beforeEach, vi } from "vitest";
import { renderHook, act } from "@testing-library/react";
import {
  dispatchGlobalEvent,
  useGlobalEventStream,
} from "../hooks/useGlobalEventStream";
import { useConversationStore, getSessionUnreadCount, getSessionConversationEvents } from "../stores/useConversationStore";
import { useLiveStreamStore } from "../stores/useLiveStreamStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";

const { mockRefresh } = vi.hoisted(() => ({ mockRefresh: vi.fn().mockResolvedValue(true) }));
vi.mock("../hooks/useConversationSession", () => ({
  repairConversationSession: mockRefresh,
}));

// Minimal EventSource fake: captures per-kind listeners and lets tests emit.
class FakeEventSource {
  listeners: Record<string, ((e: MessageEvent) => void)[]> = {};
  closed = false;
  onopen: ((event: Event) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  constructor(public url: string) {}
  addEventListener(type: string, cb: EventListener) {
    (this.listeners[type] ||= []).push(cb as (e: MessageEvent) => void);
  }
  removeEventListener(type: string, cb: EventListener) {
    this.listeners[type] = (this.listeners[type] || []).filter((f) => f !== cb);
  }
  close() { this.closed = true; }
  emit(type: string, data: unknown) {
    for (const cb of this.listeners[type] || []) cb({ data: JSON.stringify(data) } as MessageEvent);
  }
}

function conversationEnvelope(id: number, sessionId: string, sequence: number, role: "assistant" | "user" = "assistant") {
  return {
    id,
    session_id: sessionId,
    kind: "conversation_event" as const,
    sequence,
    payload: {
      id: `${sessionId}-evt-${sequence}`,
      source: "claude_hook",
      role,
      text: `Message ${sequence}`,
      sequence,
    },
  };
}

beforeEach(() => {
  useConversationStore.setState({ sessions: {} });
  vi.restoreAllMocks();
  mockRefresh.mockReset().mockResolvedValue({ ok: true, addedEvents: 0 });
});

describe("dispatchGlobalEvent (Layer 1)", () => {
  it("appends a conversation_event into the store and counts it unread", () => {
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    expect(getSessionConversationEvents(useConversationStore.getState(), "A")).toHaveLength(1);
    expect(getSessionUnreadCount(useConversationStore.getState(), "A")).toBe(1);
  });

  it("dedupes a re-delivered event by event id (store-level)", () => {
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    dispatchGlobalEvent(conversationEnvelope(2, "A", 1)); // different globalId, same payload id
    expect(getSessionConversationEvents(useConversationStore.getState(), "A")).toHaveLength(1);
  });

  it("rechecks changed readers for loaded and loading conversations only", () => {
    const store = useConversationStore.getState();
    store.hydrateSession("loaded", [], { lastSeenSequence: 0, lastListenedSequence: 0 });
    store.beginLoad("loading");
    for (const id of ["loaded", "loading", "unopened"]) {
      dispatchGlobalEvent({ id: 1, session_id: id, kind: "conversation_capture_changed", sequence: 0, payload: {} });
    }
    expect(mockRefresh.mock.calls).toEqual([["loaded"], ["loading"]]);
  });

  it("repairs a skipped sequence once without loading unopened sessions", () => {
    useConversationStore.getState().hydrateSession("A", [], { lastSeenSequence: 0, lastListenedSequence: 0 });
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    dispatchGlobalEvent(conversationEnvelope(2, "B", 9));
    expect(mockRefresh).not.toHaveBeenCalled();
    dispatchGlobalEvent(conversationEnvelope(3, "A", 3));
    dispatchGlobalEvent(conversationEnvelope(4, "A", 4));
    expect(mockRefresh).toHaveBeenCalledTimes(1);
    expect(mockRefresh).toHaveBeenCalledWith("A");
  });

  it("does not revive a denied repair when new replies arrive", () => {
    const store = useConversationStore.getState();
    store.hydrateSession("A", [], { lastSeenSequence: 0, lastListenedSequence: 0 });
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    dispatchGlobalEvent(conversationEnvelope(3, "A", 3));
    store.failLoad("A", { retryable: false, code: "permission_denied", message: "Denied" });
    dispatchGlobalEvent(conversationEnvelope(4, "A", 4));
    expect(mockRefresh).toHaveBeenCalledTimes(1);
  });

  it("applies a conversation_event_update and surfaces summarizeError", () => {
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    const onSummarizeError = vi.fn();
    dispatchGlobalEvent({
      id: 2,
      session_id: "A",
      kind: "conversation_event_update",
      sequence: 1,
      payload: { id: "A-evt-1", speechParagraphs: ["short"], summarized: true, summarizeError: "boom" },
    }, onSummarizeError);

    const events = getSessionConversationEvents(useConversationStore.getState(), "A");
    expect(events[0]?.speechParagraphs).toEqual(["short"]);
    expect(events[0]?.summarized).toBe(true);
    expect(onSummarizeError).toHaveBeenCalledWith("A", "A-evt-1", "boom");
  });

  it("refetches the affected session on conversation_out_of_sync", () => {
    dispatchGlobalEvent({ id: 5, session_id: "A", kind: "conversation_out_of_sync", sequence: 0, payload: {} });
    expect(mockRefresh).toHaveBeenCalledWith("A");
  });

  it("refetches every tracked session when the server restarts and cannot identify the gap", () => {
    dispatchGlobalEvent(conversationEnvelope(1, "A", 1));
    dispatchGlobalEvent(conversationEnvelope(2, "B", 1));
    dispatchGlobalEvent({ id: 0, session_id: "", kind: "conversation_out_of_sync", sequence: 0, payload: {} });
    expect(mockRefresh).toHaveBeenCalledTimes(2);
    expect(mockRefresh).toHaveBeenCalledWith("A");
    expect(mockRefresh).toHaveBeenCalledWith("B");
  });
});

describe("dispatchGlobalEvent session_status (Layer 1)", () => {
  it("maps a created event into a full SessionInfo + derived supportsMessagesView", () => {
    const onSessionCreated = vi.fn();
    dispatchGlobalEvent(
      {
        id: 10,
        session_id: "ext-1",
        kind: "session_status",
        sequence: 0,
        payload: {
          action: "created",
          shell: "/bin/zsh",
          cols: 120,
          rows: 40,
          backend: "persistent",
          origin: "programmatic",
          owner: "cli",
          display_label: "nightly build",
          agent: "claude",
          created_at: "2026-07-12T00:00:00Z",
        },
      },
      undefined,
      { onSessionCreated },
    );
    expect(onSessionCreated).toHaveBeenCalledTimes(1);
    const [session, supportsMessagesView] = onSessionCreated.mock.calls[0] as [Record<string, unknown>, boolean];
    expect(session).toMatchObject({
      id: "ext-1",
      shell: "/bin/zsh",
      cols: 120,
      rows: 40,
      backend: "persistent",
      survives_restart: true, // derived from backend === "persistent"
      origin: "programmatic",
      owner: "cli",
      display_label: "nightly build",
      created_at: "2026-07-12T00:00:00Z",
    });
    expect(supportsMessagesView).toBe(true); // agent === "claude"
  });

  it("derives supportsMessagesView=false for a plain shell (agent none/absent)", () => {
    const onSessionCreated = vi.fn();
    dispatchGlobalEvent(
      { id: 11, session_id: "ext-2", kind: "session_status", sequence: 0, payload: { action: "created", agent: "none", backend: "standard" } },
      undefined,
      { onSessionCreated },
    );
    const [session, supportsMessagesView] = onSessionCreated.mock.calls[0] as [Record<string, unknown>, boolean];
    expect(supportsMessagesView).toBe(false);
    expect(session).toMatchObject({ id: "ext-2", origin: "unspecified", survives_restart: false });
  });

  it("routes a deleted event to onSessionEnded with reason 'deleted'", () => {
    const onSessionEnded = vi.fn();
    dispatchGlobalEvent(
      { id: 12, session_id: "ext-3", kind: "session_status", sequence: 0, payload: { action: "deleted" } },
      undefined,
      { onSessionEnded },
    );
    expect(onSessionEnded).toHaveBeenCalledWith("ext-3", "deleted");
  });

  it("[REQ:P0-017b] a deleted session is forgotten by the conversation and messages-view stores", () => {
    useConversationStore.getState().appendEvent({
      id: "gone-1", sessionId: "ext-9", source: "claude_hook", role: "assistant", text: "bye", speechParagraphs: ["bye"],
      summarized: false, createdAt: "now", sequence: 1, deliveryState: "received", ttsState: "idle", consumptionState: "unseen",
    });
    useMessagesViewStore.getState().setViewMode("ext-9", "messages");
    useMessagesViewStore.getState().savePosition("ext-9", { topEventId: "gone-1", topSequence: 1, offsetPx: 0, follow: false });

    dispatchGlobalEvent(
      { id: 15, session_id: "ext-9", kind: "session_status", sequence: 0, payload: { action: "deleted" } },
      undefined,
      {},
    );

    expect(useConversationStore.getState().sessions["ext-9"]).toBeUndefined();
    expect(useMessagesViewStore.getState().viewModes["ext-9"]).toBeUndefined();
    expect(useMessagesViewStore.getState().positions["ext-9"]).toBeUndefined();
  });

  it("routes a terminated event to onSessionEnded with reason 'terminated'", () => {
    const onSessionEnded = vi.fn();
    dispatchGlobalEvent(
      { id: 13, session_id: "ext-4", kind: "session_status", sequence: 0, payload: { action: "terminated", reason: "expired" } },
      undefined,
      { onSessionEnded },
    );
    expect(onSessionEnded).toHaveBeenCalledWith("ext-4", "terminated");
  });

  it("ignores an unknown/absent action without invoking any lifecycle callback", () => {
    const onSessionCreated = vi.fn();
    const onSessionEnded = vi.fn();
    dispatchGlobalEvent(
      { id: 14, session_id: "ext-5", kind: "session_status", sequence: 0, payload: {} },
      undefined,
      { onSessionCreated, onSessionEnded },
    );
    expect(onSessionCreated).not.toHaveBeenCalled();
    expect(onSessionEnded).not.toHaveBeenCalled();
  });
});

describe("dispatchGlobalEvent device_status (Layer 1)", () => {
  it("routes device connection deltas through the shared stream callback", () => {
    const onDeviceStatus = vi.fn();
    dispatchGlobalEvent(
      {
        id: 15,
        session_id: "session-1",
        kind: "device_status",
        sequence: 0,
        payload: { action: "connected", deviceId: "phone-1", deviceLabel: "Phone", deviceClass: "phone", connId: "c1" },
      },
      undefined,
      undefined,
      { onDeviceStatus },
    );
    expect(onDeviceStatus).toHaveBeenCalledWith("session-1", expect.objectContaining({ action: "connected", deviceId: "phone-1" }));
  });
});

describe("useGlobalEventStream idempotency (Layer 1)", () => {
  it("does not double-apply an event replayed with the same global id on reconnect", () => {
    const sources: FakeEventSource[] = [];
    renderHook(() => useGlobalEventStream({ createEventSource: (url) => {
      const s = new FakeEventSource(url);
      sources.push(s);
      return s as unknown as EventSource;
    } }));
    const es = sources[0];
    expect(es).toBeDefined();

    const env = conversationEnvelope(7, "A", 1);
    act(() => es?.emit("conversation_event", env));
    act(() => es?.emit("conversation_event", env)); // replayed overlap — same global id

    expect(getSessionConversationEvents(useConversationStore.getState(), "A")).toHaveLength(1);
    expect(getSessionUnreadCount(useConversationStore.getState(), "A")).toBe(1);
  });

  it("receives new messages when a restarted hub reuses a global id", () => {
    const source = new FakeEventSource("test");
    renderHook(() => useGlobalEventStream({ createEventSource: () => source as unknown as EventSource }));
    act(() => {
      source.onopen?.(new Event("open"));
      source.emit("conversation_event", conversationEnvelope(1, "A", 1));
      source.onerror?.(new Event("error"));
      source.onopen?.(new Event("open"));
      source.emit("conversation_event", conversationEnvelope(1, "A", 2));
      source.emit("conversation_event", conversationEnvelope(1, "A", 2));
    });
    expect(getSessionConversationEvents(useConversationStore.getState(), "A").map(row => row.sequence)).toEqual([1, 2]);
    expect(getSessionUnreadCount(useConversationStore.getState(), "A")).toBe(2);
  });

  it("processes every out-of-sync nudge (id:0 must not be deduped)", async () => {
    const sources: FakeEventSource[] = [];
    renderHook(() => useGlobalEventStream({ createEventSource: (url) => {
      const s = new FakeEventSource(url);
      sources.push(s);
      return s as unknown as EventSource;
    } }));
    const es = sources[0];
    const nudge = { id: 0, session_id: "A", kind: "conversation_out_of_sync", sequence: 0, payload: {} };
    act(() => es?.emit("conversation_out_of_sync", nudge));
    act(() => es?.emit("conversation_out_of_sync", nudge));
    expect(mockRefresh).toHaveBeenCalledTimes(1);
    await act(async () => {});
    expect(mockRefresh).toHaveBeenCalledTimes(2);
  });

  it("repairs live panes on reopen without fetching every archived transcript", async () => {
    const source = new FakeEventSource("test");
    const store = useConversationStore.getState();
    for (const id of ["live", "archive"]) {
      store.hydrateSession(id, [], { lastSeenSequence: 0, lastListenedSequence: 0 });
    }
    const createEventSource = () => source as unknown as EventSource;
    const { rerender, unmount } = renderHook(({ ids }) => useGlobalEventStream({ createEventSource, sessionIds: ids }),
      { initialProps: { ids: ["live"] } });
    await act(async () => { source.onopen?.(new Event("open")); });
    expect(mockRefresh.mock.calls).toEqual([["live"]]);
    rerender({ ids: ["archive"] });
    await act(async () => {
      source.emit("conversation_out_of_sync", { id: 0, session_id: "", kind: "conversation_out_of_sync", payload: {} });
    });
    expect(mockRefresh.mock.calls).toEqual([["live"], ["archive"]]);
    unmount();
  });

  it("bounds 500 reconnect repairs and prioritizes the selected pane", async () => {
    const source = new FakeEventSource("test");
    const createEventSource = vi.fn(() => source as unknown as EventSource);
    for (let i = 0; i < 500; i++) dispatchGlobalEvent(conversationEnvelope(i + 1, "p" + i, 1));
    const { rerender } = renderHook(({ activeSessionId }) => useGlobalEventStream({ createEventSource, activeSessionId }),
      { initialProps: { activeSessionId: "p499" } });
    let release!: () => void;
    const slow = new Promise<{ ok: boolean }>(resolve => { release = () => resolve({ ok: true }); });
    mockRefresh.mockResolvedValueOnce({ ok: true }).mockReturnValueOnce(slow).mockReturnValueOnce(slow);
    act(() => source.onopen?.(new Event("open")));
    expect(mockRefresh.mock.calls).toEqual([["p0"], ["p1"], ["p499"]]);
    rerender({ activeSessionId: "p450" });
    expect(createEventSource).toHaveBeenCalledTimes(1);
    act(() => source.emit("session_status", { id: 99, session_id: "p400", kind: "session_status", payload: { action: "deleted" } }));
    await act(async () => { release(); });
    expect(mockRefresh.mock.calls[3]).toEqual(["p450"]);
    expect(mockRefresh).not.toHaveBeenCalledWith("p400");
    expect(new Set(mockRefresh.mock.calls.map(([id]) => id)).size).toBe(499);
    expect(mockRefresh).toHaveBeenCalledTimes(499);
  });

  it("resumes an exhausted gap repair on fresh traffic without bypassing backoff", async () => {
    vi.useFakeTimers();
    const source = new FakeEventSource("test");
    const { unmount } = renderHook(() => useGlobalEventStream({ createEventSource: () => source as unknown as EventSource }));
    try {
      const store = useConversationStore.getState();
      store.hydrateSession("A", [], { lastSeenSequence: 0, lastListenedSequence: 0 });
      const emit = (id: number, sequence = id) => act(() => source.emit("conversation_event", conversationEnvelope(id, "A", sequence)));
      const error = { code: "unavailable", message: "Offline", retryable: true };
      mockRefresh.mockImplementation(async () => {
        store.failLoad("A", error);
        return { ok: false, error };
      });
      emit(1);
      emit(3);
      await vi.advanceTimersByTimeAsync(500);
      emit(4);
      expect(mockRefresh).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(13_500);
      expect(mockRefresh).toHaveBeenCalledTimes(4);
      await vi.advanceTimersByTimeAsync(60_000);
      emit(5, 4); // replay with a fresh global id
      expect(mockRefresh).toHaveBeenCalledTimes(4);
      const first = getSessionConversationEvents(useConversationStore.getState(), "A")[0];
      if (!first) throw new Error("Expected the first reply");
      mockRefresh.mockImplementationOnce(async () => {
        await Promise.resolve();
        store.mergeEvents("A", [{ ...first, sequence: 2, id: "A-evt-2", text: "Recovered" }]);
        return { ok: true, addedEvents: 1 };
      });
      emit(6, 5);
      emit(7, 6);
      expect(mockRefresh).toHaveBeenCalledTimes(5);
      await vi.advanceTimersByTimeAsync(0);
      emit(8, 7);
      expect(getSessionConversationEvents(useConversationStore.getState(), "A").map(e => e.sequence)).toEqual([1, 2, 3, 4, 5, 6, 7]);
      expect(useConversationStore.getState().sessions.A?.hasSequenceGap).toBe(false);
      expect(mockRefresh).toHaveBeenCalledTimes(5);
    } finally {
      unmount();
      vi.useRealTimers();
    }
  });

  it("retries transient capture failures and cancels delayed work on unmount", async () => {
    vi.useFakeTimers();
    try {
      const source = new FakeEventSource("test");
      const { unmount } = renderHook(() => useGlobalEventStream({ createEventSource: () => source as unknown as EventSource }));
      const failure = { ok: false, error: { retryable: true } };
      mockRefresh.mockResolvedValueOnce(failure).mockResolvedValueOnce(failure);
      act(() => source.emit("conversation_out_of_sync", { id: 0, session_id: "A", kind: "conversation_out_of_sync", payload: {} }));
      await vi.advanceTimersByTimeAsync(1000);
      expect(mockRefresh).toHaveBeenCalledTimes(2);
      unmount();
      await vi.advanceTimersByTimeAsync(30000);
      expect(mockRefresh).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("closes the EventSource on unmount", () => {
    const sources: FakeEventSource[] = [];
    const { unmount } = renderHook(() => useGlobalEventStream({ createEventSource: (url) => {
      const s = new FakeEventSource(url);
      sources.push(s);
      return s as unknown as EventSource;
    } }));
    const es = sources[0];
    expect(es).toBeDefined();
    expect(es?.closed).toBe(false);
    unmount();
    expect(es?.closed).toBe(true);
  });

  it("reports a stream error without tearing down a connection the browser is still retrying", () => {
    const sources: FakeEventSource[] = [];
    renderHook(() => { useGlobalEventStream({ createEventSource: (url) => {
      const s = new FakeEventSource(url);
      sources.push(s);
      return s as unknown as EventSource;
    } }); });
    const es = sources[0];
    expect(es?.onerror).toBeTypeOf("function");

    act(() => { es?.onerror?.(new Event("error")); });

    // The failure is now reported through the live-stream store — which the
    // pane renders — rather than only to the developer console. The connection
    // itself is left alone: this fake reports no readyState, standing in for
    // the CONNECTING case where the browser is still retrying on its own and a
    // second connection would just stack on top of it.
    expect(useLiveStreamStore.getState().status).toBe("reconnecting");
    expect(es?.closed).toBe(false);
    expect(sources).toHaveLength(1);
  });
});
