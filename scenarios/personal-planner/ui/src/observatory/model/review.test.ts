import { describe, expect, it } from "vitest";
import { nth } from "./testing";
import { donutArcs, gridStep, nextWeekOf, swarm, trend, weekChart, weekStory, type WeekDay } from "./review";

const WEEK: WeekDay[] = [
  { date: "2026-12-14", planned: 300, focus: 200, logged: 50, today: false },
  { date: "2026-12-15", planned: 360, focus: 310, logged: 100, today: false },
  { date: "2026-12-16", planned: 240, focus: 100, logged: 30, today: false },
  { date: "2026-12-17", planned: 330, focus: 250, logged: 50, today: false },
  { date: "2026-12-18", planned: 375, focus: 160, logged: 40, today: true },
];

describe("week chart", () => {
  it("keeps v4's 0–8 h scale for an ordinary week and coarsens for long days", () => {
    expect(gridStep(410)).toBe(120);
    expect(gridStep(700)).toBe(180);
  });
  it("lays out bars as v4 does: planned behind, done to the plan, hatch above it", () => {
    const c = weekChart(WEEK, "desktop", 258);
    expect(c.grid.map((g) => g.minutes)).toEqual([0, 120, 240, 360, 480]);
    expect(nth(c.grid, 0).y).toBe(216); // H − bottom
    expect(nth(c.grid, 4).y).toBe(22); // top
    const slot = (640 - 40 - 10) / 5;
    expect(nth(c.bars, 0).cx).toBeCloseTo(40 + slot / 2);
    expect(nth(c.bars, 0).done.w).toBe(54);
    expect(nth(c.bars, 0).planned.w).toBe(66);
    expect(nth(c.bars, 0).over).toBeNull();
    // Tuesday ran 50 min over: the hatch spans from the plan line to the total, plus the 6 px tuck.
    const tue = nth(c.bars, 1);
    expect(tue.over).not.toBeNull();
    expect(tue.over?.y).toBeCloseTo(22 + (1 - 410 / 480) * 194);
    expect(tue.over?.h).toBeCloseTo((50 / 480) * 194 + 6);
    expect(tue.done.h).toBeCloseTo((360 / 480) * 194);
    expect(c.avg?.y).toBeCloseTo(22 + (1 - 258 / 480) * 194);
  });
  it("uses the phone dimensions on phone", () => {
    const c = weekChart(WEEK, "phone", null);
    expect([c.w, c.h, c.left]).toEqual([380, 240, 34]);
    expect(c.avg).toBeNull();
  });
  it("tells which days ran over and which fell short", () => {
    expect(weekStory(WEEK)).toEqual({ over: [{ date: "2026-12-15", minutes: 50 }], short: ["2026-12-16"] });
  });

  it("counts work on a day with no plan as over plan, as the engine's day count does", () => {
    const unplanned: WeekDay = { date: "2026-12-14", planned: 0, focus: 60, logged: 18, today: false };
    expect(weekStory([unplanned]).over).toEqual([{ date: "2026-12-14", minutes: 78 }]);
  });
});

describe("donut", () => {
  it("splits the circle by minutes with a small gap and skips empty parts", () => {
    const { arcs, total } = donutArcs([{ key: "a", minutes: 300, color: "x" }, { key: "b", minutes: 0, color: "y" }, { key: "c", minutes: 100, color: "z" }]);
    const c = 2 * Math.PI * 62;
    expect(total).toBe(400);
    expect(arcs.map((a) => a.key)).toEqual(["a", "c"]);
    expect(nth(arcs, 0).dash).toBe(`${0.75 * c - 3} ${c}`);
    expect(nth(arcs, 1).offset).toBeCloseTo(-0.75 * c);
  });
  it("draws nothing for an empty week", () => {
    expect(donutArcs([]).arcs).toEqual([]);
  });
});

describe("beeswarm", () => {
  const rows = [{ kind: "deep", count: 4, median: 1.25, lower: 1.1, upper: 1.4, ratios: [1.25, 1.25, 1.25, 3].map((ratio, i) => ({ id: `d${i}`, title: `t${i}`, ratio })) }];
  it("puts 1× in the middle of a log 0.5×–2× axis and the ±tolerance zone around it", () => {
    const s = swarm(rows, 0.2);
    const mid = 96 + (620 - 96 - 14) / 2;
    expect(s.ideal).toBeCloseTo(mid);
    expect(s.ticks.map((t) => t.value)).toEqual([0.5, 0.75, 1, 1.5, 2]);
    expect(s.zone.x).toBeLessThan(mid);
    expect(s.zone.x + s.zone.w).toBeGreaterThan(mid);
  });
  it("separates equal ratios vertically, alternating down then up in 6.5 px steps until 9 px clear (v4)", () => {
    const row = nth(swarm(rows, 0.2).rows, 0);
    expect(row.dots.slice(0, 3).map((d) => d.cy - row.cy)).toEqual([0, 13, -13]);
    expect(new Set(row.dots.slice(0, 3).map((d) => d.cx)).size).toBe(1);
  });
  it("clamps outliers to the axis and colours by the band", () => {
    const row = nth(swarm(rows, 0.2).rows, 0);
    expect(nth(row.dots, 3).cx).toBeCloseTo(620 - 14);
    expect(row.dots.map((d) => d.tone)).toEqual(["over", "over", "over", "over"]);
    expect(nth(swarm([{ ...nth(rows, 0), ratios: [{ id: "x", title: "x", ratio: 0.7 }, { id: "y", title: "y", ratio: 1.1 }] }], 0.2).rows, 0).dots.map((d) => d.tone)).toEqual(["under", "close"]);
  });
});

describe("trend", () => {
  it("draws v4's smooth line within a 40–90% band", () => {
    const t = trend([58, 61, 63, 62, 68, 72].map((pct, i) => ({ week: `w${i}`, pct })));
    expect(t.grid.map((g) => g.pct)).toEqual([50, 70, 90]);
    expect(t.line.startsWith("M8 ")).toBe(true);
    expect(t.line.match(/C/g)).toHaveLength(5);
    expect(t.points.map((p) => p.label)).toEqual([true, false, true, false, true, false]);
    expect(t.points.at(-1)?.x).toBe(288);
  });
  it("widens the band for weeks outside it and centres a single week", () => {
    const t = trend([{ week: "w", pct: 25 }]);
    expect(nth(t.grid, 0).pct).toBe(30);
    expect(nth(t.points, 0).x).toBe(148);
  });
});

describe("next week", () => {
  it("adds up working days and names the span", () => {
    const day = (date: string, dayOff = false) => ({ date, dayOff, hours: dayOff ? 0 : 372, busy: 72, buffer: 60, toPlan: 240, planned: 84 });
    const w = nextWeekOf([day("2026-12-21"), day("2026-12-22"), day("2026-12-23"), day("2026-12-24"), day("2026-12-25"), day("2026-12-26", true), day("2026-12-27", true)]);
    expect([w.first, w.last, w.contiguous]).toEqual(["2026-12-21", "2026-12-25", true]);
    expect([w.hours, w.busy, w.buffer, w.toPlan, w.planned]).toEqual([1860, 360, 300, 1200, 420]);
    expect(nextWeekOf([day("2026-12-21"), day("2026-12-22", true), day("2026-12-23")]).contiguous).toBe(false);
  });
});
