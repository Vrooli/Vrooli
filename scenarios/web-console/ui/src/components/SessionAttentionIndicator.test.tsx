import { beforeEach, describe, expect, it } from "vitest";
import { renderWithProviders as render } from "../test-utils";
import { screen } from "@testing-library/react";
import type { SessionActivityView } from "../api/sessionActivity";
import { strings } from "../consts/strings";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { SessionAttentionIndicator } from "./SessionAttentionIndicator";

function activity(state: SessionActivityView["state"]): SessionActivityView {
  return { state, source: "hook", confidence: 1, since: "2026-12-08T12:00:00Z", harness: "test" };
}

describe("SessionAttentionIndicator", () => {
  beforeEach(() => useSessionActivityStore.setState({ activities: {} }));

  it.each([
    ["waiting", 0, "needs-you", strings.sessionAttention.needsYou],
    ["waiting", 2, "needs-you", strings.sessionAttention.needsYou],
    ["idle", 1, "done", strings.sessionAttention.done],
    ["idle", 0, "idle", strings.sessionAttention.idle],
    ["working", 0, "working", strings.sessionAttention.working],
    ["unknown", 0, "unknown", strings.sessionAttention.unknown],
  ] as const)("shows %s activity with %i unread as %s", (state, unreadCount, expected, label) => {
    useSessionActivityStore.setState({ activities: { s1: activity(state) } });
    render(<SessionAttentionIndicator sessionId="s1" unreadCount={unreadCount} />);
    const indicator = screen.getByTestId("session-attention-s1");
    expect(indicator).toHaveAttribute("data-attention-state", expected);
    expect(indicator).toHaveAttribute("aria-label", label);
    if (expected === "unknown") {
      expect(indicator).toHaveClass("sr-only");
    } else {
      expect(indicator.firstElementChild).toHaveClass("h-full", "w-full", "rounded-full");
    }
  });

  it("presents missing activity as unknown", () => {
    render(<SessionAttentionIndicator sessionId="missing" unreadCount={0} />);
    expect(screen.getByTestId("session-attention-missing")).toHaveAttribute("data-attention-state", "unknown");
  });
});
