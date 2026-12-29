import { describe, expect, it } from "vitest";
import type { WorkRow } from "./items";
import { agendaHours, civilNow, fitOf, groupToday, layoutAgenda, nextUp, type DayFigures, type Placement } from "./today";

const TODAY = "2026-12-18";

function day(over: Partial<DayFigures> = {}): DayFigures {
  return { date: TODAY, hours: 540, meetings: 60, planned: 180, buffer: 60, free: 240, dayOff: false, windows: [[540, 1080]], freeIntervals: [], ...over };
}

const row = (id: string, extra: Partial<WorkRow> = {}): WorkRow => ({ id, title: id, done: false, estimateMinutes: 30, ...extra });
const place = (id: string, date: string, start?: number, extra: Partial<Placement> = {}): Placement => ({
  allocationId: `a-${id}-${date}-${start ?? "any"}`, revision: 1n, workItemId: id, date, start, minutes: start === undefined ? 0 : 30,
  completed: false, sourceId: "planner.tasks", link: "", ...extra,
});

describe("fitOf projects the engine's figures", () => {
  it("fits: four parts in bar order, free from the engine, now on the bar", () => {
    const fit = fitOf(day(), 640);
    expect(fit.state).toBe("fits");
    expect(fit.parts).toEqual([{ key: "ev", minutes: 60 }, { key: "pl", minutes: 180 }, { key: "bu", minutes: 60 }, { key: "fr", minutes: 240 }]);
    expect(fit.free).toBe(240);
    expect([fit.dayStart, fit.dayEnd]).toEqual([540, 1080]);
    expect(fit.nowPct).toBeCloseTo((100 / 540) * 100);
  });

  it("over: free reads zero on the bar and over-by is the engine's", () => {
    const fit = fitOf(day({ free: -45 }), 600);
    expect(fit.state).toBe("over");
    expect(fit.overBy).toBe(45);
    expect(fit.parts.find((p) => p.key === "fr")?.minutes).toBe(0);
  });

  it("day off wins over the sums and keeps the default agenda hours", () => {
    const fit = fitOf(day({ dayOff: true, windows: [], hours: 0, free: 0 }), 600);
    expect(fit.state).toBe("off");
    expect(agendaHours(fit)).toEqual([8, 19]);
  });

  it("agenda runs one hour either side of your hours", () => {
    expect(agendaHours(fitOf(day(), 600))).toEqual([8, 19]);
    expect(agendaHours(fitOf(day({ windows: [[450, 1020]] }), 600))).toEqual([6, 18]);
  });

  it("keeps now inside the agenda even before your hours begin", () => {
    // 06:30 with 09:00–18:00 hours: the now line must not sit above the card.
    const fit = fitOf(day({ windows: [[540, 1080]] }), 390);
    expect(agendaHours(fit, 390)).toEqual([6, 19]);
    expect(agendaHours(fit, 390)[0]).toBeLessThanOrEqual(Math.floor(390 / 60));
  });

  it("clamps the now line to the agenda when it falls outside the range", () => {
    const layout = layoutAgenda({ startHour: 12, endHour: 13, blocks: [], freeIntervals: [], now: 60 });
    expect(layout.now?.top).toBe(0);
  });
});

describe("groupToday", () => {
  const rows = new Map([
    ["s1", row("s1")], ["s2", row("s2")], ["t1", row("t1")], ["t2", row("t2")], ["a1", row("a1")], ["d1", row("d1")],
    ["later", row("later")], ["dropped", row("dropped")], ["m1", row("m1")],
  ]);
  const rowOf = (id: string) => (id === "dropped" ? undefined : rows.get(id));

  it("sorts slipped, scheduled, any time and done", () => {
    const g = groupToday({
      today: TODAY,
      rowOf,
      finishedToday: [row("f1", { done: true })],
      placements: [
        place("s1", "2026-12-09", 600), place("s1", "2026-12-10", 600), // two misses → one row, latest day
        place("s2", "2026-12-15"),
        place("later", "2026-12-14", 600), place("later", "2026-12-21", 600), // booked again: not slipped
        place("dropped", "2026-12-12", 600), // no longer open
        place("t2", TODAY, 840), place("t1", TODAY, 570),
        place("a1", TODAY),
        place("d1", TODAY, 420, { completed: true }),
      ],
    });
    expect(g.slipped.map((e) => [e.row.id, e.row.slippedFrom])).toEqual([["s1", "2026-12-10"], ["s2", "2026-12-15"]]);
    expect(g.scheduled.map((e) => [e.row.id, e.row.start])).toEqual([["t1", 570], ["t2", 840]]);
    expect(g.anyTime.map((e) => e.row.id)).toEqual(["a1"]);
    expect(g.done.map((e) => [e.row.id, e.row.done])).toEqual([["d1", true], ["f1", true]]);
    expect(nextUp(g.scheduled, 600)?.row.id).toBe("t2");
  });

  it("uses the server's latest reserved day for bookings past the read range", () => {
    const g = groupToday({ today: TODAY, rowOf, finishedToday: [], placements: [place("s1", "2026-12-10", 600)], latestReserved: () => "2027-02-01" });
    expect(g.slipped).toEqual([]);
  });

  it("keeps a server-missed block even when its work was booked again, and says where it moved", () => {
    const g = groupToday({
      today: TODAY,
      rowOf,
      finishedToday: [],
      placements: [place("m1", "2026-12-16", 600, { missed: true }), place("m1", TODAY, 900)],
    });
    expect(g.slipped.map((e) => [e.row.id, e.row.slippedFrom, e.row.slippedTo?.date, e.row.slippedTo?.start]))
      .toEqual([["m1", "2026-12-16", TODAY, 900]]);
    expect(g.scheduled.map((e) => e.row.id)).toEqual(["m1"]);
  });

  it("derives where a miss moved from the server's latest reserved day when no block is in range", () => {
    const g = groupToday({
      today: TODAY,
      rowOf,
      finishedToday: [],
      placements: [place("m1", "2026-12-16", 600, { missed: true })],
      latestReserved: () => "2027-01-04",
    });
    expect(g.slipped.map((e) => e.row.slippedTo)).toEqual([{ date: "2027-01-04" }]);
  });
});

describe("layoutAgenda", () => {
  it("offers free time from now on, skips short gaps, and paints events before work", () => {
    const l = layoutAgenda({
      startHour: 8, endHour: 19, now: 640,
      freeIntervals: [[540, 600], [660, 675], [700, 840]],
      blocks: [
        { key: "w", kind: "work", title: "Plan", start: 570, end: 660, ref: "w" },
        { key: "e", kind: "event", title: "Stand-up", start: 540, end: 570, ref: "e", color: "var(--src-work)" },
      ],
    });
    expect(l.hours).toHaveLength(12);
    expect(l.gaps.map((g) => [g.start, g.end])).toEqual([[700, 840]]);
    expect(l.blocks.map((b) => b.key)).toEqual(["e", "w"]);
    expect(l.blocks[0]?.oneLine).toBe(true);
    expect(l.now?.top).toBeCloseTo((640 - 480) * 1.15);
  });
});

describe("civilNow", () => {
  it("reads the date and minute in the workspace's zone", () => {
    const at = new Date("2026-12-18T23:30:00Z");
    expect(civilNow(at, "UTC")).toEqual({ date: "2026-12-18", minute: 1410 });
    expect(civilNow(at, "Asia/Tokyo")).toEqual({ date: "2026-12-19", minute: 510 });
  });
});
