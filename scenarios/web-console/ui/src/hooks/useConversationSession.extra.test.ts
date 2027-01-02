import { decodeCaptureStatus } from "../api/messageCapture";
import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as api from "../api/conversation";
import type { ConversationEvent } from "../api/conversation";
import { getFirstUnreadReply, getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { loadConversationPageContaining, loadOlderConversationPage, refreshConversationSession, repairConversationSession, useConversationSession } from "./useConversationSession";

const event: ConversationEvent = { id: "e1", sessionId: "s", source: "agent", role: "assistant", text: "hello", speechParagraphs: ["hello"], summarized: false, createdAt: "now", deliveryState: "received", ttsState: "idle", consumptionState: "new", sequence: 1 };
const page = { capture: decodeCaptureStatus(undefined), sessionId: "s", events: [event], cursor: { lastSeenSequence: 1, lastListenedSequence: 0 }, hasMore: true, oldestSequence: 1, totalCount: 1 };

describe("conversation session orchestration", () => {
  beforeEach(() => {
    useConversationStore.setState({ sessions: {} });
    vi.restoreAllMocks();
  });

  it("repairs an offline read receipt once without marking newly fetched replies seen", async () => {
    const store = useConversationStore.getState();
    store.hydrateSession("s", [event], page.cursor);
    store.updateCursor("s", { lastSeenSequence: 2 });
    const confirmed = { lastSeenSequence: 2, lastListenedSequence: 0 };
    const write = vi.spyOn(api, "updateConversationCursor").mockResolvedValue(confirmed);
    vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce({ ...page, events: [2, 3].map(sequence => ({ ...event, sequence, id: "e" + sequence })), hasMore: false })
      .mockResolvedValueOnce({ ...page, events: [], cursor: confirmed, hasMore: false });
    await refreshConversationSession("s");
    expect(write).toHaveBeenCalledWith("s", { lastSeenSequence: 2 });
    expect(getSessionUnreadCount(useConversationStore.getState(), "s")).toBe(1);
    await refreshConversationSession("s");
    expect(write).toHaveBeenCalledTimes(1);
  });

  it.each([true, false])("loads bounded history after live notifications (cursor first %s)", async (cursorFirst) => {
    const get = vi.spyOn(api, "getConversationSession").mockResolvedValue(page);
    const store = useConversationStore.getState();
    vi.spyOn(api, "updateConversationCursor").mockResolvedValue(page.cursor);
    if (cursorFirst) store.updateCursor("s", { lastSeenSequence: 2, lastListenedSequence: 0 });
    store.appendEvent({ ...event, id: "e2", sequence: 2 });
    expect(useConversationStore.getState().sessions.s?.hydrated).toBe(false);
    await refreshConversationSession("s");
    expect(get).toHaveBeenCalledWith("s", { limit: expect.any(Number), projection: "messages" });
    const session = useConversationStore.getState().sessions.s;
    expect(session?.events.map(row => row.id)).toEqual(["e1", "e2"]);
    expect(session?.cursor.lastSeenSequence).toBe(cursorFirst ? 2 : 1);
    expect(session?.hydrated).toBe(true);
  });

  it.each(["success", "failure"])("discards a late %s and queued repair after deletion", async outcome => {
    const get = vi.spyOn(api, "getConversationSession");
    if (outcome === "success") get.mockResolvedValue(page);
    else get.mockRejectedValue(new Error("gone"));
    const read = refreshConversationSession("s");
    const repair = repairConversationSession("s");
    useConversationStore.getState().clearSession("s");
    await Promise.all([read, repair]);
    expect(get).toHaveBeenCalledTimes(1);
    expect(useConversationStore.getState().sessions.s).toBeUndefined();
  });

  it("repairs a mid-load disconnect once from the newly loaded tail", async () => {
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ ...page, hasMore: false, events: [{ ...event, id: "missed", sequence: 2 }] });
    const initial = refreshConversationSession("s");
    expect(refreshConversationSession("s")).toBe(initial);
    const repair = repairConversationSession("s");
    expect(repairConversationSession("s")).toBe(repair);
    await repair;
    expect(get).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenLastCalledWith("s", { sinceSequence: 1, projection: "messages" });
    expect(useConversationStore.getState().sessions.s?.events.map(row => row.id)).toEqual(["e1", "missed"]);
  });

  it("repairs a second dropped message while the first gap is still open", async () => {
    const row = (sequence: number) => ({ ...event, id: "e" + sequence, sequence });
    const store = useConversationStore.getState();
    store.hydrateSession("s", [event, row(3)], page.cursor);
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce({ ...page, events: [row(2), row(3)], hasMore: false })
      .mockResolvedValueOnce({ ...page, events: [row(4), row(5)], hasMore: false });
    const repair = repairConversationSession("s");
    store.appendEvent(row(5));
    await expect(repair).resolves.toMatchObject({ ok: true });
    expect(get).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenLastCalledWith("s", { sinceSequence: 3, projection: "messages" });
    expect(useConversationStore.getState().sessions.s?.events.map(item => item.sequence)).toEqual([1, 2, 3, 4, 5]);
  });

  it("reloads the newest window when a live reply races an empty snapshot", async () => {
    const second = { ...event, id: "e2", sequence: 2 };
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce({ ...page, events: [], oldestSequence: 0, hasMore: false, totalCount: 0 })
      .mockResolvedValueOnce({ ...page, events: [event, second], hasMore: false, totalCount: 2 });
    const load = refreshConversationSession("s");
    useConversationStore.getState().appendEvent(second);
    await expect(load).resolves.toMatchObject({ ok: true });
    expect(get).toHaveBeenCalledTimes(2);
    expect(get).toHaveBeenLastCalledWith("s", { limit: 50, projection: "messages" });
    expect(useConversationStore.getState().sessions.s?.events.map(item => item.sequence)).toEqual([1, 2]);
  });

  it("backs off when a final page repeatedly leaves a gap", async () => {
    const third = { ...event, id: "e3", sequence: 3 };
    useConversationStore.getState().hydrateSession("s", [event, third], page.cursor);
    const get = vi.spyOn(api, "getConversationSession").mockResolvedValue({
      ...page, events: [third], hasMore: false,
    });
    await expect(repairConversationSession("s")).resolves.toMatchObject({ ok: false, error: { retryable: true } });
    expect(get).toHaveBeenCalledTimes(2);
    expect(useConversationStore.getState().sessions.s?.events).toEqual([event, third]);
  });

  it.each(["older", "target"])("does not recreate a deleted session after a late %s page", async mode => {
    const store = useConversationStore.getState();
    store.hydrateSession("s", [{ ...event, id: "e2", sequence: 2 }], page.cursor, { oldestSequence: 2, hasOlder: true, totalCount: 2 });
    vi.spyOn(api, "getConversationSession").mockResolvedValue({ ...page, hasMore: false });
    const load = mode === "older" ? loadOlderConversationPage("s") : loadConversationPageContaining("s", 1);
    if (mode === "target") await Promise.resolve();
    store.clearSession("s");
    await expect(load).resolves.toBe(false);
    expect(useConversationStore.getState().sessions.s).toBeUndefined();
  });

  it("discards pagination for a window replaced by a history jump", async () => {
    const store = useConversationStore.getState();
    store.hydrateSession("s", [{ ...event, id: "e3", sequence: 3 }], page.cursor, { oldestSequence: 3, hasOlder: true, totalCount: 3 });
    vi.spyOn(api, "getConversationSession").mockResolvedValue({
      ...page, events: [{ ...event, id: "e2", sequence: 2 }], oldestSequence: 2,
    });
    const load = loadOlderConversationPage("s");
    store.setSessionWindow("s", [event], page.cursor, { oldestSequence: 1, hasOlder: false, totalCount: 3 });
    await expect(load).resolves.toBe(false);
    expect(useConversationStore.getState().sessions.s?.events).toEqual([event]);
  });

  it("follows a cut repair page from its last row even with a newer live tail", async () => {
    const row = (sequence: number) => ({ ...event, id: "e" + sequence, sequence });
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ ...page, events: [row(2), row(3)] })
      .mockResolvedValueOnce({ ...page, events: [row(4), row(5)], hasMore: false });
    await refreshConversationSession("s");
    useConversationStore.getState().appendEvent(row(5));
    await repairConversationSession("s");
    expect(get).toHaveBeenLastCalledWith("s", { sinceSequence: 3, projection: "messages" });
    const session = useConversationStore.getState().sessions.s;
    expect(session?.events.map(item => item.sequence)).toEqual([1, 2, 3, 4, 5]);
    expect(session?.hasSequenceGap).toBe(false);
  });

  it("repairs a skipped event arriving during initial hydration", async () => {
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ ...page, events: [{ ...event, id: "e2", sequence: 2 }], hasMore: false });
    const initial = refreshConversationSession("s");
    useConversationStore.getState().appendEvent({ ...event, id: "e3", sequence: 3 });
    await initial;
    expect(get).toHaveBeenCalledTimes(2);
    expect(useConversationStore.getState().sessions.s?.events.map(row => row.sequence)).toEqual([1, 2, 3]);
  });

  it("fails visibly when a cut forward page repeats the cursor", async () => {
    const get = vi.spyOn(api, "getConversationSession").mockResolvedValue(page);
    await refreshConversationSession("s");
    await expect(refreshConversationSession("s")).resolves.toMatchObject({ ok: false });
    expect(get).toHaveBeenCalledTimes(2);
    expect(useConversationStore.getState().sessions.s?.events).toHaveLength(1);
  });

  it("hydrates, refreshes gaps, loads older pages, and persists cursors", async () => {
    const get = vi.spyOn(api, "getConversationSession").mockResolvedValueOnce(page as never).mockResolvedValue({ ...page, hasMore: false } as never);
    const update = vi.spyOn(api, "updateConversationCursor").mockResolvedValue({ lastSeenSequence: 2, lastListenedSequence: 1 });
    await expect(refreshConversationSession("s")).resolves.toMatchObject({ ok: true, addedEvents: 1 });
    expect(useConversationStore.getState().sessions.s?.events).toHaveLength(1);
    // A second refresh returning the same event adds nothing — and says so,
    // which is what lets the pane report "up to date" instead of going quiet.
    await expect(refreshConversationSession("s")).resolves.toMatchObject({ ok: true, addedEvents: 0 });
    await expect(loadOlderConversationPage("s")).resolves.toBe(false);
    await expect(loadConversationPageContaining("s", 1)).resolves.toBe(true);
    expect(get).toHaveBeenCalled();

    const { result } = renderHook(() => useConversationSession("s", { hydrate: false }));
    act(() => { result.current.appendConversationEvent({ ...event, id: "e2", sequence: 2 } as never); });
    await act(async () => { await result.current.persistCursor({ lastSeenSequence: 2 }); });
    expect(update).toHaveBeenCalledWith("s", { lastSeenSequence: 2 });
  });

  it("keeps thread summaries from the forward probe on a cold history jump", async () => {
    const threads: api.ConversationThreadSummary[] = [{
      threadId: "child", kind: "subagent", label: "Research", description: "", parentThreadId: "",
      firstSequence: 1, lastSequence: 1, messageCount: 1, workCount: 0,
    }];
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce({ ...page, threads })
      .mockResolvedValueOnce(page);
    await expect(loadConversationPageContaining("s", 1)).resolves.toBe(true);
    expect(get).toHaveBeenCalledTimes(2);
    expect(useConversationStore.getState().sessions.s?.threads).toEqual(threads);
  });

  it.each([2, 3])("preserves reply %i delivered during a history jump and repairs only a real gap", async sequence => {
    const store = useConversationStore.getState();
    store.beginLoad("s");
    const second = { ...event, id: "e2", sequence: 2 };
    const reply = { ...event, id: "e" + sequence, sequence };
    let finish!: (value: api.ConversationSessionResponse) => void;
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce(page)
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
      .mockResolvedValue({ ...page, events: [second, reply], hasMore: false });
    const jump = loadConversationPageContaining("s", 1);
    await Promise.resolve();
    store.appendEvent(reply);
    finish({ ...page, hasMore: false });
    await expect(jump).resolves.toBe(true);
    const loaded = () => useConversationStore.getState().sessions.s;
    expect(loaded()?.events.at(-1)?.id).toBe(reply.id);
    if (sequence === 3) {
      await waitFor(() => expect(loaded()?.hasSequenceGap).toBe(false));
      expect(get).toHaveBeenLastCalledWith("s", { sinceSequence: 1, projection: "messages" });
    }
    expect(get).toHaveBeenCalledTimes(sequence);
    expect(loaded()?.events.map(row => row.id)).toEqual(sequence === 3 ? ["e1", "e2", "e3"] : ["e1", "e2"]);
    expect(getSessionUnreadCount(useConversationStore.getState(), "s")).toBe(sequence - 1);
  });

  it.each([true, false])("distinguishes a cached window from live-only rows on a history jump (hydrated %s)", async hydrated => {
    const store = useConversationStore.getState();
    const second = { ...event, id: "e2", sequence: 2 };
    if (hydrated) store.hydrateSession("s", [second], page.cursor, { oldestSequence: 2, hasOlder: true, totalCount: 2 });
    else store.appendEvent(second);
    const get = vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ ...page, hasMore: false, totalCount: 2 });
    await expect(loadConversationPageContaining("s", 1)).resolves.toBe(true);
    const ids = useConversationStore.getState().sessions.s?.events.map(row => row.id);
    expect(ids).toEqual(hydrated ? ["e1"] : ["e1", "e2"]);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("shares duplicate target requests and discards a superseded page", async () => {
    let completeFirst!: (value: api.ConversationSessionResponse) => void;
    const newer = { ...page, events: [{ ...event, id: "e2", sequence: 2 }], hasMore: false };
    const get = vi.spyOn(api, "getConversationSession")
      .mockImplementationOnce(() => new Promise(resolve => { completeFirst = resolve; }))
      .mockResolvedValue(newer);
    const first = loadConversationPageContaining("s", 1);
    expect(loadConversationPageContaining("s", 1)).toBe(first);
    const current = loadConversationPageContaining("s", 2);
    await expect(current).resolves.toBe(true);
    completeFirst(page);
    await expect(first).resolves.toBe(false);
    expect(get).toHaveBeenCalledTimes(3);
    expect(useConversationStore.getState().sessions.s?.events.map(row => row.id)).toEqual(["e2"]);
  });

  it.each([0, 1])("uses an off-window probe's unread summary only for the same read cursor (page cursor %s)", async (pageSeen) => {
    const seen = { lastSeenSequence: 0, lastListenedSequence: 0 };
    vi.spyOn(api, "getConversationSession")
      .mockResolvedValueOnce({ ...page, cursor: seen,
        unreadReplies: { count: 3, firstSequence: 1, firstEventId: "e1", throughSequence: 3 } })
      .mockResolvedValueOnce({ ...page, cursor: { ...seen, lastSeenSequence: pageSeen } });
    await expect(loadConversationPageContaining("s", 1)).resolves.toBe(true);
    const state = useConversationStore.getState();
    expect(getSessionUnreadCount(state, "s")).toBe(pageSeen === 0 ? 3 : 0);
    expect(getFirstUnreadReply(state.sessions.s)).toEqual(pageSeen === 0 ? { id: "e1", sequence: 1 } : undefined);
  });

  it("reports a typed failure on failed fetches instead of an empty session", async () => {
    vi.spyOn(api, "getConversationSession").mockRejectedValue(new Error("offline"));
    await expect(refreshConversationSession("missing")).resolves.toMatchObject({
      ok: false,
      error: { message: "offline", retryable: true },
    });
    await expect(loadConversationPageContaining("s", 0)).resolves.toBe(false);
    const { unmount } = renderHook(() => useConversationSession("s"));
    await waitFor(() => expect(useConversationStore.getState().sessions.s).toBeDefined());
    // The critical distinction: a failed load leaves a session marked failed,
    // never a hydrated one with zero events, which the view would have shown
    // as "no messages yet".
    const session = useConversationStore.getState().sessions.s;
    expect(session?.events).toEqual([]);
    expect(session?.status).toBe("failed");
    expect(session?.hydrated).toBe(false);
    unmount();
  });

  it("handles bounded-page guards, duplicate events, and optimistic cursor failures", async () => {
    expect(await loadConversationPageContaining("s", 0)).toBe(false);
    expect(await loadOlderConversationPage("missing")).toBe(false);
    useConversationStore.getState().hydrateSession("s", [event], page.cursor, { oldestSequence: 1, hasOlder: true, totalCount: 1 });
    vi.spyOn(api, "getConversationSession").mockResolvedValue({ ...page, events: [{ ...event }], hasMore: false } as never);
    expect(await loadOlderConversationPage("s")).toBe(false);
    expect(await loadConversationPageContaining("s", 5)).toBe(false);
    vi.spyOn(api, "getConversationSession").mockRejectedValue(new Error("offline"));
    expect(await loadOlderConversationPage("s")).toBe(false);
    const update = vi.spyOn(api, "updateConversationCursor").mockRejectedValue(new Error("offline"));
    const { result } = renderHook(() => useConversationSession("s", { hydrate: false }));
    await act(async () => { await result.current.persistCursor({ lastListenedSequence: 3 }); });
    expect(update).toHaveBeenCalledWith("s", { lastListenedSequence: 3 });
  });
});
