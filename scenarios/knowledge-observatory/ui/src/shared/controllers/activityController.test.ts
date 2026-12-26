import { afterEach, describe, expect, it, vi } from "vitest";
import { buildActivityViews } from "./activityController";

describe("buildActivityViews", () => {
  afterEach(() => vi.useRealTimers());

  it("maps activity statuses, nonempty metadata, and relative times for the feed", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-12T12:00:00.000Z"));

    expect(buildActivityViews([
      {
        id: "running-1", type: "index", title: "Indexing", status: "running",
        createdAt: "2026-12-12T11:59:30.000Z", meta: { source: "docs", ignored: "  " },
      },
      {
        id: "done-1", type: "search", title: "Search complete", status: "completed",
        createdAt: "2026-12-12T11:00:00.000Z", description: "Found results",
      },
      {
        id: "failed-1", type: "sync", title: "Sync failed", status: "failed",
        createdAt: "not a date", meta: {},
      },
      { id: "info-1", type: "note", title: "Note", createdAt: "2026-12-10T12:00:00.000Z" },
    ])).toEqual([
      {
        id: "running-1", title: "Indexing", metaLabel: "source: docs", statusLabel: "Running",
        tone: "medium", timestampLabel: "30s ago",
      },
      {
        id: "done-1", title: "Search complete", description: "Found results", statusLabel: "Completed",
        tone: "good", timestampLabel: "1h ago",
      },
      {
        id: "failed-1", title: "Sync failed", statusLabel: "Failed", tone: "poor",
        timestampLabel: "Unknown",
      },
      {
        id: "info-1", title: "Note", statusLabel: "Updated", tone: "medium",
        timestampLabel: "2d ago",
      },
    ]);
  });
});
