import { renderWithProviders as render } from "../../test-utils";
import { beforeEach, describe, expect, it } from "vitest";
import { act, screen } from "@testing-library/react";
import { ComposerStateChip } from "./ComposerStateChip";
import { strings } from "../../consts/strings";
import { useSessionActivityStore } from "../../stores/useSessionActivityStore";
import { useConversationStore } from "../../stores/useConversationStore";
import { UNKNOWN_CAPTURE } from "../../api/messageCapture";
import type { SessionActivityView } from "../../api/sessionActivity";

function activity(overrides: Partial<SessionActivityView>): SessionActivityView {
  return { state: "idle", source: "screen", confidence: 0.85, since: "2026-09-11T08:00:00Z", harness: "claude", ...overrides };
}

describe("ComposerStateChip", () => {
  beforeEach(() => {
    useSessionActivityStore.setState({ activities: {} });
    useConversationStore.setState({ sessions: {} });
  });

  it.each(["working", "idle"] as const)("keeps %s out of the composer", (state) => {
    useSessionActivityStore.setState({ activities: { s1: activity({ state }) } });
    render(<ComposerStateChip sessionId="s1" />);
    expect(screen.queryByTestId("composer-state-chip")).toBeNull();
  });

  it.each([
    ["idle", 1, "done", strings.sessionAttention.done],
    ["waiting", 0, "needs-you", strings.sessionAttention.needsYou],
    ["unknown", 0, "unknown", strings.sessionAttention.unknown],
  ] as const)("[REQ:P0-017f] names %s with %i unread as %s", (activityState, unreadCount, expected, label) => {
    useSessionActivityStore.setState({ activities: { s1: activity({ state: activityState }) } });
    if (unreadCount > 0) {
      useConversationStore.setState({ sessions: { s1: {
        events: [], cursor: { lastSeenSequence: 0, lastListenedSequence: 0 }, hydrated: true,
        capture: UNKNOWN_CAPTURE, status: "loaded", unreadCount,
      } } });
    }
    render(<ComposerStateChip sessionId="s1" />);
    const chip = screen.getByTestId("composer-state-chip");
    expect(chip).toHaveAttribute("data-state", expected);
    expect(chip).toHaveTextContent(label);
  });

  it("[REQ:P0-017f] reads unknown for no activity, an unknown state, or a low-confidence reading", () => {
    const { rerender } = render(<ComposerStateChip sessionId="s1" />);
    expect(screen.getByTestId("composer-state-chip")).toHaveAttribute("data-state", "unknown");

    act(() => {
      useSessionActivityStore.setState({ activities: { s1: activity({ state: "working", confidence: 0.4 }) } });
    });
    rerender(<ComposerStateChip sessionId="s1" />);
    expect(screen.getByTestId("composer-state-chip")).toHaveAttribute("data-state", "unknown");
    expect(screen.getByTestId("composer-state-chip")).toHaveTextContent(strings.sessionAttention.unknown);
  });

  it("[REQ:P0-017f] renders nothing without a session", () => {
    render(<ComposerStateChip sessionId={null} />);
    expect(screen.queryByTestId("composer-state-chip")).toBeNull();
  });
});
