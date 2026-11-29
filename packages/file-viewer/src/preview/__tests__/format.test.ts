import { describe, expect, it } from "vitest";

import { formatBytes, formatFileTimestamp, parseDelimited } from "../format.js";

describe("formatBytes", () => {
  it("renders bytes/KB/MB", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KB");
    expect(formatBytes(5 * 1024 * 1024)).toBe("5.0 MB");
  });
  it("guards invalid input", () => {
    expect(formatBytes(-1)).toBe("");
    expect(formatBytes(NaN)).toBe("");
  });
});

describe("formatFileTimestamp", () => {
  const now = new Date("2026-11-25T16:30:00Z").getTime();

  it("uses elapsed time for the last day so a fresh file is not just a date", () => {
    expect(formatFileTimestamp(now, "en", now).label).toBe("now");
    expect(formatFileTimestamp(now - 20_000, "en", now).label).toBe("20 seconds ago");

    expect(formatFileTimestamp(now - 5 * 60_000, "en", now).label).toBe("5 minutes ago");
    expect(formatFileTimestamp(now - 4 * 60 * 60_000, "en", now).label).toBe("4 hours ago");
  });

  it("shows a weekday and clock time within a week, then a calendar date", () => {
    const yesterday = formatFileTimestamp(now - 25 * 60 * 60_000, "en", now);
    expect(yesterday.label.toLowerCase()).toContain("yesterday");
    expect(yesterday.label).toMatch(/\d/);

    const threeDays = formatFileTimestamp(now - 3 * 24 * 60 * 60_000, "en", now);
    expect(threeDays.label).toMatch(/^(Mon|Tue|Wed|Thu|Fri|Sat|Sun) /);
    expect(threeDays.label).toMatch(/\d/);

    const old = formatFileTimestamp(new Date("2025-03-04T09:00:00Z").getTime(), "en", now);
    expect(old.label).toMatch(/2025/);
  });

  it("treats small clock skew as now instead of flipping the column to dates", () => {
    expect(formatFileTimestamp(now + 2_000, "en", now).label).toBe("now");
    expect(formatFileTimestamp(now + 5 * 60_000, "en", now).label).toMatch(/Nov/);
  });

  it("always exposes an exact tooltip and machine date, and never invents 1970", () => {
    const value = now - 4 * 60 * 60_000;
    const formatted = formatFileTimestamp(value, "en", now);
    expect(formatted.title).toMatch(/Nov 25, 2026/);
    expect(formatted.title).toMatch(/\d{1,2}:\d{2}/);
    expect(formatted.dateTime).toBe(new Date(value).toISOString());
    expect(formatFileTimestamp(0, "en", now)).toMatchObject({ label: "—", title: "", dateTime: "" });
  });
});

describe("parseDelimited", () => {
  it("parses simple CSV", () => {
    expect(parseDelimited("a,b,c\n1,2,3", ",")).toEqual([
      ["a", "b", "c"],
      ["1", "2", "3"],
    ]);
  });
  it("handles quoted cells with embedded commas and quotes", () => {
    const rows = parseDelimited('name,note\n"Doe, Jane","she said ""hi"""', ",");
    expect(rows).toEqual([
      ["name", "note"],
      ["Doe, Jane", 'she said "hi"'],
    ]);
  });
  it("handles newlines inside quotes", () => {
    const rows = parseDelimited('a,"line1\nline2"\n', ",");
    expect(rows).toEqual([["a", "line1\nline2"]]);
  });
  it("parses TSV", () => {
    expect(parseDelimited("a\tb\n1\t2", "\t")).toEqual([
      ["a", "b"],
      ["1", "2"],
    ]);
  });
  it("ignores carriage returns", () => {
    expect(parseDelimited("a,b\r\n1,2\r\n", ",")).toEqual([
      ["a", "b"],
      ["1", "2"],
    ]);
  });
});
