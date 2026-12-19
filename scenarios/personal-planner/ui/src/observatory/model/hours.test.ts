import { describe, expect, it } from "vitest";
import {
  anchorOf, changedDays, copyMondayToWeekdays, dayAt, defaultWeekHours, keyDirection, pullNearestEnd, roundToStep, stepDay, weekFromSpans,
} from "./hours";

describe("your hours editor", () => {
  it("steps an end by 15 minutes, or an hour with Shift, and moves the whole day from the span", () => {
    const h = { on: true, start: 540, end: 1080 };
    expect(stepDay(h, "end", 1, false)).toEqual({ on: true, start: 540, end: 1095 });
    expect(stepDay(h, "start", -1, true)).toEqual({ on: true, start: 480, end: 1080 });
    expect(stepDay(h, "move", 1, false)).toEqual({ on: true, start: 555, end: 1095 });
    expect(stepDay({ on: true, start: 300, end: 600 }, "move", -1, true)).toEqual({ on: true, start: 300, end: 600 });
  });

  it("reads arrow keys as directions and ignores other keys", () => {
    expect(keyDirection("ArrowRight")).toBe(1);
    expect(keyDirection("ArrowUp")).toBe(1);
    expect(keyDirection("ArrowLeft")).toBe(-1);
    expect(keyDirection("ArrowDown")).toBe(-1);
    expect(keyDirection("Tab")).toBe(0);
  });

  it("pulls the nearer end to a pressed point, snapping to other days", () => {
    const week = defaultWeekHours();
    week[3] = { on: true, start: 600, end: 1080 };
    expect(pullNearestEnd(week, 3, 545)).toEqual({ mode: "start", hours: { on: true, start: 540, end: 1080 } });
    expect(pullNearestEnd(week, 3, 1200)).toEqual({ mode: "end", hours: { on: true, start: 600, end: 1200 } });
  });

  it("points the bubble at the moved edge or the middle", () => {
    const h = { on: true, start: 540, end: 1080 };
    expect([anchorOf(h, "start"), anchorOf(h, "end"), anchorOf(h, "move")]).toEqual([540, 1080, 810]);
    expect(roundToStep(547)).toBe(540);
  });

  it("copies Monday, or Monday's day off, to Tuesday through Friday only", () => {
    const week = defaultWeekHours();
    week[0] = { on: true, start: 420, end: 1140 };
    const copied = copyMondayToWeekdays(week);
    expect(copied.slice(1, 5).every((h) => h.start === 420 && h.end === 1140 && h.on)).toBe(true);
    expect(copied[5]).toEqual(week[5]);
    week[0] = { on: false, start: 540, end: 1080 };
    expect(copyMondayToWeekdays(week).slice(1, 5).every((h) => !h.on)).toBe(true);
  });

  it("lists only the days whose working span changed; an off day's remembered span is not a change", () => {
    const before = defaultWeekHours();
    const after = before.map((h, i) => (i === 2 ? { ...h, end: 1140 } : i === 6 ? { ...h, start: 480 } : h));
    expect(changedDays(before, after)).toEqual([2]);
  });

  it("builds the week from stored spans: outer bounds per day, off days remember their span", () => {
    const week = weekFromSpans([{ day: 0, start: 540, end: 720 }, { day: 0, start: 780, end: 1020 }, { day: 4, start: 600, end: 900 }]);
    expect(dayAt(week, 0)).toEqual({ on: true, start: 540, end: 1020 });
    expect(dayAt(week, 4)).toEqual({ on: true, start: 600, end: 900 });
    expect(dayAt(week, 1)).toEqual({ on: false, start: 540, end: 1080 });
    expect(dayAt(week, 6)).toEqual({ on: false, start: 600, end: 840 });
  });
});
