// [REQ:PLAN-P0-006]
import { describe, expect, it } from "vitest";
import { readCapture } from "./capture";
import { editDay, openDayAt, snapEdge, defaultWeekHours, weeklySummary } from "./hours";
import { freeGaps, laneLayout, segmentsOn } from "./layout";
import { addDays, hm, clock, monthGrid, weekOf } from "./time";
import { skyAt, sunTimes } from "../sky/sun";

const ctx = { today: "2026-12-18", goals: [{ id: "g1", title: "Ship Planner R1" }, { id: "g2", title: "Land the first freelance client" }] };

describe("capture", () => {
  it("turns a sentence into a clean title and chips", () => {
    const s = readCapture("lunch with lia tue 1pm 1h", {}, ctx);
    expect(s.title).toBe("Lunch with Lia");
    expect(s.chips.day?.value).toBe("2026-12-22");
    expect(s.chips.time?.value).toBe(780);
    expect(s.chips.len?.value).toBe(60);
  });

  it("drops the connector left before a removed phrase, and only that one", () => {
    expect(readCapture("plan for the trip at 3pm", {}, ctx).title).toBe("Plan for the trip");
    expect(readCapture("lunch with lia at on tuesday", {}, ctx).title).toBe("Lunch with Lia");
  });

  it("gives dismissed words back to the title", () => {
    const s = readCapture("call mum tomorrow", { day: "dismissed" }, ctx);
    expect(s.title).toBe("Call mum tomorrow");
    expect(s.chips.day).toBeUndefined();
  });

  it("links a goal by any title word prefix and reads a due date", () => {
    const s = readCapture("write offer terms 2h #freelance by jan 4", {}, ctx);
    expect(s.chips.goal?.value).toBe("g2");
    expect(s.chips.due?.value).toBe("2027-01-04");
    expect(s.title).toBe("Write offer terms");
  });

  it("reads weekdays as the next one strictly after today", () => {
    expect(readCapture("x fri", {}, ctx).chips.day?.value).toBe("2026-12-25");
    expect(readCapture("x sat", {}, ctx).chips.day?.value).toBe("2026-12-19");
  });
});

describe("your hours", () => {
  it("keeps a day at least an hour long and on the track", () => {
    const h = { on: true, start: 540, end: 1080 };
    expect(editDay(h, "start", 1060).start).toBe(1020);
    expect(editDay(h, "end", 2000).end).toBe(1380);
    expect(editDay(h, "move", 1000)).toEqual({ on: true, start: 840, end: 1380 });
  });

  it("pulls an edge to another day's edge when close", () => {
    const week = defaultWeekHours();
    expect(snapEdge(1088, week, 0)).toEqual({ value: 1080, matched: true });
    expect(snapEdge(1100, week, 0)).toEqual({ value: 1095, matched: false });
  });

  it("opens an off day around the pressed time with its remembered length", () => {
    expect(openDayAt({ on: false, start: 600, end: 840 }, 722)).toEqual({ on: true, start: 600, end: 840 });
  });

  it("summarises the week after the buffer", () => {
    expect(weeklySummary(defaultWeekHours(), 60)).toEqual({ total: 2700, days: 5, plannablePerDay: 480 });
  });
});

describe("layout", () => {
  it("splits overnight items across midnight", () => {
    const items = [{ date: "2026-12-17", start: 1350, end: 1780 }];
    expect(segmentsOn(items, "2026-12-17")[0]).toMatchObject({ start: 1350, end: 1440, continues: true });
    expect(segmentsOn(items, "2026-12-18")[0]).toMatchObject({ start: 0, end: 340, fromPreviousDay: true });
  });

  it("puts overlapping blocks side by side", () => {
    const laid = laneLayout([{ start: 540, end: 600 }, { start: 570, end: 630 }, { start: 700, end: 720 }]);
    expect(laid.map((b) => [b.lane, b.lanes])).toEqual([[0, 2], [1, 2], [0, 1]]);
  });

  it("lists gaps of at least 20 minutes", () => {
    expect(freeGaps([[540, 570], [580, 660]], 540, 720)).toEqual([[660, 720]]);
  });
});

describe("time", () => {
  it("formats clocks and walks dates", () => {
    expect(hm(1505)).toBe("01:05");
    expect(clock(-427)).toBe("7:07");
    expect(clock(3909)).toBe("1:05:09");
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
    expect(weekOf("2026-12-18")[0]).toBe("2026-12-14");
    expect(monthGrid("2026-12-18").slice(0, 2)).toEqual(["2026-11-30", "2026-12-01"]);
  });
});

describe("sky", () => {
  it("finds daylight in New York in December", () => {
    const t = sunTimes(new Date(2026, 11, 18, 12), 40.71, -74);
    expect(t.kind).toBe("normal");
    const noon = skyAt(new Date(2026, 11, 18, 12), { name: "", lat: 40.71, lon: -74, source: "timezone" });
    expect(noon.next?.to).toBe("night");
  });
});
