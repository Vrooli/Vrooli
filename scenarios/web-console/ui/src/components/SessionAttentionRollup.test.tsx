import { beforeEach, describe, expect, it } from "vitest";
import { renderWithProviders as render } from "../test-utils";
import { screen } from "@testing-library/react";
import type { SessionActivityView } from "../api/sessionActivity";
import { UNKNOWN_CAPTURE } from "../api/messageCapture";
import { useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { SessionAttentionRollup } from "./SessionAttentionRollup";

const activity = (state: SessionActivityView["state"]): SessionActivityView => ({
  state, source: "hook", confidence: 0.9, since: "2026-12-08T12:00:00Z", harness: "test",
});

describe("SessionAttentionRollup", () => {
  beforeEach(() => {
    useSessionActivityStore.setState({ activities: {} });
    useConversationStore.setState({ sessions: {} });
  });

  it("counts hidden group members and keeps manual unread separate from reply totals", () => {
    useSessionActivityStore.setState({ activities: {
      blocked: activity("waiting"),
      done: activity("idle"),
      manual: activity("idle"),
    } });
    useConversationStore.setState({ sessions: {
      done: {
        events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, hydrated: true,
        capture: UNKNOWN_CAPTURE, status: "loaded", unreadCount: 2,
      },
    } });

    render(<SessionAttentionRollup sessions={[
      { sessionId: "blocked", manuallyUnread: false },
      { sessionId: "done", manuallyUnread: false },
      { sessionId: "manual", manuallyUnread: true },
    ]} />);

    expect(screen.getByTestId("session-attention-rollup")).toHaveAttribute(
      "aria-label",
      expect.stringContaining("sessionAttention.needsYou 1, sessionAttention.done 1, sessionAttention.idle 1"),
    );
    expect(screen.getByTestId("attention-rollup-unread")).toHaveTextContent("U2");
    expect(screen.getByTestId("session-attention-rollup")).toHaveTextContent("!1✓1·1U2");
  });
});
