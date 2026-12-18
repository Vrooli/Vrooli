import { describe, expect, it } from "vitest";
import { buildSessionAttentionQueue } from "./attentionQueue";
import type { SessionActivityView } from "../../api/sessionActivity";
import workspace20 from "./fixtures/attention-workspace-20.json";

const activity = (state: SessionActivityView["state"], confidence = 1): SessionActivityView => ({
  state, confidence, source: "hook", since: "2026-12-08T12:00:00Z", harness: "test",
  ...(state === "waiting" ? { prompt: { kind: "question", text: "Choose", options: [], answerable: true } } : {}),
});

describe("buildSessionAttentionQueue", () => {
  it("combines waiting, done, unread, and manual-unread signals in priority order", () => {
    const rows = buildSessionAttentionQueue(
      [
        { sessionId: "work", name: "Working", groupId: null },
        { sessionId: "flag", name: "Flagged", groupId: "g", manuallyUnread: true },
        { sessionId: "done", name: "Done", groupId: null },
        { sessionId: "blocked", name: "Blocked", groupId: "g" },
      ],
      { work: activity("working"), done: activity("idle"), blocked: activity("waiting") },
      { work: 2, done: 1 },
      { g: "Group one" },
    );

    expect(rows.map((row) => [row.sessionId, row.category])).toEqual([
      ["blocked", "needs-you"],
      ["done", "done"],
      ["work", "unread"],
      ["flag", "unread"],
    ]);
    expect(rows[0]?.activity?.prompt?.text).toBe("Choose");
    expect(rows[0]?.groupName).toBe("Group one");
    expect(rows[3]?.manuallyUnread).toBe(true);
  });

  it("keeps low-confidence waiting readings out of needs-you", () => {
    const rows = buildSessionAttentionQueue(
      [{ sessionId: "low", name: "Low confidence", groupId: null }],
      { low: activity("waiting", 0.59) },
      {},
    );
    expect(rows).toEqual([]);
  });

  it("keeps the blocked and done items findable in the 20-session fixture beside a pending approval", () => {
    const rows = buildSessionAttentionQueue(
      workspace20.panes,
      workspace20.activities as Record<string, SessionActivityView>,
      workspace20.unreadCounts,
      { release: "Release", platform: "Platform" },
    );

    expect(workspace20.panes).toHaveLength(20);
    expect(workspace20.pendingApprovals).toHaveLength(1);
    expect(rows.map(({ sessionId, category }) => [sessionId, category])).toEqual([
      ["session-03", "needs-you"],
      ["session-02", "done"],
      ["session-19", "unread"],
    ]);
    expect(rows[0]?.activity?.prompt?.text).toBe("Choose the release target");
  });
});
