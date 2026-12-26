import { describe, expect, it } from "vitest";
import { DEFAULT_CALENDAR, type CalendarPrefs } from "../state/preferences";
import {
  allViews, applyView, changeFilter, civilInstant, colorOf, dateTagsOn, dayColumn, daysWithOpenWork, filterCount, fullness, fyiMode, hourRange,
  isVisible, loadBars, monthCells, onlySource, OWN_SOURCES, resetCalendar, saveView, step, toggleHidden, viewRange, visibleDays,
  type CalItem, type CalSource, type DayLoad,
} from "./calendar";

const SOURCES: CalSource[] = [
  { id: OWN_SOURCES.tasks, color: "var(--src-tasks)", kind: "me", locked: true },
  { id: OWN_SOURCES.routines, color: "var(--src-routine)", kind: "me", locked: false },
  { id: "calendar:g:work", color: "var(--src-work)", kind: "me", locked: false },
  { id: "calendar:g:family", color: "var(--src-family)", kind: "fyi", locked: false },
  { id: "machine:image-tools", color: "var(--src-train)", kind: "fyi", locked: true },
];
const sourceOf = (id: string) => SOURCES.find((s) => s.id === id);

let seq = 0;
function item(over: Partial<CalItem>): CalItem {
  seq += 1;
  return {
    id: `i${seq}`, kind: "imported", sourceId: "calendar:g:work", title: `Item ${seq}`, location: "", date: "2026-12-18", start: 540, end: 600,
    endDate: "2026-12-18", dateOnly: false, anyTime: false, counts: true, readOnly: true, refId: "", workItemId: "", completed: false, link: "", openUrl: "", status: "", revision: 0n,
    ...over,
  };
}

describe("dayColumn", () => {
  it("puts overlapping blocks side by side and keeps FYI items out of the lanes", () => {
    const a = item({ start: 540, end: 600 });
    const b = item({ start: 570, end: 630, kind: "allocation", sourceId: "app:portfolio" });
    const fyi = item({ sourceId: "calendar:g:family", start: 600, end: 660 });
    const col = dayColumn([a, b, fyi], "2026-12-18", [7, 21], sourceOf);
    expect(col.blocks.map((x) => [x.item.id, x.kind, x.lane, x.lanes])).toEqual([[a.id, "ev", 0, 2], [b.id, "pl", 1, 2]]);
    expect(col.fyi.map((s) => s.item.id)).toEqual([fyi.id]);
    expect(col.hasFyi).toBe(true);
  });

  it("marks FYI items outside the hours as before/after and carries overnight items into the next morning", () => {
    const night = item({ sourceId: "machine:image-tools", kind: "activity", date: "2026-12-17", start: 1350, end: 1780 });
    const late = item({ sourceId: "machine:image-tools", kind: "activity", start: 1320, end: 1400 });
    const col = dayColumn([night, late], "2026-12-18", [7, 21], sourceOf);
    expect(col.before.map((s) => [s.item.id, s.start, s.end, s.fromPreviousDay])).toEqual([[night.id, 0, 340, true]]);
    expect(col.after.map((s) => s.item.id)).toEqual([late.id]);
    expect(col.blocks).toEqual([]);
  });

  it("treats machine activity as FYI even before sources load", () => {
    const job = item({ kind: "activity", sourceId: "machine:unknown" });
    expect(dayColumn([job], "2026-12-18", [7, 21], () => undefined).fyi).toHaveLength(1);
  });

  it("leaves date-only and any-time items off the grid", () => {
    const col = dayColumn([item({ dateOnly: true, endDate: "2026-12-19" }), item({ kind: "allocation", anyTime: true })], "2026-12-18", [7, 21], sourceOf);
    expect(col.blocks).toEqual([]);
  });
});

describe("lens and visibility", () => {
  it("draws FYI as blocks under the FYI lens and hides it under Needs me", () => {
    expect(fyiMode("all", "lane")).toBe("lane");
    expect(fyiMode("fyi", "lane")).toBe("blocks");
    expect(fyiMode("me", "blocks")).toBe("hidden");
  });

  it("hides an item with its own source, except a locked one", () => {
    const hidden = new Set([OWN_SOURCES.tasks, "calendar:g:work", OWN_SOURCES.routines, "app:portfolio"]);
    expect(isVisible(item({ kind: "allocation", sourceId: "app:portfolio" }), hidden, sourceOf)).toBe(false);
    expect(isVisible(item({ kind: "allocation", sourceId: OWN_SOURCES.tasks }), hidden, sourceOf)).toBe(true);
    expect(isVisible(item({}), hidden, sourceOf)).toBe(false);
    expect(isVisible(item({ kind: "routine", sourceId: OWN_SOURCES.routines }), hidden, sourceOf)).toBe(false);
  });

  it("colours every item by its own source, and neutral before sources load", () => {
    expect(colorOf(item({ kind: "allocation", sourceId: "calendar:g:work" }), sourceOf)).toBe("var(--src-work)");
    expect(colorOf(item({ kind: "event", sourceId: "planner.events" }), () => undefined)).toBe("var(--muted)");
  });

  it("shows date tags over their whole span and drops FYI tags under Needs me", () => {
    const tag = item({ dateOnly: true, date: "2026-12-18", endDate: "2026-12-20" });
    const family = item({ dateOnly: true, sourceId: "calendar:g:family", endDate: "2026-12-19" });
    expect(dateTagsOn([tag, family], "2026-12-19", "all", sourceOf)).toEqual([tag]);
    expect(dateTagsOn([tag, family], "2026-12-18", "me", sourceOf)).toEqual([tag]);
    expect(dateTagsOn([tag, family], "2026-12-20", "all", sourceOf)).toEqual([]);
  });
});

describe("hourRange", () => {
  it("spans working windows and every timed item that needs you, in whole hours", () => {
    expect(hourRange("yours", [[540, 1080]], [{ start: 450, end: 465 }, { start: 1080, end: 1125 }])).toEqual([7, 19]);
  });
  it("falls back to 07–21 with nothing to go by, and shows 24 h on request", () => {
    expect(hourRange("yours", [], [])).toEqual([7, 21]);
    expect(hourRange("full", [[540, 1080]], [])).toEqual([0, 24]);
  });
});

describe("capacity projections", () => {
  const load: DayLoad = { date: "2026-12-18", total: 540, meetings: 60, planned: 180, buffer: 60, free: 240, overBy: 0, dayOff: false, windows: [], protected: 0, freeIntervals: [] };
  it("draws the engine's figures as shares of the day without recomputing them", () => {
    expect(loadBars(load)).toEqual({ meetings: 11.1, planned: 33.3, buffer: 11.1 });
    expect(fullness(load)).toBeCloseTo(240 / 540);
    expect(fullness({ ...load, total: 0 })).toBe(1);
  });
});

describe("month", () => {
  it("limits each cell like v4 and drops events under the FYI lens", () => {
    const day = "2026-12-18";
    const many = Array.from({ length: 5 }, (_, i) => item({ start: 600 + i * 60, end: 630 + i * 60 }));
    const tasks = Array.from({ length: 3 }, (_, i) => item({ kind: "allocation", start: 900 + i, end: 930 + i, completed: i === 0 }));
    const cells = monthCells([...many, ...tasks], day, "all", "lane", sourceOf, "monday");
    const cell = cells.find((c) => c.date === day);
    expect(cell?.events).toHaveLength(3);
    expect(cell?.tasks).toHaveLength(2);
    expect(cells.find((c) => c.date === day && c.inMonth)).toBeTruthy();
    expect(monthCells(many, day, "fyi", "lane", sourceOf, "monday").find((c) => c.date === day)?.events).toEqual([]);
    expect([...daysWithOpenWork(tasks)]).toEqual([day]);
  });
});

describe("navigation", () => {
  it("steps by a day, a week, or to the first of the next month", () => {
    expect(step("day", "2026-12-31", 1)).toBe("2027-01-01");
    expect(step("week", "2026-12-18", -1)).toBe("2026-12-11");
    expect(step("month", "2026-12-18", 1)).toBe("2027-01-01");
    expect(step("month", "2026-12-18", -1)).toBe("2026-11-01");
  });
  it("reads the week for week and day views and the month grid for month", () => {
    expect(viewRange("day", "2026-12-18", "monday")).toEqual(["2026-12-14", "2026-12-20"]);
    expect(viewRange("month", "2026-12-18", "monday")).toEqual(["2026-11-30", "2027-01-03"]);
    expect(visibleDays("week", "2026-12-18", false, "monday")).toEqual(["2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"]);
  });
  it("starts weeks and the month grid on Sunday when the profile says so, and still drops only the weekend", () => {
    expect(viewRange("week", "2026-12-18", "sunday")).toEqual(["2026-12-13", "2026-12-19"]);
    expect(viewRange("week", "2026-12-13", "sunday")).toEqual(["2026-12-13", "2026-12-19"]);
    expect(viewRange("month", "2026-12-18", "sunday")).toEqual(["2026-11-29", "2027-01-02"]);
    expect(visibleDays("week", "2026-12-18", false, "sunday")).toEqual(["2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"]);
    expect(visibleDays("month", "2026-12-18", true, "sunday")[0]).toBe("2026-11-29");
  });
});

describe("saved views", () => {
  const prefs: CalendarPrefs = { ...DEFAULT_CALENDAR, lens: "me", hidden: ["calendar:g:family"], fyi: "blocks", density: "compact" };

  it("lists the server's built-ins first, then the owner's", () => {
    expect(allViews([{ id: "v1", name: "Work", lens: "all", hidden: [], fyi: "lane" }]).map((v) => v.id)).toEqual(["everything", "mytime", "just_so_i_know", "v1"]);
  });
  it("applies a view's filter and remembers it; any filter change leaves it", () => {
    expect(applyView(allViews([])[2]!)).toEqual({ lens: "fyi", hidden: [], fyi: "blocks", savedView: "just_so_i_know" });
    expect(changeFilter({ lens: "all" })).toEqual({ lens: "all", savedView: null });
  });
  it("saves the current filter under a new name", () => {
    const next = saveView(prefs, "v9", "My view 1");
    expect(next.savedView).toBe("v9");
    expect(next.views).toEqual([{ id: "v9", name: "My view 1", lens: "me", hidden: ["calendar:g:family"], fyi: "blocks" }]);
  });
  it("toggles one source, isolates one, and counts the filter badge", () => {
    expect(toggleHidden(["a"], "a")).toEqual([]);
    expect(toggleHidden([], "a")).toEqual(["a"]);
    expect(onlySource(SOURCES, "calendar:g:work")).toEqual([OWN_SOURCES.routines, "calendar:g:family"]);
    expect(filterCount(prefs)).toBe(2);
  });
  it("Reset puts every choice back but keeps saved views", () => {
    const views = [{ id: "v1", name: "Work", lens: "all" as const, hidden: [], fyi: "lane" as const }];
    expect(resetCalendar({ ...prefs, views })).toEqual({ ...DEFAULT_CALENDAR, views });
  });
});

describe("civilInstant", () => {
  it("writes a civil time in a zone as an instant with that zone's offset", () => {
    expect(civilInstant("2026-12-18", 525, "America/New_York")).toBe("2026-12-18T08:45:00-05:00");
    expect(civilInstant("2026-07-01", 0, "Europe/Berlin")).toBe("2026-07-01T00:00:00+02:00");
    expect(civilInstant("2026-12-18", 600, "UTC")).toBe("2026-12-18T10:00:00+00:00");
  });
});
