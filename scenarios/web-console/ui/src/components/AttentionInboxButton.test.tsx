import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../test-utils";
import { UNKNOWN_CAPTURE } from "../api/messageCapture";
import { useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { useWorkspaceStore, type PaneMetadata } from "../stores/useWorkspaceStore";
import { AttentionInboxButton } from "./AttentionInboxButton";

const pane = (sessionId: string, manuallyUnread = false): PaneMetadata => ({
  sessionId,
  name: sessionId,
  headerColor: "#22d3ee",
  themeId: "default",
  fontSize: 14,
  groupId: null,
  supportsMessagesView: false,
  manuallyUnread,
});

const activity = (state: "working" | "idle" | "waiting" | "unknown") => ({
  state, source: "hook" as const, confidence: 0.9, since: "2026-12-08T12:00:00Z", harness: "test",
});

describe("AttentionInboxButton", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ panes: [] });
    useSessionActivityStore.setState({ activities: {} });
    useConversationStore.setState({ sessions: {} });
  });

  it("counts blocked, done, unread and manually flagged sessions once alongside approvals", () => {
    useWorkspaceStore.setState({ panes: [pane("blocked"), pane("done"), pane("unread"), pane("manual", true)] });
    useSessionActivityStore.setState({ activities: {
      blocked: activity("waiting"),
      done: activity("idle"),
      unread: activity("working"),
      manual: activity("unknown"),
    } });
    useConversationStore.setState({ sessions: {
      done: { events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, hydrated: true, capture: UNKNOWN_CAPTURE, status: "loaded", unreadCount: 1 },
      unread: { events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, hydrated: true, capture: UNKNOWN_CAPTURE, status: "loaded", unreadCount: 3 },
    } });
    const onOpen = vi.fn();

    render(<AttentionInboxButton testId="attention-inbox" approvalsPendingCount={2} onOpen={onOpen} />);

    expect(screen.getByTestId("attention-inbox")).toHaveAttribute("data-control-variant", "ghost");
    expect(screen.getByTestId("attention-inbox")).not.toHaveClass("text-wc-accent");
    expect(screen.getByTestId("attention-inbox-badge")).toHaveTextContent("6");
    expect(screen.getByTestId("attention-inbox-badge")).toHaveAttribute("data-rcl-notification-badge");
    // The shared test provider uses i18next's cimode, so it exposes the key;
    // locale catalog parity is checked separately by strings:check.
    expect(screen.getByRole("button", { name: "sessionAttention.queueBadgeAria" })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("attention-inbox"));
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it("does not badge sessions that are only working or idle without unread signals", () => {
    useWorkspaceStore.setState({ panes: [pane("working"), pane("idle")] });
    useSessionActivityStore.setState({ activities: { working: activity("working"), idle: activity("idle") } });

    render(<AttentionInboxButton testId="attention-inbox" approvalsPendingCount={0} onOpen={() => {}} />);

    expect(screen.queryByTestId("attention-inbox-badge")).not.toBeInTheDocument();
  });
});
