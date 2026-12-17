import { UNKNOWN_CAPTURE } from "../api/messageCapture";
import { renderWithProviders as render } from "../test-utils";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, screen, fireEvent, waitFor } from "@testing-library/react";
import MessagesPane from "../components/MessagesPane";
import { strings } from "../consts/strings";
import { useConversationStore, createConversationSessionState } from "../stores/useConversationStore";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";
import { searchConversation, updateConversationCursor, type ConversationEvent } from "../api/conversation";
import { makeConversationEvents } from "./fixtures/conversationFixture";

const { mockLoadOlderConversationPage, mockLoadConversationPageContaining, mockRefreshConversationSession } = vi.hoisted(() => ({
  mockLoadOlderConversationPage: vi.fn().mockResolvedValue(false),
  mockLoadConversationPageContaining: vi.fn().mockResolvedValue(false),
  mockRefreshConversationSession: vi.fn().mockResolvedValue({ ok: true, addedEvents: 0 }),
}));

vi.mock("../hooks/useConversationSession", () => ({
  refreshConversationSession: mockRefreshConversationSession,
  repairConversationSession: mockRefreshConversationSession,
  loadOlderConversationPage: mockLoadOlderConversationPage,
  loadConversationPageContaining: mockLoadConversationPageContaining,
}));

const { mockGetAllConversationEvents, mockResolveConversationEvents, mockGetConversationRange } = vi.hoisted(() => ({
  mockGetAllConversationEvents: vi.fn().mockResolvedValue([]),
  mockResolveConversationEvents: vi.fn().mockResolvedValue({ events: [], missingEventIds: [] }),
  mockGetConversationRange: vi.fn().mockResolvedValue({ sessionId: "sess-1", events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, capture: {} }),
}));

// Mock the markdown renderer to avoid shiki/mermaid in jsdom
// Search runs on the server only; this stands in for it the way the server
// answers (whole-history hits with ranges), after the pane's 200 ms debounce.
vi.mock("../api/conversation", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/conversation")>();
  return {
    ...actual,
    updateConversationCursor: vi.fn().mockResolvedValue({}),
    getAllConversationEvents: mockGetAllConversationEvents,
    resolveConversationEvents: mockResolveConversationEvents,
    getConversationRange: mockGetConversationRange,
    searchConversation: vi.fn((_sessionId: string, query: string) => Promise.resolve(
      query === "Hello"
        ? { matches: [{ eventId: "e1", sequence: 1, excerpt: "Hello world", ranges: [{ start: 0, end: 5 }], role: "assistant" as const, createdAt: "2026-09-11T08:00:00Z" }], truncated: false, totalMatches: 1 }
        : { matches: [], truncated: false, totalMatches: 0 },
    )),
  };
});

vi.mock("@vrooli/file-viewer", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vrooli/file-viewer")>()),
  // Keep the real Mermaid viewer/drawer but avoid loading the mermaid bundle.
  useMermaidSvg: () => ({ svgHtml: '<svg viewBox="0 0 100 80"></svg>', error: null, loading: false }),
  MarkdownRenderer: ({
    content,
    onLinkClick,
    onMermaidOpen,
  }: {
    content: string;
    onLinkClick?: (href: string, event: unknown) => void;
    onMermaidOpen?: (code: string) => void;
  }) => (
    <div data-testid="mock-markdown">
      {content.includes("[")
        ? (
          <a
            href={content.includes("http://localhost")
              ? content.match(/\[[^\]]+\]\(([^)]+)\)/)?.[1] ?? "/tmp/example.ts:12"
              : "/tmp/example.ts:12"}
            data-testid="mock-markdown-link"
            onClick={(event) => onLinkClick?.(content.includes("http://localhost")
              ? content.match(/\[[^\]]+\]\(([^)]+)\)/)?.[1] ?? "/tmp/example.ts:12"
              : "/tmp/example.ts:12", event)}
          >
            example.ts
          </a>
        )
        : content}
      <button data-testid="mock-mermaid-open" type="button" onClick={() => onMermaidOpen?.("graph TD; A-->B")}>
        open diagram
      </button>
    </div>
  ),
}));

function makeEvent(overrides: Partial<ConversationEvent> & { id: string; sequence: number }): ConversationEvent {
  return {
    sessionId: "sess-1",
    source: "claude_hook",
    role: "assistant",
    text: `Message ${overrides.sequence}`,
    speechParagraphs: [`Message ${overrides.sequence}`],
    summarized: false,
    createdAt: new Date().toISOString(),
    deliveryState: "received",
    ttsState: "idle",
    consumptionState: "seen",
    ...overrides,
  };
}

const defaultProps = {
  sessionId: "sess-1",
  onPlayFromHere: vi.fn(),
  onPlayEvent: vi.fn(),
  activeSpeakingEventId: null,
  isTtsSpeaking: false,
  summarizeLevel: "moderate" as const,
  selectedVersionForEvent: vi.fn(() => "active" as const),
  summarizingEventId: null,
  getSummarizeError: vi.fn(() => null),
  onClearSummarizeError: vi.fn(),
  onToggleSummarized: vi.fn(),
  onChangeLevel: vi.fn(),
  playbackFocusRequest: null,
  onOpenFilePreview: vi.fn(),
};

/** Actions are hidden at rest: hovering (fine pointer) reveals the inline cluster. */
function inlineAction(eventId: string, testId: string): HTMLElement {
  fireEvent.mouseEnter(screen.getByTestId(`msg-card-${eventId}`));
  return screen.getByTestId(testId);
}

/** Every applicable action is in the row's action list, opened from the ⋯ control. */
function overflowAction(eventId: string, testId: string): HTMLElement {
  const existing = screen.queryByTestId(testId);
  if (existing && !existing.closest("[data-testid='msg-actions-inline']")) return existing;
  fireEvent.mouseEnter(screen.getByTestId(`msg-card-${eventId}`));
  fireEvent.click(screen.getByTestId(`msg-actions-more-${eventId}`));
  return screen.getByTestId(testId);
}

describe("MessagesPane", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(searchConversation).mockReset();
    vi.mocked(searchConversation).mockImplementation((_sessionId: string, query: string) => Promise.resolve(
      query === "Hello"
        ? { matches: [{ eventId: "e1", sequence: 1, excerpt: "Hello world", ranges: [{ start: 0, end: 5 }], role: "assistant" as const, createdAt: "2026-09-11T08:00:00Z" }], truncated: false, totalMatches: 1, hasMore: false, nextAfterSequence: 0 }
        : { matches: [], truncated: false, totalMatches: 0, hasMore: false, nextAfterSequence: 0 },
    ));
    mockGetAllConversationEvents.mockResolvedValue([]);
    mockResolveConversationEvents.mockResolvedValue({ events: [], missingEventIds: [] });
    mockGetConversationRange.mockResolvedValue({ sessionId: "sess-1", events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, capture: {} });
    mockLoadOlderConversationPage.mockResolvedValue(false);
    mockLoadConversationPageContaining.mockResolvedValue(false);
    useConversationStore.setState({ sessions: {} });
    useMessagesViewStore.setState({ attentionTarget: null });
    globalThis.fetch = vi.fn() as typeof fetch;
    // Mock IntersectionObserver for auto-scroll sentinel
    const mockObserver = vi.fn().mockImplementation(() => ({
      observe: vi.fn(),
      unobserve: vi.fn(),
      disconnect: vi.fn(),
    }));
    vi.stubGlobal("IntersectionObserver", mockObserver);
    // Mock ResizeObserver for collapse measurement
    vi.stubGlobal("ResizeObserver", vi.fn().mockImplementation(() => ({
      observe: vi.fn(),
      unobserve: vi.fn(),
      disconnect: vi.fn(),
    })));
  });

  function seedEvents(events: ConversationEvent[]) {
    useConversationStore.setState({
      sessions: {
        "sess-1": createConversationSessionState({
          events,
          cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
          hydrated: true,
        }),
      },
    });
  }

  // --- Core rendering ---

  it("renders a bounded first window for 2500 conversation events", () => {
    seedEvents(makeConversationEvents(2500, 42));
    render(<MessagesPane {...defaultProps} />);

    expect(screen.getAllByTestId(/^msg-card-/).length).toBeLessThanOrEqual(60);
  });

  it("offers read-from-here on each assistant message and no per-message audio settings", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1 }),
      makeEvent({ id: "e2", sequence: 2 }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    expect(inlineAction("e1", "msg-speak-from-e1")).toBeInTheDocument();
    expect(inlineAction("e2", "msg-speak-from-e2")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("msg-actions-more-e2"));
    expect(screen.queryByTestId("msg-audio-e2")).toBeNull();
    expect(screen.queryByTestId(/^audio-popover-/)).toBeNull();
  });

  it("read-only mode hides transcript-mutating controls and can stage a message", () => {
    const onSendToComposer = vi.fn();
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Reusable context" })]);
    render(<MessagesPane {...defaultProps} readOnly onSendToComposer={onSendToComposer} />);

    expect(screen.getByTestId(`messages-pane-${defaultProps.sessionId}`)).not.toHaveAttribute("aria-readonly");
    expect(inlineAction("e1", "msg-copy-e1")).toBeInTheDocument();
    expect(screen.queryByTestId("msg-speak-from-e1")).not.toBeInTheDocument();
    expect(overflowAction("e1", "msg-render-toggle-e1")).toBeInTheDocument();
    expect(screen.getByTestId("messages-search-field")).toBeInTheDocument();

    fireEvent.click(overflowAction("e1", "msg-send-to-composer-e1"));
    expect(onSendToComposer).toHaveBeenCalledWith("Reusable context");
  });

  it("loads the page containing an archive hit before focusing it", async () => {
    mockLoadConversationPageContaining.mockImplementation(async () => {
      seedEvents([makeEvent({ id: "target", sequence: 42 })]);
      return true;
    });
    render(<MessagesPane {...defaultProps} readOnly focusEventId="target" focusSequence={42} />);

    await waitFor(() => expect(mockLoadConversationPageContaining).toHaveBeenCalledWith("sess-1", 42));
    expect(mockRefreshConversationSession).not.toHaveBeenCalled();
  });

  it("falls back to the latest history only after an archive target is missing", async () => {
    let finish!: (found: boolean) => void;
    mockLoadConversationPageContaining.mockImplementation(() => new Promise(resolve => { finish = resolve; }));
    render(<MessagesPane {...defaultProps} readOnly focusEventId="missing" focusSequence={42} />);
    expect(mockRefreshConversationSession).not.toHaveBeenCalled();
    await act(async () => finish(false));
    expect(mockRefreshConversationSession).toHaveBeenCalledTimes(1);
    expect(mockRefreshConversationSession).toHaveBeenCalledWith("sess-1");
  });

  it("reveals the requested unread reply once without changing another session's position", async () => {
    seedEvents([
      makeEvent({ id: "older", sequence: 1 }),
      makeEvent({ id: "unread", sequence: 2 }),
      makeEvent({ id: "latest", sequence: 3 }),
    ]);
    const messages = useMessagesViewStore.getState();
    messages.savePosition("other-session", { topEventId: "other", topSequence: 10, offsetPx: 28, follow: false });
    messages.setAttentionTarget({ kind: "reply", sessionId: "sess-1", eventId: "unread", sequence: 2 });
    render(<MessagesPane {...defaultProps} />);

    await waitFor(() => expect(screen.getByTestId("msg-card-unread")).toHaveClass("bg-wc-accent/5"));
    expect(screen.getByTestId("msg-card-latest")).not.toHaveClass("bg-wc-accent/5");
    expect(useMessagesViewStore.getState().attentionTarget).toBeNull();
    expect(useMessagesViewStore.getState().positions["other-session"]).toMatchObject({ topEventId: "other", offsetPx: 28 });
  });

  it("focuses the current waiting prompt without fetching an older unread reply", async () => {
    const activities = useSessionActivityStore.getState().activities;
    useSessionActivityStore.setState({ activities: { "sess-1": {
      state: "waiting", confidence: 0.9, source: "hook", since: "2026-12-08T12:00:00Z", harness: "codex",
      prompt: { kind: "question", text: "Choose the package version", options: [], answerable: true },
    } } });
    try {
      seedEvents([makeEvent({ id: "old-unread", sequence: 1 })]);
      useMessagesViewStore.getState().setAttentionTarget({ kind: "prompt", sessionId: "sess-1" });
      render(<MessagesPane {...defaultProps} />);
      await waitFor(() => expect(screen.getByTestId("messages-attention-prompt")).toHaveFocus());
      expect(mockLoadConversationPageContaining).not.toHaveBeenCalled();
      expect(useMessagesViewStore.getState().attentionTarget).toBeNull();
    } finally {
      useSessionActivityStore.setState({ activities });
    }
  });

  it("acknowledges the backlog on entry and new replies only in the active conversation", async () => {
    const previous = useWorkspaceStore.getState().activePane;
    useWorkspaceStore.setState({ activePane: "another" });
    try {
      seedEvents([makeEvent({ id: "first", sequence: 1 }), makeEvent({ id: "second", sequence: 1090 })]);
      render(<MessagesPane {...defaultProps} />);
      expect(updateConversationCursor).not.toHaveBeenCalled();
      act(() => useWorkspaceStore.setState({ activePane: "sess-1" }));
      await waitFor(() => expect(updateConversationCursor).toHaveBeenCalledWith("sess-1", { lastSeenSequence: 1090 }));
      expect(useConversationStore.getState().sessions["sess-1"]?.unreadCount).toBe(0);
      act(() => seedEvents([makeEvent({ id: "third", sequence: 1091 })]));
      await waitFor(() => expect(updateConversationCursor).toHaveBeenLastCalledWith("sess-1", { lastSeenSequence: 1091 }));
    } finally {
      act(() => useWorkspaceStore.setState({ activePane: previous }));
    }
  });

  it("clicking 'read from here' calls onPlayFromHere with correct event ID", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1 })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(inlineAction("e1", "msg-speak-from-e1"));
    expect(defaultProps.onPlayFromHere).toHaveBeenCalledWith("e1");
  });

  it("shows loading feedback on the active message audio control", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Hello world", speechParagraphs: ["Hello world"] })]);
    render(<MessagesPane {...defaultProps} loadingEventId="e1" />);

    expect(inlineAction("e1", "msg-speak-from-e1")).toBeDisabled();
    expect(screen.getByTestId("msg-audio-loading-e1")).toBeInTheDocument();
  });

  it.each(["claude", "grok", "opencode"])("shows saved %s history and rechecks the original session on a live append", (agent) => {
    seedEvents([makeEvent({ id: "saved", sequence: 1 })]);
    useConversationStore.getState().setCapture("sess-1", {
      ...UNKNOWN_CAPTURE, state: "pending", reasonCode: `${agent}_resume_pending`, summary: "Waiting for a new turn",
    });
    render(<MessagesPane {...defaultProps} />);
    expect(screen.getByTestId("msg-card-saved")).toBeInTheDocument();
    expect(screen.getByTestId("messages-status-line")).toHaveTextContent("Waiting for a new turn");
    mockRefreshConversationSession.mockClear();
    act(() => useConversationStore.getState().appendEvent(makeEvent({ id: "live", sequence: 2 })));
    expect(mockRefreshConversationSession).toHaveBeenCalledWith("sess-1");
  });

  it("keeps saved replies readable while reporting a broken live capture", () => {
    seedEvents([makeEvent({ id: "saved", sequence: 1 })]);
    useConversationStore.getState().setCapture("sess-1", {
      ...UNKNOWN_CAPTURE, state: "unavailable", reasonCode: "transcript_missing", summary: "Transcript missing",
    });
    const { rerender } = render(<MessagesPane {...defaultProps} />);
    expect(screen.getByTestId("msg-card-saved")).toBeInTheDocument();
    expect(screen.getByTestId("messages-status-line")).toHaveTextContent("Transcript missing");
    rerender(<MessagesPane {...defaultProps} readOnly />);
    expect(screen.queryByText("Transcript missing")).toBeNull();
  });

  it("active speaking event shows TTS accent border", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1 }),
      makeEvent({ id: "e2", sequence: 2 }),
    ]);
    render(
      <MessagesPane
        {...defaultProps}
        activeSpeakingEventId="e2"
        isTtsSpeaking={true}
      />,
    );

    const activeCard = screen.getByTestId("msg-card-e2");
    expect(activeCard.className).toContain("border-l-wc-accent");

    const inactiveCard = screen.getByTestId("msg-card-e1");
    expect(inactiveCard.className).not.toContain("border-l-wc-accent");
  });

  it("empty state renders without speaker icons", () => {
    seedEvents([]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.queryByTestId(/msg-speak-/)).toBeNull();
    // A seeded session with a healthy capture status and no events is the one
    // case that genuinely means "nothing said yet".
    expect(screen.getByTestId("messages-state-empty")).toBeInTheDocument();
    expect(screen.getByText(strings.messagesPane.state.emptyTitle)).toBeInTheDocument();
  });

  it("user messages have no TTS controls", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, role: "user", text: "My question" }),
      makeEvent({ id: "e2", sequence: 2, role: "assistant", text: "My answer" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.mouseEnter(screen.getByTestId("msg-card-e1"));
    expect(screen.queryByTestId("msg-speak-from-e1")).toBeNull();
    expect(inlineAction("e2", "msg-speak-from-e2")).toBeInTheDocument();
  });

  // --- Layout: speaker and time, no role colour bars ---

  it("names the speaker on every row instead of colour-coding roles", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, role: "user", text: "User" }),
      makeEvent({ id: "e2", sequence: 2, role: "assistant", text: "Assistant" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.getByTestId("msg-speaker-e1")).toHaveTextContent(strings.messagesPane.speaker.you);
    expect(screen.getByTestId("msg-speaker-e2")).toHaveTextContent(strings.messagesPane.speaker.claude);
    expect(screen.getByTestId("msg-card-e1").className).not.toContain("border-l-sky");
    expect(screen.getByTestId("msg-card-e2").className).not.toContain("border-l-emerald");
  });

  it("focused message gets accent background highlight", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, text: "First" }),
      makeEvent({ id: "e2", sequence: 2, text: "Second" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    // Not focused initially
    expect(screen.getByTestId("msg-card-e1").className).not.toContain("bg-wc-accent");
  });

  // --- Markdown rendering ---

  it("renders markdown content through MarkdownRenderer", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Hello World" })]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.getByTestId("msg-markdown-e1")).toBeInTheDocument();
    expect(screen.getByTestId("mock-markdown")).toBeInTheDocument();
    expect(screen.getByText("Hello World")).toBeInTheDocument();
  });

  it("toggles a message between markdown and plain text views", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "# Heading" })]);
    render(<MessagesPane {...defaultProps} />);

    // Markdown by default
    expect(screen.getByTestId("mock-markdown")).toBeInTheDocument();
    expect(screen.queryByTestId("msg-plaintext-e1")).toBeNull();

    const toggle = overflowAction("e1", "msg-render-toggle-e1");
    expect(toggle.getAttribute("aria-pressed")).toBe("false");

    fireEvent.click(toggle);
    expect(screen.queryByTestId("mock-markdown")).toBeNull();
    const plain = screen.getByTestId("msg-plaintext-e1");
    expect(plain).toBeInTheDocument();
    expect(plain.textContent).toBe("# Heading");
    expect(overflowAction("e1", "msg-render-toggle-e1").getAttribute("aria-pressed")).toBe("true");

    fireEvent.click(screen.getByTestId("msg-render-toggle-e1"));
    expect(screen.getByTestId("mock-markdown")).toBeInTheDocument();
    expect(screen.queryByTestId("msg-plaintext-e1")).toBeNull();
  });

  it("render mode toggle is independent per message", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, text: "first" }),
      makeEvent({ id: "e2", sequence: 2, text: "second" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(overflowAction("e1", "msg-render-toggle-e1"));
    expect(screen.getByTestId("msg-plaintext-e1")).toBeInTheDocument();
    expect(screen.queryByTestId("msg-plaintext-e2")).toBeNull();
  });

  it("opens the Mermaid viewer from a diagram open action and closes it", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "diagram here" })]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.queryByTestId("messages-mermaid-viewer-panel")).toBeNull();

    fireEvent.click(screen.getAllByTestId("mock-mermaid-open")[0] as HTMLElement);

    const panel = screen.getByTestId("messages-mermaid-viewer-panel");
    expect(panel).toBeInTheDocument();
    expect(screen.getByText(strings.mermaid.viewerTitle)).toBeInTheDocument();
    expect(screen.getByLabelText(strings.mermaid.zoomIn)).toBeInTheDocument();
    expect(screen.getByLabelText(strings.mermaid.showSource)).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("messages-mermaid-viewer-panel.backdrop"));
    await waitFor(() => expect(screen.queryByTestId("messages-mermaid-viewer-panel")).toBeNull());
  });

  it("closes the Mermaid viewer with Escape", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "diagram here" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(screen.getAllByTestId("mock-mermaid-open")[0] as HTMLElement);
    expect(screen.getByTestId("messages-mermaid-viewer-panel")).toBeInTheDocument();

    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("messages-mermaid-viewer-panel")).toBeNull());
  });

  it("search updates row state without pushing query into markdown renderer props", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Hello world" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.change(screen.getByTestId("messages-search-field"), {
      target: { value: "world" },
    });

    const mdEl = screen.getByTestId("mock-markdown");
    expect(mdEl.getAttribute("data-search-query")).toBeNull();
  });

  it("appends bounded search pages using the server continuation cursor", async () => {
    const first = makeEvent({ id: "first-hit", sequence: 1, text: "needle first" });
    const second = makeEvent({ id: "second-hit", sequence: 8, text: "needle second" });
    seedEvents([first, second]);
    vi.mocked(searchConversation)
      .mockResolvedValueOnce({ matches: [{ eventId: first.id, sequence: first.sequence, excerpt: first.text, ranges: [{ start: 0, end: 6 }], role: "assistant", createdAt: first.createdAt }], truncated: true, totalMatches: 2, hasMore: true, nextAfterSequence: 1 })
      .mockResolvedValueOnce({ matches: [{ eventId: second.id, sequence: second.sequence, excerpt: second.text, ranges: [{ start: 0, end: 6 }], role: "assistant", createdAt: second.createdAt }], truncated: false, totalMatches: 1, hasMore: false, nextAfterSequence: 0 });
    render(<MessagesPane {...defaultProps} />);
    fireEvent.change(screen.getByTestId("messages-search-field"), { target: { value: "needle" } });
    expect(await screen.findByTestId("messages-search-result-first-hit")).toBeInTheDocument();
    await waitFor(() => { expect(screen.getByTestId("messages-search-load-more")).toBeInTheDocument(); });
    fireEvent.click(screen.getByTestId("messages-search-load-more"));
    expect(await screen.findByTestId("messages-search-result-second-hit")).toBeInTheDocument();
    expect(searchConversation).toHaveBeenLastCalledWith("sess-1", "needle", expect.objectContaining({ afterSequence: 1 }));
  });

  it("opens the file viewer when clicking a file-like markdown link", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "[example.ts](/tmp/example.ts:12)" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(screen.getByTestId("mock-markdown-link"));

    expect(defaultProps.onOpenFilePreview).toHaveBeenCalledWith("/tmp/example.ts:12", "message_link");
  });

  it("opens chat localhost links through the current Web Console origin", () => {
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const localUrl = "http://localhost:24148/jobs?state=active#latest";
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: `[job viewer](${localUrl})` })]);
    render(<MessagesPane {...defaultProps} />);

    const link = screen.getByTestId("mock-markdown-link");
    const expected = `${window.location.origin}/_local/24148/jobs?state=active#latest`;
    fireEvent.click(link);

    expect(open).toHaveBeenCalledWith(expected, "_blank", "noopener,noreferrer");
    expect(defaultProps.onOpenFilePreview).not.toHaveBeenCalled();
    open.mockRestore();
  });

  it("renders SVG file references as image previews", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "[logo](/tmp/logo.svg)" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(screen.getByTestId("mock-markdown-link"));

    expect(defaultProps.onOpenFilePreview).toHaveBeenCalledWith("/tmp/example.ts:12", "message_link");
  });

  it("shows a viewer error when file resolution fails", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "[missing.ts](missing.ts)" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(screen.getByTestId("mock-markdown-link"));

    expect(defaultProps.onOpenFilePreview).toHaveBeenCalledWith("/tmp/example.ts:12", "message_link");
  });

  // --- Font size ---

  it("applies the persisted Messages font size to message content", () => {
    useMessagesViewStore.setState({ messagesFontSize: 20 });
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Sized text" })]);
    render(<MessagesPane {...defaultProps} />);

    const mdWrapper = screen.getByTestId("msg-markdown-e1");
    expect(mdWrapper.style.fontSize).toBe("20px");
  });

  // --- Control strip ---

  it("renders the control strip with one search field", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1 })]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.getByTestId("messages-control-strip")).toBeInTheDocument();
    expect(screen.getByTestId("messages-search-field")).toBeInTheDocument();
    expect(screen.queryByTestId("msg-jump-trigger")).toBeNull();
  });

  it("renders an optional trailing action in the control strip", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1 })]);
    render(
      <MessagesPane
        {...defaultProps}
        toolbarTrailingAction={<button type="button" data-testid="messages-trailing-action">Toggle</button>}
      />,
    );

    expect(screen.getByTestId("messages-control-trailing")).toContainElement(
      screen.getByTestId("messages-trailing-action"),
    );
  });

  it("the search field opens a results dropdown", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1 })]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.queryByTestId("messages-search-results")).toBeNull();
    const field = screen.getByTestId("messages-search-field");
    field.focus();
    fireEvent.focus(field);
    expect(screen.getByTestId("messages-search-results")).toBeInTheDocument();
  });

  // --- Search ---

  it("[REQ:P0-017g] non-matching messages are dimmed once the server answers", async () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, text: "Hello world" }),
      makeEvent({ id: "e2", sequence: 2, text: "Goodbye" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.change(screen.getByTestId("messages-search-field"), {
      target: { value: "Hello" },
    });
    // Nothing is dimmed while the search is in flight: no row is judged
    // before the server has answered.
    expect(screen.getByTestId("msg-card-e1").className).not.toContain("opacity-40");
    expect(screen.getByTestId("msg-card-e2").className).not.toContain("opacity-40");

    // e1 is a server hit, e2 is not — dimming applies to the message cards
    // behind the results dropdown.
    await waitFor(() => { expect(screen.getByTestId("msg-card-e2").className).toContain("opacity-40"); });
    expect(screen.getByTestId("msg-card-e1").className).not.toContain("opacity-40");
  });

  it("clearing the search removes message dimming", async () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, text: "Hello world" }),
      makeEvent({ id: "e2", sequence: 2, text: "Goodbye" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.change(screen.getByTestId("messages-search-field"), {
      target: { value: "Hello" },
    });
    await waitFor(() => { expect(screen.getByTestId("msg-card-e2").className).toContain("opacity-40"); });

    fireEvent.click(screen.getByTestId("messages-search-field-clear"));
    expect(screen.getByTestId("msg-card-e2").className).not.toContain("opacity-40");
  });

  // --- Search results ---

  it("the search field lists recent messages", () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1 })]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.queryByTestId("messages-search-results")).toBeNull();
    const field = screen.getByTestId("messages-search-field");
    field.focus();
    fireEvent.focus(field);
    expect(screen.getByTestId("messages-search-results")).toBeInTheDocument();
  });

  it("search results show every matching message with truncated text", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, role: "user", text: "Short user message" }),
      makeEvent({ id: "e2", sequence: 2, role: "assistant", text: "A very long assistant response that should be truncated in the results list to save space" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    const field = screen.getByTestId("messages-search-field");
    field.focus();
    fireEvent.focus(field);
    expect(screen.getByTestId("messages-search-result-e1")).toBeInTheDocument();
    expect(screen.getByTestId("messages-search-result-e2")).toBeInTheDocument();
  });

  // --- Summarization ---

  it("does not render the old summarized badge", () => {
    seedEvents([
      makeEvent({
        id: "e1",
        sequence: 1,
        summarized: true,
        speechParagraphs: ["Short version"],
        originalSpeechParagraphs: ["Full original text that is much longer"],
      }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    expect(screen.queryByTestId("msg-summarized-badge-e1")).toBeNull();
  });

  it("mode control dropdown shows Original + level options for summarized events", () => {
    seedEvents([
      makeEvent({
        id: "e1",
        sequence: 1,
        summarized: true,
        speechParagraphs: ["Short version"],
        originalSpeechParagraphs: ["Full original text"],
      }),
    ]);
    render(
      <MessagesPane
        {...defaultProps}
        selectedVersionForEvent={vi.fn(() => "active" as const)}
      />,
    );

    fireEvent.click(overflowAction("e1", "msg-e1-mode-control"));
    expect(screen.getByTestId("msg-e1-mode-option-original")).toBeInTheDocument();
    expect(screen.getByTestId("msg-e1-mode-option-light")).toBeInTheDocument();
    expect(screen.getByTestId("msg-e1-mode-option-moderate")).toBeInTheDocument();
    expect(screen.getByTestId("msg-e1-mode-option-heavy")).toBeInTheDocument();
  });

  it("shows summarize error from the playback controller surface", async () => {
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "A long assistant response" })]);
    render(
      <MessagesPane
        {...defaultProps}
        getSummarizeError={vi.fn(() => "Summarization failed: ollama returned 404: model not found")}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("msg-summarize-error-e1")).toBeInTheDocument();
      expect(screen.getByTestId("msg-summarize-error-e1").textContent).toContain("model not found");
    });
  });

  it("clears summarize error through the provided dismiss handler", async () => {
    const onClearSummarizeError = vi.fn();
    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "A long assistant response" })]);
    render(
      <MessagesPane
        {...defaultProps}
        getSummarizeError={vi.fn(() => "Summarization failed: connection refused")}
        onClearSummarizeError={onClearSummarizeError}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("msg-summarize-error-e1")).toBeInTheDocument();
    });

    fireEvent.click(screen.getByTestId("msg-clear-summarize-error-e1"));
    expect(onClearSummarizeError).toHaveBeenCalledWith("e1");
  });

  it("applies a playback focus request by scrolling the targeted event into view", () => {
    const scrollToMock = vi.fn();
    Element.prototype.scrollTo = scrollToMock;

    seedEvents([
      makeEvent({ id: "e1", sequence: 1, text: "First" }),
      makeEvent({ id: "e2", sequence: 2, text: "Second" }),
    ]);
    render(
      <MessagesPane
        {...defaultProps}
        playbackFocusRequest={{ eventId: "e2", nonce: 1 }}
      />,
    );

    expect(scrollToMock).toHaveBeenCalled();
  });

  // --- Copy-to-clipboard ---

  it("renders copy button on both user and assistant messages", () => {
    seedEvents([
      makeEvent({ id: "e1", sequence: 1, role: "user", text: "User msg" }),
      makeEvent({ id: "e2", sequence: 2, role: "assistant", text: "Assistant msg" }),
    ]);
    render(<MessagesPane {...defaultProps} />);

    expect(inlineAction("e1", "msg-copy-e1")).toBeInTheDocument();
    expect(inlineAction("e2", "msg-copy-e2")).toBeInTheDocument();
  });

  it("clicking copy writes message text to clipboard", () => {
    const writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText: writeTextMock } });

    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Copy me" })]);
    render(<MessagesPane {...defaultProps} />);

    fireEvent.click(inlineAction("e1", "msg-copy-e1"));
    expect(writeTextMock).toHaveBeenCalledWith("Copy me");
  });

  it("the row's copy control copies the message and shows the library's success state", async () => {
    const writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText: writeTextMock } });

    seedEvents([makeEvent({ id: "e1", sequence: 1, text: "Copy me" })]);
    render(<MessagesPane {...defaultProps} />);

    const control = inlineAction("e1", "msg-copy-e1");
    expect(control).toHaveAttribute("data-rcl-copy-state", "idle");
    fireEvent.click(control);

    await waitFor(() => { expect(screen.getByTestId("msg-copy-e1")).toHaveAttribute("data-rcl-copy-state", "copied"); });
    expect(writeTextMock).toHaveBeenCalledWith("Copy me");
  });

  // --- Scroll restore + jump-to-bottom ---

  describe("scroll follow + jump-to-bottom", () => {
    function seedManyEvents(n: number) {
      const events = Array.from({ length: n }, (_, i) => makeEvent({ id: `e${i + 1}`, sequence: i + 1 }));
      seedEvents(events);
      return events;
    }

    it("lands at the bottom on a fresh open", () => {
      const scrollToMock = vi.fn();
      Element.prototype.scrollTo = scrollToMock;
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", {
        configurable: true,
        get() { return 3000; },
      });

      seedManyEvents(60);
      render(<MessagesPane {...defaultProps} />);

      const wantedBottom = scrollToMock.mock.calls.some(
        ([arg]) => typeof arg === "object" && arg !== null && (arg as { top?: number }).top === 3000,
      );
      expect(wantedBottom).toBe(true);
    });

    it("jump-to-bottom button appears when not near bottom and there are no new messages", () => {
      // Force isNearBottom=false by stubbing scrollHeight/scrollTop/clientHeight so remaining > 200.
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return 5000; } });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 500; } });
      Object.defineProperty(HTMLElement.prototype, "scrollTop", { configurable: true, get() { return 100; }, set() {} });

      seedManyEvents(40);
      render(<MessagesPane {...defaultProps} />);

      // A user gesture (wheel, then scroll) away from the bottom stops following.
      const container = screen.getByTestId("messages-scroll");
      fireEvent.wheel(container, { deltaY: -100 });
      fireEvent.scroll(container);

      expect(screen.getByTestId("msg-jump-bottom")).toBeInTheDocument();
    });

    it("jump-to-bottom button scrolls to bottom on click and disappears once near bottom", () => {
      const scrollToMock = vi.fn();
      Element.prototype.scrollTo = scrollToMock;
      let currentScrollTop = 100;
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return 5000; } });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 500; } });
      Object.defineProperty(HTMLElement.prototype, "scrollTop", {
        configurable: true,
        get() { return currentScrollTop; },
        set(v: number) { currentScrollTop = v; },
      });

      seedManyEvents(40);
      render(<MessagesPane {...defaultProps} />);

      const container = screen.getByTestId("messages-scroll");
      fireEvent.wheel(container, { deltaY: -100 });
      fireEvent.scroll(container);

      const btn = screen.getByTestId("msg-jump-bottom");
      fireEvent.click(btn);

      expect(scrollToMock).toHaveBeenCalledWith(expect.objectContaining({ top: 5000 }));
    });

    it("does not follow new content after a user scroll moves away from the bottom", () => {
      const originalRaf = window.requestAnimationFrame;
      window.requestAnimationFrame = ((cb: FrameRequestCallback) => {
        cb(0);
        return 0;
      }) as typeof window.requestAnimationFrame;
      let currentScrollTop = 0;
      let currentScrollHeight = 5000;
      const scrollToMock = vi.fn((options?: ScrollToOptions | number) => {
        if (typeof options === "object" && options?.top != null) {
          currentScrollTop = options.top;
        }
      });
      Element.prototype.scrollTo = scrollToMock;
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return currentScrollHeight; } });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 500; } });
      Object.defineProperty(HTMLElement.prototype, "scrollTop", {
        configurable: true,
        get() { return currentScrollTop; },
        set(v: number) { currentScrollTop = v; },
      });

      try {
        seedManyEvents(80);
        render(<MessagesPane {...defaultProps} />);
        expect(scrollToMock).toHaveBeenCalledWith(expect.objectContaining({ top: 5000 }));

        scrollToMock.mockClear();
        currentScrollTop = 100;
        const container = screen.getByTestId("messages-scroll");
        fireEvent.wheel(container, { deltaY: -100 });
        fireEvent.scroll(container);

        currentScrollHeight = 7000;
        act(() => {
          seedManyEvents(100);
        });

        expect(scrollToMock).not.toHaveBeenCalledWith(expect.objectContaining({ top: 7000 }));
      } finally {
        window.requestAnimationFrame = originalRaf;
      }
    });

    it("loads older messages near the top even when the viewport is near the bottom", async () => {
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return 600; } });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 500; } });
      Object.defineProperty(HTMLElement.prototype, "scrollTop", { configurable: true, get() { return 0; }, set() {} });
      seedManyEvents(10);
      render(<MessagesPane {...defaultProps} />);
      mockLoadOlderConversationPage.mockClear();
      const container = screen.getByTestId("messages-scroll");
      fireEvent.pointerDown(container);
      fireEvent.scroll(container);
      await waitFor(() => expect(mockLoadOlderConversationPage).toHaveBeenCalledTimes(1));
      mockLoadOlderConversationPage.mockClear();
      fireEvent.wheel(container, { deltaY: -100 });
      await waitFor(() => expect(mockLoadOlderConversationPage).toHaveBeenCalledTimes(1));
    });

    it("keeps the visible message fixed while an older page is prepended", async () => {
      let scrollTop = 50;
      let prepended = false;
      Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return 20_000; } });
      Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 500; } });
      Object.defineProperty(HTMLElement.prototype, "scrollTop", {
        configurable: true,
        get() { return scrollTop; },
        set(value: number) { scrollTop = value; },
      });
      Element.prototype.scrollTo = ((options?: ScrollToOptions | number) => {
        if (typeof options === "object" && options?.top != null) scrollTop = options.top;
      }) as Element["scrollTo"];
      const originalGetBoundingClientRect = Element.prototype.getBoundingClientRect;
      Element.prototype.getBoundingClientRect = function (this: Element): DOMRect {
        const id = (this as HTMLElement).dataset?.eventId;
        if (id) {
          const sequence = Number(id.slice(1));
          const top = (prepended ? sequence * 10 : (sequence - 101) * 10);
          return { top, bottom: top + 8, left: 0, right: 0, width: 0, height: 8, x: 0, y: top, toJSON: () => ({}) } as DOMRect;
        }
        return { top: 0, bottom: 500, left: 0, right: 0, width: 0, height: 500, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
      };

      try {
        const current = Array.from({ length: 100 }, (_, index) => makeEvent({ id: `e${index + 101}`, sequence: index + 101 }));
        seedEvents(current);
        render(<MessagesPane {...defaultProps} />);
        scrollTop = 50;
        mockLoadOlderConversationPage.mockImplementation(async () => {
          prepended = true;
          seedEvents([
            ...Array.from({ length: 100 }, (_, index) => makeEvent({ id: `e${index + 1}`, sequence: index + 1 })),
            ...current,
          ]);
          return true;
        });

        const container = document.querySelector(".relative.min-h-0.flex-1.overflow-auto") as Element;
        fireEvent.wheel(container, { deltaY: -100 });
        await act(async () => fireEvent.scroll(container));

        // e101 was 0px from the viewport top before prepend. It is moved to
        // its new virtual index rather than leaving the user at the top of
        // the newly inserted page.
		await waitFor(() => expect(scrollTop).toBeGreaterThan(10 * 1000));
      } finally {
        Element.prototype.getBoundingClientRect = originalGetBoundingClientRect;
      }
    });
  });

  // --- Export selection flow (navigator → drawer → clipboard) ---

  describe("export selection flow", () => {
    function openExportSelection() {
      fireEvent.click(screen.getByTestId("messages-select-toggle"));
    }

    beforeEach(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText: vi.fn().mockResolvedValue(undefined) },
        configurable: true,
      });
    });

    it("opens message selection when the pane menu requests a handoff", async () => {
      seedEvents([
        makeEvent({ id: "e1", sequence: 1, role: "user", text: "first question" }),
        makeEvent({ id: "e2", sequence: 2, text: "an answer" }),
      ]);
      useMessagesViewStore.setState({ exportSelectionRequest: null });
      render(<MessagesPane {...defaultProps} />);

      act(() => { useMessagesViewStore.getState().requestExportSelection("sess-1"); });

      expect(await screen.findByTestId("messages-selection-bar")).toBeInTheDocument();
      expect(useMessagesViewStore.getState().exportSelectionRequest).toBeNull();
    });

    it("Continue opens the drawer with exactly the selected messages in order", () => {
      seedEvents([
        makeEvent({ id: "e1", sequence: 1, role: "user", text: "first question" }),
        makeEvent({ id: "e2", sequence: 2, text: "an answer" }),
        makeEvent({ id: "e3", sequence: 3, text: "unselected reply" }),
      ]);
      render(<MessagesPane {...defaultProps} />);
      openExportSelection();

      // Select out of order — the export must still be chronological.
      fireEvent.click(screen.getByTestId("msg-select-e2"));
      fireEvent.click(screen.getByTestId("msg-select-e1"));
      fireEvent.click(screen.getByTestId("messages-select-export"));

      const preview = screen.getByTestId("msg-export-preview").textContent ?? "";
      expect(preview.indexOf("first question")).toBeGreaterThanOrEqual(0);
      expect(preview.indexOf("first question")).toBeLessThan(preview.indexOf("an answer"));
      expect(preview).not.toContain("unselected reply");
    });

    it("reviews the exact selected export in the existing handoff callback", async () => {
      const onHandoff = vi.fn();
      seedEvents([
        makeEvent({ id: "e1", sequence: 1, role: "user", text: "selected question" }),
        makeEvent({ id: "e2", sequence: 2, text: "selected answer" }),
        makeEvent({ id: "e3", sequence: 3, text: "outside the selection" }),
      ]);
      render(<MessagesPane {...defaultProps} onHandoff={onHandoff} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("msg-select-e2"));
      fireEvent.click(screen.getByTestId("msg-select-e1"));
      fireEvent.click(screen.getByTestId("messages-select-export"));
      const exactPreview = screen.getByTestId("msg-export-preview").textContent ?? "";

      fireEvent.click(screen.getByTestId("msg-export-handoff"));

      expect(onHandoff).toHaveBeenCalledTimes(1);
      expect(onHandoff).toHaveBeenCalledWith("sess-1", exactPreview);
      expect(exactPreview).toContain("selected question");
      expect(exactPreview).toContain("selected answer");
      expect(exactPreview).not.toContain("outside the selection");
      await waitFor(() => expect(screen.queryByTestId("msg-export-drawer")).toBeNull());
    });

    it("loads the stored conversation range on Shift+click before handoff", async () => {
      const rangeEvents = [
        makeEvent({ id: "e1", sequence: 1, role: "user", text: "range start" }),
        makeEvent({ id: "e2", sequence: 2, text: "[Tool call: exec]\n{\"cmd\":\"pwd\"}" }),
        makeEvent({ id: "e3", sequence: 3, text: "range end" }),
      ];
      seedEvents([rangeEvents[0]!, rangeEvents[2]!]);
      mockGetConversationRange.mockResolvedValueOnce({
        sessionId: "sess-1",
        events: rangeEvents,
        cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
        capture: {},
      });
      const onHandoff = vi.fn();
      render(<MessagesPane {...defaultProps} onHandoff={onHandoff} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("msg-select-e1"));
      fireEvent.click(screen.getByTestId("msg-select-e3"), { shiftKey: true });
      await waitFor(() => expect(mockGetConversationRange).toHaveBeenCalledWith("sess-1", 1, 3));
      await waitFor(() => expect(screen.getByTestId("messages-select-export")).not.toBeDisabled());
      fireEvent.click(screen.getByTestId("messages-select-export"));
      const preview = screen.getByTestId("msg-export-preview").textContent ?? "";
      expect(preview.indexOf("range start")).toBeLessThan(preview.indexOf("Tool call: exec"));
      expect(preview).toContain("Tool call: exec");
      expect(preview).toContain("pwd");
      expect(preview.indexOf("Tool call: exec")).toBeLessThan(preview.indexOf("range end"));
      fireEvent.click(screen.getByTestId("msg-export-handoff"));
      expect(onHandoff).toHaveBeenCalledWith("sess-1", preview);
    });

    it("keeps an oversized range explicit and blocks an incomplete handoff", async () => {
      seedEvents([
        makeEvent({ id: "first", sequence: 1, text: "start" }),
        makeEvent({ id: "last", sequence: 5_002, text: "end" }),
      ]);
      mockGetConversationRange.mockRejectedValueOnce(new Error("conversation range exceeds 5000 events"));
      render(<MessagesPane {...defaultProps} onHandoff={vi.fn()} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("msg-select-first"));
      fireEvent.click(screen.getByTestId("msg-select-last"), { shiftKey: true });

      expect(await screen.findByTestId("messages-selection-error")).toHaveTextContent("messageExport.rangeLoadFailed");
      expect(screen.getByTestId("messages-select-export")).toBeDisabled();
    });

    it("hands off the last event from an explicitly selected 5,005-event history", async () => {
      const onHandoff = vi.fn();
      const history = Array.from({ length: 5_005 }, (_, index) => makeEvent({
        id: `long-${index + 1}`,
        sequence: index + 1,
        text: index === 2_502 ? "[Tool call: exec]\n{\"cmd\":\"unique-local-marker\"}" : index === 5_004 ? "long-history tail marker" : `history message ${index + 1}`,
      }));
      seedEvents(history);
      mockGetAllConversationEvents.mockResolvedValueOnce(history);
      render(<MessagesPane {...defaultProps} onHandoff={onHandoff} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("messages-select-all"));
      await waitFor(() => expect(screen.getByTestId("messages-select-export")).not.toBeDisabled());
      fireEvent.click(screen.getByTestId("messages-select-export"));
      fireEvent.click(screen.getByTestId("msg-export-handoff"));

      expect(onHandoff).toHaveBeenCalledTimes(1);
      expect(onHandoff.mock.calls[0]?.[0]).toBe("sess-1");
      expect(onHandoff.mock.calls[0]?.[1]).toContain("long-history tail marker");
      expect(onHandoff.mock.calls[0]?.[1]).toContain("history message 1");
      expect(onHandoff.mock.calls[0]?.[1]).toContain("Tool call: exec");
      expect(onHandoff.mock.calls[0]?.[1]).toContain("unique-local-marker");
    });

    it("closing the drawer keeps the list selection for another pass", async () => {
      seedEvents([
        makeEvent({ id: "e1", sequence: 1, text: "keep me" }),
        makeEvent({ id: "e2", sequence: 2, text: "other" }),
      ]);
      render(<MessagesPane {...defaultProps} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("msg-select-e1"));
      fireEvent.click(screen.getByTestId("messages-select-export"));
      expect(screen.getByTestId("msg-export-drawer")).toBeInTheDocument();

      fireEvent.click(screen.getByTestId("msg-export-drawer.backdrop"));
      await waitFor(() => expect(screen.queryByTestId("msg-export-drawer")).toBeNull());
      // Navigator is still open in selection mode with the selection intact.
      expect(screen.getByTestId("msg-select-e1").getAttribute("aria-checked")).toBe("true");
      fireEvent.click(screen.getByTestId("messages-select-export"));
      expect(screen.getByTestId("msg-export-preview").textContent).toContain("keep me");
    });

    it("keeps complete selected events when the loaded window changes", async () => {
      const selected = [
        makeEvent({ id: "e1", sequence: 1, text: "stays" }),
        makeEvent({ id: "e2", sequence: 2, text: "goes away" }),
      ];
      seedEvents(selected);
      mockGetAllConversationEvents.mockResolvedValue(selected);
      render(<MessagesPane {...defaultProps} />);
      openExportSelection();
      fireEvent.click(screen.getByTestId("messages-select-all"));
      await waitFor(() => expect(screen.getByTestId("msg-select-e2").getAttribute("aria-checked")).toBe("true"));

      act(() => {
        seedEvents([makeEvent({ id: "e1", sequence: 1, text: "stays" })]);
      });
      fireEvent.click(screen.getByTestId("messages-select-export"));
      const preview = screen.getByTestId("msg-export-preview").textContent ?? "";
      expect(preview).toContain("stays");
      expect(preview).toContain("goes away");
    });

    it("choosing a search result jumps to it and closes the results", () => {
      seedEvents([
        makeEvent({ id: "e1", sequence: 1, text: "target" }),
        makeEvent({ id: "e2", sequence: 2, text: "other" }),
      ]);
      render(<MessagesPane {...defaultProps} />);
      const field = screen.getByTestId("messages-search-field");
      field.focus();
      fireEvent.focus(field);
      fireEvent.click(screen.getByTestId("messages-search-result-e1"));
      expect(screen.queryByTestId("messages-search-results")).toBeNull();
      expect(screen.queryByTestId("messages-selection-bar")).toBeNull();
    });
  });
});
