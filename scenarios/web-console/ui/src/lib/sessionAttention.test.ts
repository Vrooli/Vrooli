import { describe, expect, it } from "vitest";
import { sessionAttentionRollup, sessionAttentionState } from "./sessionAttention";
import corpus from "./sessionAttention.corpus.json";

describe("sessionAttentionState", () => {
  it.each([
    ["waiting", 0, "needs-you"],
    ["waiting", 4, "needs-you"],
    ["idle", 1, "done"],
    ["idle", 0, "idle"],
    ["working", 3, "working"],
    ["unknown", 3, "unknown"],
    [undefined, 0, "unknown"],
  ] as const)("maps activity %s with %i unread to %s", (activity, unread, expected) => {
    expect(sessionAttentionState(activity, unread)).toBe(expected);
  });

  it("downgrades low-confidence readings to unknown", () => {
    expect(sessionAttentionState("waiting", 0, 0.59)).toBe("unknown");
  });

  it("keeps output-clock-only working from flickering the attention status", () => {
    expect(sessionAttentionState("working", 0, 0.7, "output_clock")).toBe("idle");
    expect(sessionAttentionState("working", 2, 0.7, "output_clock")).toBe("done");
    expect(sessionAttentionState("working", 0, 0.8, "screen")).toBe("working");
  });

  it("rolls up each status and keeps reply and manual unread signals distinct", () => {
    expect(sessionAttentionRollup([
      { state: "needs-you", unreadCount: 2, manuallyUnread: false },
      { state: "done", unreadCount: 1, manuallyUnread: true },
      { state: "unknown", unreadCount: 0, manuallyUnread: true },
    ])).toEqual({
      counts: { "needs-you": 1, done: 1, working: 0, idle: 0, unknown: 1 },
      unreadReplies: 3,
      unreadSessions: 3,
      manuallyUnreadSessions: 2,
    });
  });

  it("meets the labelled synthetic contract corpus thresholds", () => {
    const results = corpus.map((row) => ({
      ...row,
      predicted: sessionAttentionState(row.activity as "working" | "idle" | "waiting" | "unknown" | undefined, row.unreadCount, row.confidence),
    }));
    const correct = results.filter((row) => row.predicted === row.expected).length;
    const falseBlocked = results.filter((row) => row.predicted === "needs-you" && row.expected !== "needs-you").length;
    const falseIdle = results.filter((row) => row.predicted === "idle" && row.expected !== "idle").length;
    const notBlocked = results.filter((row) => row.expected !== "needs-you").length;
    const notIdle = results.filter((row) => row.expected !== "idle").length;

    expect(results.length).toBeGreaterThanOrEqual(20);
    expect(correct / results.length).toBeGreaterThanOrEqual(0.9);
    expect(falseBlocked / notBlocked).toBeLessThanOrEqual(0.05);
    expect(falseIdle / notIdle).toBeLessThanOrEqual(0.05);
    expect(results.filter((row) => row.predicted !== row.expected).map((row) => row.id)).toEqual([]);
  });
});
