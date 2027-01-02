import { describe, expect, it } from "vitest";
import type { DayLoad } from "../model/calendar";
import { dayFiguresOf } from "./today";

const load = (over: Partial<DayLoad> = {}): DayLoad => ({
  date: "2026-12-18", total: 540, protected: 60, meetings: 60, planned: 180, buffer: 60, free: 180, overBy: 0, dayOff: false,
  windows: [[540, 1080]], freeIntervals: [[720, 840]], ...over,
});

describe("dayFiguresOf", () => {
  it("reads your hours net of protected time and keeps the engine's gaps", () => {
    expect(dayFiguresOf(load())).toEqual({
      date: "2026-12-18", hours: 480, meetings: 60, planned: 180, buffer: 60, free: 180, dayOff: false,
      windows: [[540, 1080]], freeIntervals: [[720, 840]],
    });
  });
  it("reads free as negative by the engine's over-by amount", () => {
    expect(dayFiguresOf(load({ free: 0, overBy: 45 })).free).toBe(-45);
  });
});
