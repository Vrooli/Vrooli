import { describe, expect, it } from "vitest";
import { GOAL_COLORS, nextGoalColor, hoursFigure, landingLine, latenessOf, milestoneStates, notches, paceRange, pctOf } from "./goals";

describe("goal milestones", () => {
  const list = [
    { id: "a", title: "5 km", done: true },
    { id: "b", title: "10 km", done: false },
    { id: "c", title: "15 km", done: false },
    { id: "d", title: "Race", done: false },
  ];
  it("marks done milestones and the first open one as current", () => {
    expect(milestoneStates(list).map((m) => m.state)).toEqual(["done", "cur", "", ""]);
  });
  it("places a notch between each pair of milestones (v4)", () => {
    expect(notches(milestoneStates(list))).toEqual([{ left: 25, state: "done" }, { left: 50, state: "cur" }, { left: 75, state: "" }]);
    expect(notches([])).toEqual([]);
  });
});

describe("figures", () => {
  it("rounds basis points to clamped whole percents", () => {
    expect(pctOf(5822)).toBe(58);
    expect(pctOf(12000)).toBe(100);
    expect(pctOf(-5)).toBe(0);
  });
  it("shows hours whole, with one decimal only for small fractional values", () => {
    expect(hoursFigure(262)).toBe(4.4);
    expect(hoursFigure(240)).toBe(4);
    expect(hoursFigure(1560)).toBe(26);
  });
  it("words lateness as v4 does", () => {
    expect(latenessOf(3)).toEqual({ unit: "days", n: 3 });
    expect(latenessOf(6)).toEqual({ unit: "week" });
    expect(latenessOf(15)).toEqual({ unit: "weeks", n: 2 });
    expect(latenessOf(0)).toEqual({ unit: "days", n: 1 });
  });
  it("widens the pace slider to fit a stored pace above 14 h", () => {
    expect(paceRange(360)).toEqual({ min: 1, max: 14 });
    expect(paceRange(20 * 60)).toEqual({ min: 1, max: 20 });
  });
});

describe("landing line", () => {
  it("runs from today past the later of cautious and target, with month ticks", () => {
    const l = landingLine({ today: "2026-12-18", likely: "2027-02-06", cautious: "2027-02-20", target: "2027-01-31", daysEarly: -6 });
    expect(l.late).toBe(true);
    // 64 days to the cautious finish, plus the 8% tail.
    expect(l.cautious).toBeCloseTo((64 / (64 * 1.08)) * 100, 1);
    expect(l.likely).toBeLessThan(l.cautious);
    expect(l.target).toBeLessThan(l.likely);
    expect(l.months.map((m) => m.date)).toEqual(["2027-01-01", "2027-02-01"]);
    expect(l.months.every((m) => m.left > 0 && m.left < 100)).toBe(true);
  });
  it("extends to the target when it is after the cautious finish", () => {
    const l = landingLine({ today: "2026-12-18", likely: "2027-02-03", cautious: "2027-02-12", target: "2027-04-12", daysEarly: 68 });
    expect(l.late).toBe(false);
    expect(l.target).toBeCloseTo(100 / 1.08, 1);
  });
  it("has no flag without a target", () => {
    expect(landingLine({ today: "2026-12-18", likely: "2026-12-20", cautious: "2026-12-22", daysEarly: 0 }).target).toBeNull();
  });
});

describe("new goal colour", () => {
  it("takes the first colour no goal uses, then cycles", () => {
    expect(nextGoalColor(["var(--src-tasks)", "var(--src-health)"])).toBe("src-portfolio");
    expect(nextGoalColor(GOAL_COLORS.map((c) => `var(--${c})`))).toBe(GOAL_COLORS[0]);
  });
});
