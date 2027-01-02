import { describe, expect, it } from "vitest";
import { CalendarFeedItemKind } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { capacityDay, feedItem } from "../pages/calendar/calendarTestKit";
import { calItemOf, dayLoadOf, isUnscheduled, sessionMinutes } from "./calendar";
import type { WorkRecord } from "./work";

const work = (over: Partial<WorkRecord>): WorkRecord => ({
  id: "w1", title: "Write offer terms", notes: "", estimate: 60, original: 60, revision: 1n, readOnly: false, done: false, triage: "planned",
  sourceId: "planner.tasks", sourceLabel: "", steps: { total: 0, done: 0 }, ...over,
});

describe("calItemOf", () => {
  it("runs an overnight item past midnight on its start day", () => {
    const job = calItemOf(feedItem({ kind: CalendarFeedItemKind.ACTIVITY, startLocalDate: "2026-12-17", startMinute: 1350, endLocalDate: "2026-12-18", endMinute: 340 }));
    expect(job).toMatchObject({ kind: "activity", date: "2026-12-17", start: 1350, end: 1780 });
  });
  it("keeps a date-only item's exclusive end date and no minutes", () => {
    const tag = calItemOf(feedItem({ kind: CalendarFeedItemKind.DATE_TAG, dateOnly: true, startLocalDate: "2026-12-18", endLocalDate: "2026-12-20", startMinute: 0, endMinute: 0 }));
    expect(tag).toMatchObject({ kind: "dateTag", dateOnly: true, start: 0, end: 0, endDate: "2026-12-20" });
  });
});

describe("dayLoadOf", () => {
  it("copies the capacity engine's figures and never shows negative free time", () => {
    expect(dayLoadOf(capacityDay("2026-12-18"))).toEqual({ date: "2026-12-18", total: 540, meetings: 60, planned: 90, buffer: 60, free: 330, overBy: 0, dayOff: false, windows: [[540, 1080]], protected: 45, freeIntervals: [[780, 900]] });
    const over = dayLoadOf(capacityDay("2026-12-19", { wholeDay: { availabilityMinutes: 300, plannedOccupancyMinutes: 400, reserveMinutes: 0, safeSpareMinutes: -100 }, overByMinutes: 100 }));
    expect(over).toMatchObject({ free: 0, overBy: 100 });
  });
});

describe("isUnscheduled", () => {
  const today = "2026-12-18";
  it("lists planned open work with no reservation or only a past one", () => {
    expect(isUnscheduled(work({}), today)).toBe(true);
    expect(isUnscheduled(work({ latestReserved: "2026-12-17" }), today)).toBe(true);
    expect(isUnscheduled(work({ latestReserved: today }), today)).toBe(false);
  });
  it("leaves out finished, undecided, someday and dropped work", () => {
    expect(isUnscheduled(work({ done: true }), today)).toBe(false);
    for (const triage of ["inbox", "someday", "dropped"] as const) expect(isUnscheduled(work({ triage }), today)).toBe(false);
  });
});

describe("sessionMinutes", () => {
  it("keeps one session whole and splits two on five-minute steps", () => {
    expect(sessionMinutes(60, 1)).toEqual([60]);
    expect(sessionMinutes(60, 2)).toEqual([30, 30]);
    expect(sessionMinutes(50, 2)).toEqual([25, 25]);
    expect(sessionMinutes(45, 2)).toEqual([25, 20]);
  });
});
