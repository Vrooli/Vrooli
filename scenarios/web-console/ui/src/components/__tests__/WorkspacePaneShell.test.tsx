import { renderWithProviders as render } from "../../test-utils";
import { act, fireEvent, screen } from "@testing-library/react";
import { forwardRef } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../stores/useConversationStore", () => ({
  useConversationStore: (selector: (state: unknown) => unknown) => selector({
    sessions: { s1: { events: [], cursor: { lastSeenSequence: 0 } } },
  }),
  getSessionUnreadCount: (
    state: { sessions: Record<string, { events: Array<{ role: string; sequence: number }>; cursor: { lastSeenSequence: number }; unreadCount?: number } | undefined> },
    sessionId: string,
  ) => {
    const session = state.sessions[sessionId];
    if (!session) return 0;
    return session.unreadCount ?? session.events.filter((event) => event.role === "assistant" && event.sequence > session.cursor.lastSeenSequence).length;
  },
}));
vi.mock("../TerminalPane", () => ({
  default: forwardRef<HTMLDivElement, { sessionId: string; viewMode: string }>(
    ({ sessionId, viewMode }, ref) => (
      <div ref={ref} data-testid="mock-terminal" data-session-id={sessionId} data-view-mode={viewMode}>
        <div data-testid="pane-status-toast">status</div>
        {viewMode === "terminal" && <div data-testid="device-caption-full">following</div>}
      </div>
    ),
  ),
}));
vi.mock("../TerminalHeader", () => ({
  default: ({ onOpenBrowserWorkspace }: { onOpenBrowserWorkspace?: () => void }) =>
    onOpenBrowserWorkspace && <button onClick={onOpenBrowserWorkspace}>Browser &amp; devices</button>,
}));
vi.mock("../MessagesPane", () => ({ default: () => <div data-testid="mock-messages" /> }));
vi.mock("../ErrorBoundary", () => ({ default: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import WorkspacePaneShell from "../WorkspacePaneShell";
import { useMessagesViewStore } from "../../stores/useMessagesViewStore";

function setMode(mode: "terminal" | "messages") {
  useMessagesViewStore.setState({ viewModes: { s1: mode }, positions: {} });
}

const paneMeta = {
  sessionId: "s1", name: "Terminal", headerColor: "#123456", themeId: "slate-ocean", fontSize: 14,
  groupId: null, supportsMessagesView: true, manuallyUnread: false,
};

function shell(onOpenBrowserWorkspace?: (id: string) => void) {
  return <WorkspacePaneShell
    paneMeta={paneMeta} layoutMode="grid" onOpenBrowserWorkspace={onOpenBrowserWorkspace} isActive isVisible
    isTtsSpeaking={false} activeSpeakingEventId={null} loadingEventId={null}
    summarizeLevel="moderate" summarizingEventId={null} getSummarizeError={() => null}
    onClearSummarizeError={vi.fn()} onToggleSummarized={vi.fn()} onChangeLevel={vi.fn()}
    selectedVersionForEvent={vi.fn()}
    playbackFocusRequest={null} onActivate={vi.fn()} onRequestClose={vi.fn()}
    onHandoff={vi.fn()} onToggleView={vi.fn()} onTerminalExit={vi.fn()}
    onTerminalRef={vi.fn()} onTtsSpeakingChange={vi.fn()} onSpeakingEventChange={vi.fn()}
    onConversationEventReceived={vi.fn()} onNeedsUnlock={vi.fn()} onPlayFromHere={vi.fn()}
    onPlayEvent={vi.fn()}
  />;
}

describe("WorkspacePaneShell stacking and view gates", () => {
  beforeEach(() => { setMode("terminal"); });

  it("does not paint terminal chrome over the messages view", async () => {
    setMode("messages");
    render(shell());
    expect(screen.getByTestId("mock-terminal")).toHaveAttribute("data-view-mode", "messages");
    expect(screen.queryByTestId("device-caption-full")).toBeNull();
    expect(await screen.findByTestId("mock-messages")).toBeInTheDocument();
  });

  it("keeps the terminal view mounted while the messages overlay is selected", () => {
    setMode("messages");
    const { getByTestId } = render(shell());
    expect(getByTestId("terminal-pane-container").className).toContain("overflow-hidden");
    expect(getByTestId("mock-terminal")).toHaveAttribute("data-view-mode", "messages");
  });

  it("restores the follower frame when the view returns to terminal", async () => {
    setMode("messages");
    render(shell());
    expect(await screen.findByTestId("mock-messages")).toBeInTheDocument();

    act(() => { setMode("terminal"); });
    expect(screen.queryByTestId("mock-messages")).toBeNull();
    expect(screen.getByTestId("mock-terminal")).toHaveAttribute("data-view-mode", "terminal");
    expect(screen.getByTestId("device-caption-full")).toBeInTheDocument();
  });

  it("keeps the pane status toast inside the pane", () => {
    render(shell());
    const pane = screen.getByTestId("mock-terminal");
    expect(pane).toContainElement(screen.getByTestId("pane-status-toast"));
  });

  it("opens the shared browser workspace from this pane and keeps Messages mounted", async () => {
    setMode("messages");
    const open = vi.fn();
    render(shell(open));
    fireEvent.click(screen.getByRole("button", { name: "Browser & devices" }));
    expect(open).toHaveBeenCalledWith("s1");
    expect(await screen.findByTestId("mock-messages")).toBeInTheDocument();
    expect(useMessagesViewStore.getState().viewModes.s1).toBe("messages");
  });
});
