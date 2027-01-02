import { Code, ConnectError } from "@connectrpc/connect";
import { refreshConversationSession } from "../hooks/useConversationSession";
import { act, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import * as conversation from "../api/conversation";
import * as snippets from "../api/snippets";
import { UNKNOWN_CAPTURE } from "../api/messageCapture";
import MessagesPane from "../components/MessagesPane";
import { useGlobalEventStream } from "../hooks/useGlobalEventStream";
import { useConversationStore } from "../stores/useConversationStore";
import { renderWithProviders } from "../test-utils";
import { makeConversationEvents } from "./fixtures/conversationFixture";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  useConversationStore.setState({ sessions: {} });
});

function streamFixture() {
  vi.stubGlobal("ResizeObserver", class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  const source = Object.assign(new EventTarget(), {
    onopen: null as null | ((event: Event) => void),
    onerror: null as null | ((event: Event) => void),
    close: vi.fn(),
  });
  const connect = vi.fn(() => source as unknown as EventSource);
  const rows = makeConversationEvents(5).map(row => ({
    ...row, role: "assistant" as const, text: "Reply " + row.sequence,
  }));
  const cursor = { lastSeenSequence: 0, lastListenedSequence: 0 };
  const page = { sessionId: "sess-1", cursor, capture: UNKNOWN_CAPTURE, hasMore: false };
  vi.spyOn(snippets, "listSnippets").mockResolvedValue([]);
  vi.spyOn(conversation, "updateConversationCursor").mockResolvedValue(cursor);
  function Workspace({ archive = false }: { archive?: boolean }) {
    useGlobalEventStream({ createEventSource: connect, sessionIds: archive ? [] : undefined });
    return <MessagesPane readOnly={archive} focusEventId={archive ? rows[0]!.id : null}
      focusSequence={archive ? 1 : null} sessionId="sess-1" onPlayFromHere={vi.fn()} onPlayEvent={vi.fn()}
      activeSpeakingEventId={null} isTtsSpeaking={false} summarizeLevel="moderate"
      selectedVersionForEvent={() => "active"} summarizingEventId={null}
      getSummarizeError={() => null} onClearSummarizeError={vi.fn()}
      onToggleSummarized={vi.fn()} onChangeLevel={vi.fn()} playbackFocusRequest={null}
      onOpenFilePreview={vi.fn()} />;
  }
  const emit = (sequence: number, id = 1) => {
    source.dispatchEvent(new MessageEvent("conversation_event", {
      data: JSON.stringify({
        id, session_id: "sess-1", sequence, kind: "conversation_event", payload: rows[sequence - 1],
      }),
    }));
  };
  return { source, connect, rows, page, emit, Workspace };
}

it("keeps live replies delivered across a pending archive search jump", async () => {
  const { source, rows, page, emit, Workspace } = streamFixture();
  let resolvePage!: (response: conversation.ConversationSessionResponse) => void;
  const get = vi.spyOn(conversation, "getConversationSession")
    .mockResolvedValueOnce({ ...page, events: rows.slice(0, 1), hasMore: true })
    .mockImplementationOnce(() => new Promise(resolve => { resolvePage = resolve; }))
    .mockResolvedValue({ ...page, events: rows.slice(1, 3) });
  const { unmount } = renderWithProviders(<Workspace archive />);
  await act(async () => { await Promise.resolve(); });
  expect(get).toHaveBeenCalledTimes(2);
  await act(async () => {
    window.dispatchEvent(new Event("focus"));
    document.dispatchEvent(new Event("visibilitychange"));
    source.onopen?.(new Event("open"));
    source.dispatchEvent(new MessageEvent("conversation_out_of_sync", {
      data: JSON.stringify({ id: 0, session_id: "", kind: "conversation_out_of_sync", payload: {} }),
    }));
  });
  expect(get).toHaveBeenCalledTimes(2);
  act(() => emit(3));
  await act(async () => resolvePage({ ...page, events: rows.slice(0, 1) }));
  await screen.findByTestId("msg-card-fixture-2");
  act(() => emit(4, 2));
  await screen.findByTestId("msg-card-fixture-4");
  expect(screen.getByTestId("msg-card-fixture-4").closest("[data-messages-total]")).toHaveAttribute("data-messages-total", "4");
  expect(screen.getAllByTestId(/^msg-card-/).map(node => node.dataset.testid))
    .toEqual(rows.slice(0, 4).map(row => "msg-card-" + row.id));
  expect(get).toHaveBeenCalledTimes(3);
  unmount();
});

it("keeps the pane mounted through hub restart, missed replies and resumed live delivery", async () => {
  const { source, connect, rows, page, emit, Workspace } = streamFixture();
  const get = vi.spyOn(conversation, "getConversationSession")
    .mockResolvedValueOnce({ ...page, events: rows.slice(0, 1) })
    .mockResolvedValueOnce({ ...page, events: [] })
    .mockResolvedValueOnce({ ...page, events: rows.slice(2, 3), hasMore: true })
    .mockResolvedValueOnce({ ...page, events: rows.slice(3, 4) })
    .mockResolvedValue({ ...page, events: [] });
  const { unmount } = renderWithProviders(<Workspace />);
  await screen.findByTestId("msg-card-fixture-1");
  await act(async () => { source.onopen?.(new Event("open")); });
  act(() => emit(2));
  await screen.findByTestId("msg-card-fixture-2");
  await act(async () => {
    source.onerror?.(new Event("error"));
    source.onopen?.(new Event("open"));
    emit(5);
  });
  await screen.findByTestId("msg-card-fixture-4");
  expect(screen.getByTestId("msg-card-fixture-4").closest("[data-messages-total]")).toHaveAttribute("data-messages-total", "5");
  expect(get).toHaveBeenCalledWith("sess-1", { sinceSequence: 3, projection: "messages" });
  expect(screen.getAllByTestId(/^msg-card-/).map(node => node.dataset.testid))
    .toEqual(rows.map(row => "msg-card-" + row.id));
  expect(connect).toHaveBeenCalledTimes(1);
  unmount();
});

it.each(["claude", "codex", "grok", "opencode"])("rechecks %s resume after replies race a stale snapshot", async provider => {
  const { rows, page, emit, Workspace } = streamFixture();
  const pending = {
    ...page, events: rows.slice(0, 1),
    capture: { ...UNKNOWN_CAPTURE, state: "pending" as const, reasonCode: provider + "_resume_pending" },
  };
  const get = vi.spyOn(conversation, "getConversationSession").mockResolvedValue(pending);
  const { unmount } = renderWithProviders(<Workspace />);
  await act(async () => { await Promise.resolve(); });
  let release!: (response: conversation.ConversationSessionResponse) => void;
  get.mockClear().mockImplementationOnce(() => new Promise(resolve => { release = resolve; }))
    .mockResolvedValue({ ...page, events: rows.slice(0, 3), capture: { ...UNKNOWN_CAPTURE, state: "capturing" } });
  act(() => { void refreshConversationSession("sess-1"); });
  act(() => emit(2));
  act(() => emit(3, 2));
  await act(async () => release(pending));
  expect(get).toHaveBeenCalledTimes(2);
  expect(useConversationStore.getState().sessions["sess-1"]?.capture.state).toBe("capturing");
  unmount();
});

it.each([
  [Code.PermissionDenied, 0],
  [Code.Unavailable, 3],
] as const)("bounds automatic resume reads after Connect failure %s", async (code, retries) => {
  vi.useFakeTimers();
  const { page, Workspace } = streamFixture();
  const get = vi.spyOn(conversation, "getConversationSession").mockResolvedValueOnce({
    ...page, events: [],
    capture: { ...UNKNOWN_CAPTURE, state: "pending", reasonCode: "codex_resume_pending" },
  }).mockRejectedValue(new ConnectError("failed", code));
  const { unmount } = renderWithProviders(<Workspace />);
  try {
    await act(async () => { await Promise.resolve(); });
    for (let i = 0; i < 30; i++) {
      await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
    }
    expect(get).toHaveBeenCalledTimes(2 + retries);

    get.mockClear().mockResolvedValueOnce({
      ...page, events: [],
      capture: { ...UNKNOWN_CAPTURE, state: "pending", reasonCode: "codex_resume_pending" },
    }).mockResolvedValue({
      ...page, events: [], capture: { ...UNKNOWN_CAPTURE, state: "capturing" },
    });
    await act(async () => { window.dispatchEvent(new Event("focus")); });
    expect(get).toHaveBeenCalledTimes(1);
    await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
    expect(useConversationStore.getState().sessions["sess-1"]?.capture.state).toBe("capturing");
    await act(async () => { await vi.advanceTimersByTimeAsync(9000); });
    expect(get).toHaveBeenCalledTimes(2);
  } finally {
    unmount();
    vi.useRealTimers();
  }
});
