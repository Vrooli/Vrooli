import { Code, ConnectError } from "@connectrpc/connect";
import { i18n } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders as render } from "../test-utils";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import ArchiveDrawer from "../components/ArchiveDrawer";

function chooseMoreAction(name: string) {
  fireEvent.click(screen.getByTestId("archive-more"));
  fireEvent.click(screen.getByRole("menuitem", { name }));
}

const mocks = vi.hoisted(() => ({
  listArchivedSessions: vi.fn(),
  searchArchivedConversations: vi.fn(),
  searchSemanticConversations: vi.fn(),
  searchNodeArchive: vi.fn(),
  getConversationRange: vi.fn(),
  deleteSession: vi.fn(),
  reopenSession: vi.fn(),
  recoverSession: vi.fn(),
  dismissRecoverableSession: vi.fn(),
  getContinuityHealth: vi.fn(),
  searchLocalContinuity: vi.fn(),
  getContinuityReceipt: vi.fn(),
}));

vi.mock("../api/sessions", () => ({
  listArchivedSessions: mocks.listArchivedSessions,
  deleteSession: mocks.deleteSession,
  reopenSession: mocks.reopenSession,
  recoverSession: mocks.recoverSession,
  dismissRecoverableSession: mocks.dismissRecoverableSession,
}));

vi.mock("../api/conversation", () => ({
  searchArchivedConversations: mocks.searchArchivedConversations,
  searchSemanticConversations: mocks.searchSemanticConversations,
  searchNodeArchive: mocks.searchNodeArchive,
  getConversationRange: mocks.getConversationRange,
}));

vi.mock("../api/continuity", () => ({
  getContinuityHealth: mocks.getContinuityHealth,
  searchLocalContinuity: mocks.searchLocalContinuity,
  getContinuityReceipt: mocks.getContinuityReceipt,
}));

vi.mock("../components/MessagesPane", () => ({
  default: (props: { sessionId: string; readOnly?: boolean; focusEventId?: string; focusSequence?: number; onSendToComposer?: (text: string) => void }) => (
    <div
      data-testid="archive-reader-props"
      data-session={props.sessionId}
      data-read-only={String(props.readOnly)}
      data-focus-event={props.focusEventId}
      data-focus-sequence={props.focusSequence}
    >
      <button type="button" data-testid="reader-send" onClick={() => props.onSendToComposer?.("selected archived message")}>send</button>
    </div>
  ),
}));

vi.mock("../components/MessageExportDrawer", () => ({ default: ({ open, onClose }: { open: boolean; onClose: () => void }) => open ? <button onClick={onClose}>Close export</button> : null }));

describe("ArchiveDrawer", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getContinuityHealth.mockResolvedValue({ orphanConversations: 0, orphanCheckpoints: 0, orphanWorkspacePanes: 0, uncatalogedConversations: 0 });
    mocks.listArchivedSessions.mockResolvedValue({
      total: 1,
      sessions: [{
        id: "archive-1",
        archived_at: "2026-08-17T12:00:00Z",
        created_at: "2026-08-16T12:00:00Z",
        agent_type: "claude",
        cwd: "/workspace/project",
        pane_name: "receipt signing",
        message_count: 12,
        restore_state: "read_only",
        restore_state_reason: "agent history no longer on disk",
      }],
    });
    mocks.searchArchivedConversations.mockResolvedValue({
      matches: [{ eventId: "event-42", sessionId: "archive-1", sequence: 42, role: "user", createdAt: "2026-08-17T12:10:00Z", excerpt: "receipt signing key" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    mocks.searchSemanticConversations.mockResolvedValue({
      local: { matches: [], truncated: false, totalMatches: 0, distinctSessions: 0 },
      semanticAvailable: true, semanticError: "", semanticTookMs: 7,
      semanticHits: [{ stableHitId: "semantic-1", eventId: "am-event-1", role: "assistant", occurredAt: "2026-08-17T12:10:00Z", snippet: "semantic-only phrase", harness: "codex", sourceSessionId: "am-session-1", weak: false }],
      coverage: { semanticRatio: 0.94 }, degradations: [],
    });
    mocks.searchNodeArchive.mockResolvedValue({
      nodeId: "node-lab", available: true, degradation: "",
      search: { matches: [{ eventId: "node-event-1", sessionId: "node-session-1", sequence: 8, role: "user", createdAt: "2026-08-17T12:10:00Z", occurredAt: "2026-08-10T08:30:00Z", excerpt: "node-only phrase" }], truncated: false, totalMatches: 1, distinctSessions: 1 },
    });
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "event-42", sessionId: "archive-1", sequence: 42, role: "user", createdAt: "2026-08-17T12:10:00Z", excerpt: "receipt signing key", lifecycleState: "archived" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    mocks.getContinuityReceipt.mockResolvedValue({
      operationId: "archive:archive-1", sessionId: "archive-1", command: "archive",
      fromState: "live", toState: "archived", status: "succeeded", errorCode: "",
      createdAt: "2026-08-17T12:00:00Z",
    });
  });

  it.each([true, false])("opens the existing pane without launching another agent (interrupted=%s)", async (interrupted) => {
    const row = {
      id: "old", pane_name: "Release notes", agent_type: "claude", message_count: 6,
      archived_at: "2026-08-17T12:00:00Z", created_at: "2026-08-16T12:00:00Z",
      awaiting_recovery: interrupted, restore_state: "read_only", recoverable: false,
    };
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [{ ...row, live_session_id: "live" }] });
    const onActivateSession = vi.fn();
    const onClose = vi.fn();
    const props = { open: true, initialSessionId: "old", activeSessionId: null, onClose, onActivateSession, onSendToComposer: vi.fn(), onReopened: vi.fn() };
    const { rerender } = render(<ArchiveDrawer {...props} livePanes={[{ sessionId: "live" }]} />);
    const action = await screen.findByTestId("archive-go-to-live");
    expect(action).toHaveAccessibleName(strings.archiveDrawer.goToLivePane);
    fireEvent.click(action);
    expect(onActivateSession).toHaveBeenCalledWith("live");
    expect(onClose).toHaveBeenCalledOnce();
    expect(mocks.recoverSession).not.toHaveBeenCalled();
    expect(mocks.reopenSession).not.toHaveBeenCalled();
    rerender(<ArchiveDrawer {...props} livePanes={[]} />);
    expect(screen.queryByTestId("archive-go-to-live")).toBeNull();
    if (interrupted) expect(screen.getByTestId("archive-reattach")).toBeDisabled();
    else {
      expect(screen.queryByTestId("archive-reopen")).toBeNull();
      expect(screen.getByTestId("archive-search-counts")).toHaveTextContent(strings.archiveDrawer.state_read_only);
    }
  });

  it("refreshes ownership after pane changes without losing the reader, filter or tab", async () => {
    const row = { id: "old", pane_name: "Release notes", agent_type: "claude", message_count: 6,
      archived_at: "2026-08-17T12:00:00Z", created_at: "2026-08-16T12:00:00Z", restore_state: "reopenable" };
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions: [row] })
      .mockResolvedValueOnce({ sessions: [{ ...row, restore_state: "read_only", live_session_id: "new" }] })
      .mockResolvedValue({ sessions: [row] });
    const props = { open: true, initialSessionId: "old", activeSessionId: null, onClose: vi.fn(), onActivateSession: vi.fn(), onSendToComposer: vi.fn(), onReopened: vi.fn() };
    const drawer = (...ids: string[]) => <ArchiveDrawer {...props} livePanes={ids.map(sessionId => ({ sessionId }))} />;
    const { rerender } = render(drawer("a", "b"));
    expect(await screen.findByTestId("archive-reopen")).toBeEnabled();
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "release" } });
    rerender(drawer("b", "a"));
    expect(screen.getByTestId("archive-reopen")).toBeEnabled();
    rerender(drawer("new", "a"));
    expect(screen.getByTestId("archive-reopen")).toBeDisabled();
    rerender(drawer("new"));
    act(() => { window.dispatchEvent(new CustomEvent("web-console:archive-changed")); });
    expect(await screen.findByTestId("archive-go-to-live")).toBeEnabled();
    expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(2);
    rerender(drawer());
    await waitFor(() => expect(screen.getByTestId("archive-reopen")).toBeEnabled());
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "old");
    expect(screen.getByTestId("archive-search-input")).toHaveValue("release");
    expect(mocks.getContinuityHealth).toHaveBeenCalledTimes(1);
  });

  it("keeps stale transcript actions blocked until inventory retry succeeds", async () => {
    const row = { id: "old", pane_name: "Release notes", agent_type: "claude", message_count: 6,
      archived_at: "2026-08-17T12:00:00Z", created_at: "2026-08-16T12:00:00Z", restore_state: "reopenable" };
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions: [row] }).mockRejectedValueOnce(new Error("offline")).mockResolvedValue({ sessions: [row] });
    render(<ArchiveDrawer open initialSessionId="old" activeSessionId={null} onClose={vi.fn()} onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    expect(await screen.findByTestId("archive-reopen")).toBeEnabled();
    act(() => { window.dispatchEvent(new CustomEvent("web-console:archive-changed")); });
    const retry = await screen.findByTestId("error-retry-button");
    expect(screen.getByTestId("archive-reopen")).toBeDisabled();
    const item = screen.getByTestId("archive-session-old");
    expect(item).toHaveTextContent("Claude");
    expect(item).toHaveTextContent(strings.archiveDrawer.resumeUnavailable);
    expect(item).not.toHaveTextContent(strings.archiveDrawer.state_reopenable);
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "old");
    fireEvent.click(retry);
    await waitFor(() => expect(screen.getByTestId("archive-reopen")).toBeEnabled());
    expect(screen.getByTestId("archive-session-old")).toHaveTextContent(strings.archiveDrawer.state_reopenable);
  });

  it("surfaces integrity drift without hiding the archive", async () => {
    mocks.getContinuityHealth.mockResolvedValue({ orphanConversations: 2, orphanCheckpoints: 1, orphanWorkspacePanes: 0, uncatalogedConversations: 0 });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    expect(await screen.findByTestId("archive-continuity-warning")).toHaveTextContent("archiveDrawer.continuityWarning");
    expect(screen.getByTestId("archive-session-archive-1")).toBeInTheDocument();
  });

  it("surfaces catalog-only continuity drift", async () => {
    mocks.getContinuityHealth.mockResolvedValue({ orphanConversations: 0, orphanCheckpoints: 0, orphanWorkspacePanes: 0, uncatalogedConversations: 2 });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    expect(await screen.findByTestId("archive-continuity-warning")).toHaveTextContent("archiveDrawer.continuityWarning");
  });

  it("offers management for a missing executable without inspecting the translated reason", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ sessions: [{ id: "missing", agent_type: "codex", message_count: 2,
      archived_at: "2026-08-17T12:00:00Z", pane_name: "Release notes", restore_state: "read_only",
      agent_missing: true, restore_state_reason: "未インストール" }] });
    const manage = vi.fn();
    render(<ArchiveDrawer open initialSessionId="missing" activeSessionId={null} onClose={vi.fn()}
      onManageAgent={manage} onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    const button = await screen.findByTestId("archive-manage-agent");
    fireEvent.click(button);
    expect(manage).toHaveBeenCalledWith("codex", expect.objectContaining({ current: button }), expect.any(Function));
  });

  it("rechecks a repaired agent without closing the interrupted conversation or resuming automatically", async () => {
    const row = { id: "blocked", agent_type: "opencode", message_count: 2, awaiting_recovery: true,
      archived_at: "2026-08-17T12:00:00Z", pane_name: "Release notes" };
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions: [{ ...row, restore_state: "read_only",
      restore_state_reason: "Install OpenCode 1 to resume this conversation." }] })
      .mockResolvedValue({ sessions: [{ ...row, restore_state: "reopenable" }] });
    const onReopened = vi.fn();
    render(<ArchiveDrawer open initialSessionId="blocked" activeSessionId={null} onClose={vi.fn()}
      onSendToComposer={vi.fn()} onReopened={onReopened} />);
    expect(await screen.findByTestId("archive-reattach")).toBeDisabled();
    fireEvent.click(screen.getByTestId("archive-check-recovery"));
    await waitFor(() => expect(screen.getByTestId("archive-reattach")).toBeEnabled());
    expect(screen.queryByTestId("archive-check-recovery")).toBeNull();
    expect(onReopened).not.toHaveBeenCalled();
  });

  it("shows archive search results when entered from the recovery-only drawer", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [{
      id: "recovery-fixture", archived_at: "2026-08-17T12:00:00Z", agent_type: "codex",
      pane_name: "Recovery fixture", restore_state_reason: "synthetic navigation fixture", message_count: 2, restore_state: "read_only", awaiting_recovery: true,
    }] });

    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "antigravity-event", sessionId: "wc-archive-antigravity-fixture-01", sequence: 2, role: "assistant", createdAt: "2026-11-23T15:01:00Z", occurredAt: "2026-11-23T14:58:00Z", excerpt: "synthetic native archive marker", lifecycleState: "archived" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    render(<ArchiveDrawer open preferOrphans onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    await screen.findByTestId("archive-orphan-results");
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "synthetic native archive marker" } });

    expect(await screen.findByTestId("archive-hit-antigravity-event")).toBeInTheDocument();
  });

  it("searches messages, opens the selected transcript read-only, and stages into only the active composer", async () => {
    const onSendToComposer = vi.fn();
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={onSendToComposer} onReopened={vi.fn()} />);

    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    const input = await screen.findByTestId("archive-search-input");
    fireEvent.change(input, { target: { value: "receipt signing" } });

    await waitFor(() => expect(mocks.searchLocalContinuity).toHaveBeenCalled());
    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "archive-1");
    expect(reader).toHaveAttribute("data-read-only", "true");
    expect(reader).toHaveAttribute("data-focus-event", "event-42");
    expect(reader).toHaveAttribute("data-focus-sequence", "42");

    fireEvent.click(screen.getByTestId("reader-send"));
    expect(onSendToComposer).toHaveBeenCalledWith("selected archived message");
  });

  it("offers an explicit all-lifecycle-state search and keeps live results non-destructive", async () => {
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "live-event", sessionId: "live-session", sequence: 1, role: "user", createdAt: "2026-08-17T12:10:00Z", excerpt: "live continuity", lifecycleState: "live" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.click(screen.getByTestId("archive-filters"));
    fireEvent.click(await screen.findByTestId("archive-my-messages"));
    fireEvent.click(screen.getByTestId("archive-all-states"));
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "live continuity" } });

    await waitFor(() => expect(mocks.searchLocalContinuity).toHaveBeenCalledWith("live continuity", expect.objectContaining({ role: "user", state: "any" })));
    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "live-session");
    expect(screen.queryByRole("button", { name: "archiveDrawer.delete" })).toBeNull();
  });

  it("shows catalog-only orphan matches in the normal archive search", async () => {
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "orphan-event", sessionId: "orphan-pane", sequence: 88, role: "assistant", createdAt: "2026-08-17T12:10:00Z", excerpt: "recovered plan-manager discussion", lifecycleState: "archived" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "plan-manager" } });

    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "orphan-pane");
    expect(reader).toHaveAttribute("data-read-only", "true");
  });

  it("opens native archive results with truthful source metadata and no invented receipt", async () => {
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "cursor-event", sessionId: "wc-archive-cursor-workspace-123", sequence: 9, role: "assistant", createdAt: "2026-08-17T12:10:00Z", excerpt: "cursor native conversation", lifecycleState: "archived" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "cursor native" } });

    fireEvent.click(await screen.findByTestId("archive-hit-cursor-event"));
    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "wc-archive-cursor-workspace-123");
    expect(reader).toHaveAttribute("data-read-only", "true");
    expect(screen.getByTestId("native-archive-heading")).toHaveTextContent("Cursor · Native archive");
    expect(screen.getAllByText((text) => text.startsWith(`${strings.archiveDrawer.indexedKind} ·`)).length).toBeGreaterThan(0);
    expect(screen.queryByText((text) => text.startsWith(`${strings.archiveDrawer.messageKind} ·`))).toBeNull();
    expect(screen.queryByText(/messageCount/)).toBeNull();
    expect(screen.queryByRole("button", { name: "archiveDrawer.receipt" })).toBeNull();
    expect(mocks.getContinuityReceipt).not.toHaveBeenCalled();
  });

  it("filters native messages independently of launchable sessions", async () => {
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "imported", sessionId: "wc-archive-antigravity-12345678", sequence: 1, role: "assistant", createdAt: "2026-08-17T12:10:00Z", excerpt: "imported notes", lifecycleState: "archived" }],
      totalMatches: 1, distinctSessions: 1, truncated: false,
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.click(screen.getByTestId("archive-filters"));
    const filter = screen.getByTestId("archive-agent-filter");
    for (const label of ["Gemini CLI", "Qwen Code", "Cursor", "Antigravity"]) {
      expect(screen.getByRole("option", { name: label })).toBeInTheDocument();
    }
    fireEvent.change(filter, { target: { value: "antigravity" } });
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "imported" } });
    const hit = await screen.findByTestId("archive-hit-imported");
    expect(mocks.searchLocalContinuity).toHaveBeenCalledWith("imported", expect.objectContaining({ agentType: "antigravity" }));
    expect(hit).toHaveTextContent("12345678 · Antigravity");
    fireEvent.click(hit);
    expect(await screen.findByTestId("native-archive-heading")).toHaveTextContent("Antigravity · Native archive");
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-read-only", "true");
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "sessions" } });
    expect(screen.getByTestId("archive-agent-filter")).toHaveValue("all");
  });

  it("labels Qwen Code native archive results", async () => {
    mocks.searchLocalContinuity.mockResolvedValue({
      matches: [{ eventId: "qwen-event", sessionId: "wc-archive-qwen-code-session-123", sequence: 2, role: "assistant", createdAt: "2026-08-17T12:10:00Z", occurredAt: "2026-08-16T09:00:00Z", excerpt: "qwen native conversation", lifecycleState: "archived" }],
      truncated: false,
      totalMatches: 1,
      distinctSessions: 1,
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "qwen native" } });
    fireEvent.click(await screen.findByTestId("archive-hit-qwen-event"));

    expect(await screen.findByTestId("native-archive-heading")).toHaveTextContent("Qwen Code · Native archive");
    expect(screen.getAllByText((text) => text.startsWith(`${strings.archiveDrawer.messageKind} ·`)).length).toBeGreaterThan(0);
  });

  it("runs optional semantic search, keeps local results, and previews Agent Manager provenance", async () => {
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "semantic-only" } });
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "semantic" } });

    const hit = await screen.findByTestId("archive-remote-hit-semantic-semantic-1");
    expect(mocks.searchSemanticConversations).toHaveBeenCalledWith("semantic-only", { agentType: undefined, role: undefined, signal: expect.any(AbortSignal) }, 100);
    expect(await screen.findByTestId("archive-search-notice")).toHaveTextContent("archiveDrawer.semanticCoverage");
    const result = hit.closest<HTMLElement>("[data-rcl-collection-key]")!;
    act(() => result.focus());
    fireEvent.keyDown(result, { key: "Enter" });
    expect(await screen.findByTestId("archive-remote-preview")).toHaveTextContent("am-session-1");
    expect(screen.getByRole("article", { name: "archiveDrawer.readerHeading" })).toHaveAttribute("tabindex", "0");
    expect(result).toHaveAttribute("aria-current", "true");
    expect(screen.getByTestId("archive-remote-preview")).toHaveTextContent("semantic-only phrase");
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
  });

  it("keeps the semantic reader on a visible message when filtering to my messages", async () => {
    const common = { sequence: 1, createdAt: "2026-08-17T12:10:00Z", excerpt: "release notes" };
    mocks.searchSemanticConversations.mockResolvedValue({
      local: { matches: [
        { ...common, eventId: "hidden", role: "assistant", sessionId: "assistant-session" },
        { ...common, eventId: "shown", role: "user", sessionId: "user-session" },
      ], totalMatches: 2, distinctSessions: 2, truncated: false },
      semanticAvailable: false, semanticHits: [],
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "semantic" } });
    fireEvent.click(screen.getByTestId("archive-filters"));
    fireEvent.click(screen.getByTestId("archive-my-messages"));
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "release notes" } });
    await screen.findByTestId("archive-hit-shown");
    expect(screen.queryByTestId("archive-hit-hidden")).toBeNull();
    expect(await screen.findByTestId("archive-reader-props")).toHaveAttribute("data-session", "user-session");
  });

  it("requires an explicit node ID and previews only results from that selected node", async () => {
    await i18n.changeLanguage("en");
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "node" } });
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "node-only" } });
    expect(await screen.findByTestId("archive-search-notice")).toHaveTextContent(i18n.t(strings.archiveDrawer.nodeIdRequired));
    expect(mocks.searchNodeArchive).not.toHaveBeenCalled();
    expect(screen.queryByTestId("archive-hit-event-42")).toBeNull();
    expect(screen.getByTestId("archive-time-filter")).toBeDisabled();

    fireEvent.change(screen.getByTestId("archive-node-id"), { target: { value: "node-lab" } });
    const hit = await screen.findByTestId("archive-remote-hit-node-node-event-1");
    expect(screen.getByTestId("archive-search-counts")).toHaveTextContent("Messages 1 · Sessions 1");
    expect(mocks.searchNodeArchive).toHaveBeenCalledWith("node-lab", "node-only", { agentType: undefined, role: undefined, signal: expect.any(AbortSignal) }, 100);
    expect(hit).toHaveTextContent(`${i18n.t(strings.archiveDrawer.messageKind)} ·`);
    fireEvent.click(hit);
    expect(await screen.findByTestId("archive-remote-preview")).toHaveAttribute("data-node-id", "node-lab");
    expect(screen.getByTestId("archive-remote-preview")).toHaveTextContent("node-only phrase");
    fireEvent.change(screen.getByTestId("archive-node-id"), { target: { value: "" } });
    expect(screen.queryByTestId("archive-remote-preview")).toBeNull();
    expect(screen.queryByTestId("archive-remote-hit-node-node-event-1")).toBeNull();
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
  });

  it("cancels superseded searches and ignores a late reply after clearing", async () => {
    let reply!: (result: unknown) => void;
    mocks.searchLocalContinuity.mockImplementationOnce(() => new Promise(resolve => { reply = resolve; }));
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    const input = screen.getByTestId("archive-search-input");
    fireEvent.change(input, { target: { value: "first" } });
    await waitFor(() => expect(mocks.searchLocalContinuity).toHaveBeenCalled());
    const signal = mocks.searchLocalContinuity.mock.calls[0]?.[1]?.signal;
    fireEvent.change(input, { target: { value: "second" } });
    expect(signal?.aborted).toBe(true);
    fireEvent.change(input, { target: { value: "" } });
    await act(async () => reply({ matches: [{ eventId: "late", sessionId: "archive-1" }], totalMatches: 1, distinctSessions: 1 }));
    expect(screen.queryByTestId("archive-hit-late")).toBeNull();
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
  });

  it("lists all archived sessions before a search and opens one read-only", async () => {
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    const row = await screen.findByTestId("archive-session-archive-1");
    expect(row).toHaveTextContent("receipt signing");
    expect(mocks.searchArchivedConversations).not.toHaveBeenCalled();

    fireEvent.click(row);
    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "archive-1");
    expect(reader).toHaveAttribute("data-read-only", "true");
  });

  it("shows the terminal record without conversation actions and honors newer message matches", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [{
      id: "archive-1", pane_name: "Build shell", agent_type: "none", message_count: 0,
      restore_state: "nothing_to_restore", cwd: "/workspace/project", archived_at: "2026-08-17T12:00:00Z",
    }] });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId={null} onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByTestId("archive-session-archive-1"));
    expect(await screen.findByText("archiveDrawer.terminalHistory")).toBeVisible();
    expect(screen.getByText("/workspace/project")).toBeVisible();
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
    expect(screen.queryByTestId("archive-reopen")).toBeNull();
    fireEvent.click(screen.getByTestId("archive-more"));
    expect(screen.queryByRole("menuitem", { name: "archiveDrawer.export" })).toBeNull();
    expect(screen.getByRole("menuitem", { name: "archiveDrawer.receipt" })).toBeVisible();
    fireEvent.click(screen.getByRole("menuitem", { name: "archiveDrawer.delete" }));
    fireEvent.click(screen.getByTestId("archive-delete-cancel"));
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "receipt signing" } });
    expect(await screen.findByTestId("archive-reader-props")).toHaveAttribute("data-focus-event", "event-42");
  });

  it("keeps the selected transcript when regrouping by date and inspecting details", async () => {
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByTestId("archive-session-archive-1"));
    fireEvent.click(screen.getByTestId("archive-filters"));
    fireEvent.change(screen.getByTestId("archive-grouping"), { target: { value: "date" } });
    expect(screen.getByTestId("archive-grouping")).toHaveValue("date");
    chooseMoreAction("archiveDrawer.details");
    expect(screen.getByText(/archiveDrawer.archivedAt.*workspace\/project/)).toBeVisible();
    chooseMoreAction("archiveDrawer.hideDetails");
    expect(screen.queryByText(/archiveDrawer.archivedAt.*workspace\/project/)).toBeNull();
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "archive-1");
  });

  it("exports and permanently deletes the selected archive behind confirmation", async () => {
    mocks.getConversationRange.mockResolvedValue({ events: [{ id: "event-1" }] });
    mocks.deleteSession.mockResolvedValue(undefined);
    const onClose = vi.fn();
    render(<ArchiveDrawer open onClose={onClose} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    fireEvent.click(await screen.findByTestId("archive-session-archive-1"));
    await screen.findByTestId("archive-reader-props");
    chooseMoreAction("archiveDrawer.export");
    await waitFor(() => expect(mocks.getConversationRange).toHaveBeenCalledWith("archive-1", 1, 12));
    fireEvent.click(await screen.findByText("Close export"));
    expect(screen.queryByText("Close export")).toBeNull();
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "archive-1");

    chooseMoreAction("archiveDrawer.delete");
    expect(screen.getByTestId("archive-delete-dialog")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("archive-delete-cancel"));
    await waitFor(() => expect(screen.queryByTestId("archive-delete-dialog")).toBeNull());
    chooseMoreAction("archiveDrawer.delete");
    fireEvent.click(screen.getByTestId("archive-delete-confirm"));
    await waitFor(() => expect(mocks.deleteSession).toHaveBeenCalledWith("archive-1"));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("keeps the reader actions in one header and secondary actions in a menu", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const onClose = vi.fn();
    render(<ArchiveDrawer open onClose={onClose} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByTestId("archive-session-archive-1"));
    fireEvent.click(screen.getByTestId("archive-more"));
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["archiveDrawer.details", "archiveDrawer.export", "archiveDrawer.receipt", "archiveDrawer.delete"]);
    expect(warn.mock.calls.filter(([message]) => String(message).includes("OverlayActionBar"))).toEqual([]);
    warn.mockRestore();
  });

  it("keeps the German phone showcase concise, one-row, and warning-free", async () => {
    window.history.replaceState({}, "", "/?rcl-contract-showcase=1");
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const onClose = vi.fn();
    try {
      render(<ArchiveDrawer open onClose={onClose} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
      fireEvent.click(await screen.findByTestId("archive-session-archive-1"));

      const header = screen.getByTestId("archive-reopen").closest("header");
      expect(header).toContainElement(screen.getByTestId("archive-more"));
      expect(document.querySelector("[data-rcl-overlay-action-bar]")).toBeNull();
      expect(screen.getByTestId("archive-more")).toBeInTheDocument();
      expect(screen.getByTestId("archive-reopen")).toHaveAccessibleName("Sitzung wiederherstellen");
      expect(warn.mock.calls.filter(([message]) => String(message).includes("OverlayActionBar"))).toEqual([]);

      fireEvent.click(screen.getByTestId("archive-more"));
      expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual([
        "archiveDrawer.details",
        "Verlauf sicher exportieren",
        "Beleg anzeigen",
        "Sitzung dauerhaft löschen",
      ]);
      fireEvent.click(screen.getByTestId("archive-drawer.close"));
      expect(onClose).toHaveBeenCalledTimes(1);
    } finally {
      warn.mockRestore();
      window.history.replaceState({}, "", "/");
    }
  });

  it("inspects the durable archive receipt without leaving the drawer", async () => {
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByTestId("archive-session-archive-1"));
    chooseMoreAction("archiveDrawer.receipt");
    expect(await screen.findByTestId("archive-receipt")).toHaveTextContent("succeeded");
    expect(mocks.getContinuityReceipt).toHaveBeenCalledWith("archive:archive-1");
  });

  it("discards a late receipt when another session is selected", async () => {
    const sessions = ["a", "b"].map(id => ({ id, pane_name: id, message_count: 1, archived_at: "", created_at: "", agent_type: "codex", restore_state: "read_only" }));
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    let finish!: () => void;
    mocks.getContinuityReceipt.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ status: "succeeded", command: "archive" }); }));
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByTestId("archive-session-a"));
    chooseMoreAction("archiveDrawer.receipt");
    fireEvent.click(screen.getByTestId("archive-session-b"));
    await act(async () => { finish(); });
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "b");
    expect(screen.queryByTestId("archive-receipt")).toBeNull();
  });

  it("honors an archive selected from the sidebar", async () => {
    render(<ArchiveDrawer open initialSessionId="archive-1" onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "archive-1");
  });

  it("opens successive sidebar destinations in the retained drawer, including a specific interruption", async () => {
    const sessions = ["one", "two", "crash", "other"].map((id, index) => ({
      id, pane_name: id, archived_at: "2026-08-17T12:00:00Z", created_at: "", agent_type: "claude",
      message_count: 2, restore_state: "reopenable", awaiting_recovery: index >= 2,
    }));
    mocks.listArchivedSessions.mockResolvedValue({ total: sessions.length, sessions });
    const drawer = (id: string | null) => <ArchiveDrawer open={!!id} initialSessionId={id}
      activeSessionId="live" onClose={vi.fn()} onSendToComposer={vi.fn()} onReopened={vi.fn()} />;
    const view = render(drawer(null));
    for (const id of ["one", "two", "other", "one"]) {
      view.rerender(drawer(id));
      await waitFor(() => expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", id));
      expect(screen.getByTestId("archive-search-mode")).toHaveValue(id === "other" ? "interrupted" : "sessions");
      view.rerender(drawer(null));
    }
  });

  it("keeps a sidebar selection when crash-recovery sessions also exist", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: [
      {
        id: "archive-1", archived_at: "2026-08-17T12:00:00Z", created_at: "2026-08-16T12:00:00Z",
        agent_type: "claude", pane_name: "receipt signing", message_count: 12, restore_state: "read_only",
      },
      {
        id: "crash-1", archived_at: "2026-08-17T13:00:00Z", created_at: "", agent_type: "codex",
        pane_name: "Crash", message_count: 2, restore_state: "reopenable", awaiting_recovery: true,
      },
    ] });

    render(<ArchiveDrawer open initialSessionId="archive-1" onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    const reader = await screen.findByTestId("archive-reader-props");
    expect(reader).toHaveAttribute("data-session", "archive-1");
    expect(screen.getByTestId("archive-search-mode")).toHaveValue("sessions");
  });

  it("keeps optional Semantic search selectable and non-reopenable restoration disabled with explanations", async () => {
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "receipt" } });

    await screen.findByTestId("archive-reader-props");
    expect(screen.getByRole("option", { name: strings.archiveDrawer.semanticSearch })).toBeEnabled();
    const reopen = screen.getByRole("button", { name: "archiveDrawer.reopen" });
    expect(reopen).toBeDisabled();
    // The action bar titles a button with its own label, so the reason is shown as text beside the state.
    expect(screen.getByText(/agent history no longer on disk/)).toBeInTheDocument();
  });

  it("shows why a policy archived a session on its row and beside Reopen", async () => {
    const note = "Archived by the idle policy (6h0m0s): no agent work since 2026-11-20 08:43 UTC (21h0m0s idle); goal paused on thread 01a1f2dd; no turn or sub-agent running.";
    mocks.listArchivedSessions.mockResolvedValue({
      total: 1,
      sessions: [{
        id: "archive-1", archived_at: "2026-11-21T05:47:44Z", created_at: "2026-11-19T08:13:00Z",
        agent_type: "codex", pane_name: "research lead", message_count: 3, restore_state: "reopenable", archive_note: note,
      }],
    });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    expect(await screen.findByTestId("archive-note-archive-1")).toHaveTextContent(note);
    fireEvent.click(screen.getByTestId("archive-session-archive-1"));
    expect(await screen.findByTestId("archive-note")).toHaveTextContent(note);
    expect(screen.getByTestId("archive-reopen")).toBeEnabled();
  });

  it("keeps a later reader open when the previous visit's launch finishes", async () => {
    const sessions = ["first", "second"].map(id => ({
      id, pane_name: id, agent_type: "codex", message_count: 2,
      archived_at: "2026-08-17T12:00:00Z", created_at: "", restore_state: "reopenable",
    }));
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    let finish!: () => void;
    const result = { old_session_id: "first", new_session_id: "replacement" };
    mocks.reopenSession.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve(result); }));
    const onReopened = vi.fn();
    const onClose = vi.fn();
    const drawer = (open: boolean, id: string) => <ArchiveDrawer open={open} initialSessionId={id}
      onClose={onClose} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={onReopened} />;
    const view = render(drawer(true, "first"));
    fireEvent.click(await screen.findByTestId("archive-reopen"));
    view.rerender(drawer(false, "first"));
    view.rerender(drawer(true, "second"));
    await waitFor(() => expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "second"));
    expect(screen.getByTestId("archive-reopen")).toBeDisabled();
    await act(async () => { finish(); });
    expect(onReopened).toHaveBeenCalledWith(result);
    expect(onClose).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByTestId("archive-reopen")).toBeEnabled());
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "second");
  });

  it("retries Reopen with one stable idempotency key and reports the replacement", async () => {
    mocks.listArchivedSessions.mockResolvedValue({
      total: 1,
      sessions: [{
        id: "archive-1", archived_at: "2026-08-17T12:00:00Z", created_at: "2026-08-16T12:00:00Z",
        agent_type: "codex", pane_name: "reopen me", message_count: 3, restore_state: "reopenable",
      }],
    });
    mocks.reopenSession
      .mockRejectedValueOnce(new Error("ambiguous transport failure"))
      .mockResolvedValueOnce({ old_session_id: "archive-1", new_session_id: "live-new" });
    const onReopened = vi.fn();
    const onClose = vi.fn();
    render(<ArchiveDrawer open onClose={onClose} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={onReopened} />);
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(await screen.findByTestId("archive-search-input"), { target: { value: "receipt" } });
    await screen.findByTestId("archive-reader-props");

    fireEvent.click(screen.getByTestId("archive-reopen"));
    await waitFor(() => expect(mocks.reopenSession).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("ambiguous transport failure"));
    fireEvent.click(screen.getByTestId("archive-reopen"));
    await waitFor(() => expect(mocks.reopenSession).toHaveBeenCalledTimes(2));

    expect(mocks.reopenSession.mock.calls[0]?.[1]).toBe(mocks.reopenSession.mock.calls[1]?.[1]);
    expect(onReopened).toHaveBeenCalledWith(expect.objectContaining({ new_session_id: "live-new" }));
    expect(onClose).toHaveBeenCalled();
  });

  it("falls back to searchable history when the last interruption has already been resolved", async () => {
    render(<ArchiveDrawer open preferOrphans onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    expect(await screen.findByTestId("archive-session-archive-1")).toBeVisible();
    expect(screen.getByTestId("archive-search-mode").querySelector('option[value="interrupted"]')).toBeNull();
    fireEvent.change(await screen.findByTestId("archive-search-mode"), { target: { value: "text" } });
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "receipt" } });
    expect(await screen.findByTestId("archive-hit-event-42")).toBeVisible();
  });

  it("preserves the query across inventory tabs and scopes recovery controls to interruptions", async () => {
    const shared = { agent_type: "codex", message_count: 2, restore_state: "reopenable", archived_at: "2026-08-17T12:00:00Z" };
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: [
      { ...shared, id: "old", pane_name: "Archive work" },
      { ...shared, id: "new", pane_name: "Interrupted work", awaiting_recovery: true },
    ] });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    await screen.findByTestId("recoverable-row-new");
    const input = screen.getByTestId("archive-search-input");
    fireEvent.change(input, { target: { value: "Archive work" } });
    expect(screen.queryByTestId("recoverable-row-new")).toBeNull();
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "sessions" } });
    expect(input).toHaveValue("Archive work");
    expect(screen.getByTestId("archive-session-old")).toBeVisible();
    expect(screen.queryByTestId("archive-reattach")).toBeNull();
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "interrupted" } });
    expect(screen.queryByTestId("archive-session-old")).toBeNull();
    fireEvent.change(input, { target: { value: "" } });
    expect(screen.getByTestId("recoverable-row-new")).toBeVisible();
  });

  it("defaults to crash orphans and preserves recovery disabled reasons", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: [
      { id: "codex-orphan", archived_at: "2026-08-17T12:00:00Z", created_at: "", agent_type: "codex", pane_name: "Codex", message_count: 2, restore_state: "reopenable", awaiting_recovery: true },
      { id: "grok-orphan", archived_at: "2026-08-17T11:00:00Z", created_at: "", agent_type: "grok", pane_name: "Grok", message_count: 0, restore_state: "read_only", restore_state_reason: "grok session id is required", awaiting_recovery: true },
    ] });


    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    expect(await screen.findByTestId("archive-orphan-results")).toBeInTheDocument();
    expect(screen.getByTestId("archive-search-mode")).toHaveValue("interrupted");
    expect(screen.getByTestId("archive-reattach")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("recoverable-row-grok-orphan"));
    expect(screen.getByTestId("archive-reattach")).toBeDisabled();
    expect(screen.getByText("grok session id is required")).toBeVisible();
  });

  it("retries Reattach with one stable idempotency key and reports the replacement", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [
      { id: "crash-1", archived_at: "2026-08-17T12:00:00Z", created_at: "", agent_type: "opencode", pane_name: "Crash", message_count: 2, restore_state: "reopenable", awaiting_recovery: true },
    ] });
    mocks.recoverSession.mockRejectedValueOnce(new Error("ambiguous transport failure")).mockResolvedValueOnce({ old_session_id: "crash-1", new_session_id: "replacement" });
    const onReopened = vi.fn();
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={onReopened} />);

    const button = await screen.findByTestId("archive-reattach");
    fireEvent.click(button);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("ambiguous transport failure"));
    fireEvent.click(button);
    await waitFor(() => expect(mocks.recoverSession).toHaveBeenCalledTimes(2));
    expect(mocks.recoverSession.mock.calls[0]?.[1]).toBe(mocks.recoverSession.mock.calls[1]?.[1]);
    expect(onReopened).toHaveBeenCalledWith(expect.objectContaining({ new_session_id: "replacement" }));
  });

  it("dismisses an orphan and continues reattach-all after an individual failure", async () => {
    const archived = ["first", "second"].map((id) => ({ id, archived_at: "2026-08-17T12:00:00Z", created_at: "", agent_type: "claude" as const, pane_name: id, message_count: 1, restore_state: "reopenable" as const, awaiting_recovery: true }));
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: archived });
    mocks.recoverSession.mockRejectedValueOnce(new Error("first failed")).mockResolvedValueOnce({ old_session_id: "second", new_session_id: "replacement" });
    mocks.dismissRecoverableSession.mockResolvedValue(undefined);
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    await screen.findByTestId("recoverable-row-first");
    fireEvent.click(screen.getByRole("button", { name: /^recoverableSessions\.reattachAll/ }));
    expect(mocks.recoverSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    await waitFor(() => expect(mocks.recoverSession).toHaveBeenCalledTimes(2));
    expect(mocks.recoverSession.mock.calls.map(([id]) => id)).toEqual(["first", "second"]);

    fireEvent.click(screen.getByTestId("archive-dismiss"));
    await waitFor(() => expect(mocks.dismissRecoverableSession).toHaveBeenCalledWith("first"));
  });

  it.each([
    ["reattachAll", Code.Unavailable],
    ["dismissAll", Code.Unauthenticated],
    ["reattachAll", Code.DeadlineExceeded],
  ] as const)("stops %s on a shared failure (%s) and reconciles inventory", async (action, code) => {
    const sessions = ["a", "b", "c"].map(id => ({ id, pane_name: id, awaiting_recovery: true, restore_state: "reopenable", message_count: 1, archived_at: "", created_at: "", agent_type: "codex" }));
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    const submit = action === "dismissAll" ? mocks.dismissRecoverableSession : mocks.recoverSession;
    submit.mockRejectedValueOnce(new ConnectError("lost connection", code));
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: new RegExp(action) }));
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    await waitFor(() => expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(2));
    expect(submit.mock.calls.map(([id]) => id)).toEqual(["a"]);
    expect(screen.getByText(/archiveDrawer.batchInterrupted/)).toBeVisible();
    expect(screen.getByTestId("recoverable-row-b")).toBeVisible();
  });

  it("refreshes once for a mixed batch and keeps failures attached to the affected row", async () => {
    const sessions = ["a", "b", "c"].map(id => ({ id, pane_name: id, awaiting_recovery: true, restore_state: "reopenable", message_count: 0, archived_at: "", created_at: "", agent_type: "codex" }));
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions }).mockResolvedValue({ sessions: [sessions[0]] });
    mocks.recoverSession.mockRejectedValueOnce(new Error("provider offline"))
      .mockResolvedValueOnce({ new_session_id: "new-b" }).mockResolvedValueOnce({ new_session_id: "new-c" });
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: /^recoverableSessions\.reattachAll/ }));
    expect(mocks.recoverSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    await waitFor(() => expect(screen.getByTestId("archive-reattach")).toBeEnabled());
    expect(mocks.recoverSession.mock.calls.map(([id]) => id)).toEqual(["a", "b", "c"]);
    expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId("recoverable-row-a")).toHaveTextContent("provider offline");
  });

  it("bounds a large interrupted inventory and confirms dismissal of only the matching sessions", async () => {
    const sessions = Array.from({ length: 500 }, (_, index) => ({
      id: `work-${index}`, agent_type: "codex", awaiting_recovery: true, restore_state: "reopenable", message_count: 5,
      archived_at: "2026-08-17T12:00:00Z", created_at: "", pane_name: `Task ${index}`,
      cwd: index === 387 ? "/work/Invoices" : "/work/Console",
    }));
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    mocks.dismissRecoverableSession.mockResolvedValue(undefined);
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    await screen.findByTestId("recoverable-row-work-0");
    expect(screen.getAllByTestId(/^recoverable-row-work-/).length).toBeLessThan(50);
    fireEvent.change(screen.getByTestId("archive-search-input"), { target: { value: "invoices CODEX" } });
    expect(await screen.findByTestId("recoverable-row-work-387")).toBeVisible();
    expect(screen.queryByTestId("recoverable-row-work-0")).toBeNull();
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "work-387");
    fireEvent.click(screen.getByRole("button", { name: "recoverableSessions.dismissAll" }));
    expect(mocks.dismissRecoverableSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("archive-batch-cancel"));
    await waitFor(() => expect(screen.queryByTestId("archive-batch-confirm")).toBeNull());
    expect(mocks.dismissRecoverableSession).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "recoverableSessions.dismissAll" }));
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    await waitFor(() => expect(mocks.dismissRecoverableSession.mock.calls).toEqual([["work-387"]]));
    expect(mocks.searchLocalContinuity).not.toHaveBeenCalled();
  });

  it("keeps the transcript visible through a failed refresh and retry", async () => {
    const sessions = [{ id: "pending", pane_name: "Pending", awaiting_recovery: true, restore_state: "reopenable", message_count: 1, archived_at: "", created_at: "", agent_type: "codex" }];
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    let rejectCheck!: (error: Error) => void;
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions })
      .mockReturnValueOnce(new Promise((_, reject) => { rejectCheck = reject; }));
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    expect(await screen.findByTestId("archive-reader-props")).toHaveAttribute("data-session", "pending");
    act(() => { window.dispatchEvent(new CustomEvent("web-console:archive-changed")); });
    await waitFor(() => expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(2));
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "pending");
    expect(screen.getByTestId("archive-reattach")).toBeDisabled();
    expect(screen.getByTestId("recoverable-row-pending")).not.toHaveTextContent("archiveDrawer.resumeUnavailable");
    rejectCheck(new Error("Recovery check failed"));
    expect(await screen.findByText("Recovery check failed")).toBeVisible();
    expect(screen.getByTestId("archive-reattach")).toBeDisabled();
    fireEvent.click(screen.getByTestId("error-retry-button"));
    await waitFor(() => expect(screen.getByTestId("archive-reattach")).toBeEnabled());
    expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(3);
  });

  it("ignores stale eligibility after closing and reopening the archive", async () => {
    const sessions = [{ id: "old", pane_name: "Old", awaiting_recovery: true, restore_state: "reopenable", message_count: 1, archived_at: "", created_at: "", agent_type: "codex" }];
    let resolveOld!: (value: unknown) => void;
    mocks.listArchivedSessions.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve; }))
      .mockResolvedValue({ sessions: [{ ...sessions[0], restore_state: "read_only", restore_state_reason: "Already replaced" }] });
    const drawer = (open: boolean) => <ArchiveDrawer open={open} onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />;
    const view = render(drawer(true));
    await waitFor(() => expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(1));
    view.rerender(drawer(false));
    expect(mocks.listArchivedSessions.mock.calls[0]?.[0].aborted).toBe(true);
    view.rerender(drawer(true));
    await screen.findByText("Already replaced");
    await act(async () => { resolveOld({ sessions }); });
    expect(screen.getByText("Already replaced")).toBeVisible();
    expect(screen.getByTestId("archive-reattach")).toBeDisabled();
  });

  it("continues a confirmed resume after closing the drawer without changing focus", async () => {
    const sessions = ["a", "b"].map(id => ({ id, pane_name: id, awaiting_recovery: true, restore_state: "reopenable", message_count: 1, archived_at: "", created_at: "", agent_type: "codex" }));
    mocks.listArchivedSessions.mockResolvedValue({ sessions });
    let finish!: () => void;
    mocks.recoverSession.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ new_session_id: "new-a" }); }))
      .mockResolvedValueOnce({ new_session_id: "new-b" });
    const props = { onClose: vi.fn(), activeSessionId: "live", onSendToComposer: vi.fn(), onReopened: vi.fn(), onBackgroundResume: vi.fn() };
    const view = render(<ArchiveDrawer open {...props} />);
    fireEvent.click(await screen.findByRole("button", { name: /^recoverableSessions\.reattachAll/ }));
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    view.rerender(<ArchiveDrawer open={false} {...props} />);
    expect(screen.getByTestId("archive-stop-batch")).toBeVisible();
    finish();
    await waitFor(() => expect(props.onBackgroundResume).toHaveBeenCalledTimes(2));
    expect(props.onReopened).not.toHaveBeenCalled();
    expect(screen.getByText(/archiveDrawer.resumeSummary/)).toBeVisible();
    fireEvent.click(screen.getByText(/archiveDrawer.hideSummary/));
    expect(screen.queryByText(/archiveDrawer.resumeSummary/)).toBeNull();
  });

  it("stops a batch between sessions and reconciles the completed launch", async () => {
    const sessions = ["a", "b"].map(id => ({ id, pane_name: id, awaiting_recovery: true, restore_state: "reopenable", message_count: 1, archived_at: "", created_at: "", agent_type: "codex" }));
    mocks.listArchivedSessions.mockResolvedValueOnce({ sessions }).mockResolvedValue({ sessions: [sessions[1]] });
    let finish!: () => void;
    mocks.recoverSession.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ new_session_id: "new-a" }); }));
    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: /^recoverableSessions\.reattachAll/ }));
    fireEvent.click(screen.getByTestId("archive-batch-confirm"));
    fireEvent.click(await screen.findByTestId("archive-stop-batch"));
    finish();
    await waitFor(() => expect(mocks.listArchivedSessions).toHaveBeenCalledTimes(2));
    expect(mocks.recoverSession.mock.calls.map(([id]) => id)).toEqual(["a"]);
    expect(screen.getByTestId("recoverable-row-b")).toBeVisible();
  });

  it("keeps a large recovery set in the archive drawer", async () => {
    const archived = Array.from({ length: 20 }, (_, index) => ({
      id: `session-${index}`, archived_at: "2026-08-17T12:00:00Z", created_at: "",
      agent_type: "claude" as const, pane_name: `Session ${index}`, message_count: 1,
      restore_state: "reopenable" as const, awaiting_recovery: true,
    }));
    mocks.listArchivedSessions.mockResolvedValue({ total: archived.length, sessions: archived });

    render(<ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />);

    await screen.findByTestId("archive-orphan-results");
    expect(screen.getAllByTestId(/recoverable-row-session-\d+$/)).toHaveLength(20);
  });
});

describe("ArchiveDrawer swipe actions", () => {
  const REOPENABLE = {
    id: "archive-2",
    archived_at: "2026-08-17T12:00:00Z",
    created_at: "2026-08-16T12:00:00Z",
    agent_type: "claude",
    cwd: "/workspace/project",
    pane_name: "release planning",
    message_count: 4,
    restore_state: "reopenable" as const,
  };

  beforeEach(() => {
    vi.clearAllMocks();
    // The gesture is touch-only, and jsdom reports no matches by default.
    window.matchMedia = ((query: string) => ({
      matches: query === "not all and (min-width: 56rem)",
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
  });

  const renderDrawer = () =>
    render(
      <ArchiveDrawer open onClose={vi.fn()} activeSessionId="live-1" onSendToComposer={vi.fn()} onReopened={vi.fn()} />,
    );
  it("returns from the phone inventory to dismiss only the interrupted session being read", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: [
      REOPENABLE, { ...REOPENABLE, id: "interrupted", awaiting_recovery: true },
    ] });
    mocks.dismissRecoverableSession.mockResolvedValue(undefined);
    renderDrawer();
    await screen.findByTestId("recoverable-row-interrupted");
    fireEvent.change(screen.getByTestId("archive-search-mode"), { target: { value: "sessions" } });
    fireEvent.click(screen.getByRole("button", { name: /archiveDrawer.interruptedCount/ }));
    fireEvent.click(screen.getByTestId("recoverable-row-interrupted"));
    chooseMoreAction("recoverableSessions.dismiss");
    await waitFor(() => expect(mocks.dismissRecoverableSession).toHaveBeenCalledWith("interrupted"));
    expect(mocks.recoverSession).not.toHaveBeenCalled();
  });


  it("gives mobile readers the full drawer and returns to the same list", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [REOPENABLE] });
    renderDrawer();
    const row = await screen.findByTestId("archive-session-archive-2");
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
    expect(row.closest('[aria-current="true"]')).toBeNull();
    fireEvent.click(row);
    expect(await screen.findByTestId("archive-reader-props")).toBeVisible();
    expect(row.closest("[data-mobile-pane]")).toHaveAttribute("data-mobile-pane", "inspector");
    fireEvent.click(screen.getByTestId("archive-back"));
    expect(screen.queryByTestId("archive-reader-props")).toBeNull();
    expect(row).toBeVisible();
    expect(row.closest('[aria-current="true"]')).toBeNull();
  });

  it("offers a reopen gesture on a reopenable row", async () => {
    mocks.listArchivedSessions.mockResolvedValue({ total: 1, sessions: [REOPENABLE] });
    renderDrawer();
    expect(await screen.findByTestId("archive-swipe-archive-2")).toBeInTheDocument();
  });

  // A row that cannot be reopened gets no gesture rather than a disabled one,
  // so the affordance never promises something it cannot do.
  it("offers no gesture on a row that cannot be reopened", async () => {
    mocks.listArchivedSessions.mockResolvedValue({
      total: 1,
      sessions: [{ ...REOPENABLE, id: "archive-3", restore_state: "read_only" as const }],
    });
    renderDrawer();
    await screen.findByTestId("archive-session-archive-3");
    expect(screen.queryByTestId("archive-swipe-archive-3")).toBeNull();
  });

  it("reopens the row the gesture was performed on, not the selected one", async () => {
    const other = { ...REOPENABLE, id: "other", pane_name: "other" };
    mocks.listArchivedSessions.mockResolvedValue({ total: 2, sessions: [REOPENABLE, other] });
    let finish!: () => void;
    mocks.reopenSession.mockReturnValueOnce(new Promise(resolve => {
      finish = () => resolve({ old_session_id: REOPENABLE.id, new_session_id: "live-2" });
    }));
    renderDrawer();
    await screen.findByTestId("archive-swipe-archive-2");

    expect(screen.getByTestId("archive-swipe-other")).toBeInTheDocument();
    const face = screen.getByTestId("archive-swipe-archive-2.face");
    fireEvent.pointerDown(face, {
      pointerId: 1, clientX: 0, clientY: 0, button: 0, pointerType: "touch", timeStamp: 1,
    });
    fireEvent.pointerMove(window, {
      pointerId: 1, clientX: 200, clientY: 0, pointerType: "touch", timeStamp: 300,
    });
    fireEvent.pointerUp(window, {
      pointerId: 1, clientX: 200, clientY: 0, pointerType: "touch", timeStamp: 400,
    });

    fireEvent.click(screen.getByTestId("archive-swipe-archive-2.action.reopen"));
    // The row the gesture ran on, not whichever row happens to be selected.
    await waitFor(() => {
      expect(mocks.reopenSession).toHaveBeenCalledWith("archive-2", expect.any(String));
    });
    expect(screen.queryByTestId("archive-swipe-other")).toBeNull();
    fireEvent.click(screen.getByTestId("archive-session-other"));
    expect(screen.getByTestId("archive-reopen")).toBeDisabled();
    await act(async () => { finish(); });
    await waitFor(() => expect(screen.getByTestId("archive-reopen")).toBeEnabled());
    expect(screen.getByTestId("archive-reader-props")).toHaveAttribute("data-session", "other");
    expect(mocks.reopenSession).toHaveBeenCalledOnce();
  });
});
