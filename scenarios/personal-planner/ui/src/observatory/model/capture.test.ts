import { describe, expect, it } from "vitest";
import {
  ADDABLE_CHIPS, captureCommand, dayChoices, fitVerdict, matchingPages, nextEditableChip, readCapture, removeChip, repeatWeekdays, setChip,
} from "./capture";

const today = "2026-12-18"; // a Friday
const ctx = { today, goals: [{ id: "g1", title: "Ship Planner R1" }, { id: "g2", title: "Land the first freelance client" }] };
const read = (text: string, overrides = {}) => readCapture(text, overrides, ctx);

describe("capture chips", () => {
  it("offers today and the next seven days", () => {
    expect(dayChoices(today)).toEqual(["2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"]);
  });

  it("walks the addable chips with Tab and wraps", () => {
    const seen = [nextEditableChip(null)];
    for (let i = 0; i < ADDABLE_CHIPS.length; i++) seen.push(nextEditableChip(seen[seen.length - 1] ?? null));
    expect(seen).toEqual(["day", "time", "len", "goal", "day"]);
  });

  it("strikes typed words when their chip is removed, and forgets a picked chip", () => {
    const typed = read("call mum tomorrow");
    const struck = removeChip({}, typed.tokens, "day");
    expect(read("call mum tomorrow", struck).chips.day).toBeUndefined();
    expect(read("call mum tomorrow", struck).title).toBe("Call mum tomorrow");

    const picked = setChip({}, "time", 600);
    expect(read("call mum", picked).chips.time).toEqual({ value: 600, auto: false });
    expect(read("call mum", removeChip(picked, read("call mum").tokens, "time")).chips.time).toBeUndefined();
  });

  it("lets a picked value replace a typed one", () => {
    const s = read("lunch tue 1pm", setChip({}, "time", 750));
    expect(s.chips.time).toEqual({ value: 750, auto: false });
  });
});

describe("what Enter does", () => {
  it("sends a capture with no day to the Inbox, keeping goal, due and length", () => {
    expect(captureCommand(read("write offer terms 2h #freelance by jan 15"), today)).toEqual({
      title: "Write offer terms", minutes: 120, goalId: "g2", dueDate: "2027-01-15",
    });
  });

  it("reserves a day: timed with a time, date-only without, 30 min by default", () => {
    expect(captureCommand(read("lunch with lia tue 1pm 1h"), today)).toMatchObject({ title: "Lunch with Lia", minutes: 60, placement: { date: "2026-12-22", start: 780 } });
    expect(captureCommand(read("pay rent tomorrow"), today)).toMatchObject({ minutes: 30, placement: { date: "2026-12-19" } });
    expect(captureCommand(read("pay rent tomorrow"), today)).not.toHaveProperty("placement.start");
  });

  it("turns a repeating capture into a routine, and asks for a time first", () => {
    expect(captureCommand(read("stretch every monday"), today)).toBe("repeatNeedsTime");
    expect(captureCommand(read("stretch every monday 7am 15m"), today)).toMatchObject({
      title: "Stretch", minutes: 15, repeat: { weekdays: [1], startDate: today, start: 420 },
    });
  });

  it("does nothing without a title", () => {
    expect(captureCommand(read("tomorrow 3pm"), today)).toBe("empty");
  });

  it("maps repeat words to ISO weekdays", () => {
    expect(repeatWeekdays("every day", today)).toEqual([1, 2, 3, 4, 5, 6, 7]);
    expect(repeatWeekdays("every thursday", today)).toEqual([4]);
    expect(repeatWeekdays("every sun", today)).toEqual([7]);
    expect(repeatWeekdays("every week", today)).toEqual([5]);
  });
});

describe("fit verdict", () => {
  const busy = [{ title: "Call with Dana", start: 600, end: 660 }];
  it("names the first overlap for a timed capture", () => {
    expect(fitVerdict({ free: 300, busy, start: 630, minutes: 30 })).toEqual({ kind: "overlap", title: "Call with Dana", start: 600, end: 660 });
  });
  it("touching edges do not overlap", () => {
    expect(fitVerdict({ free: 300, busy, start: 660, minutes: 30 })).toEqual({ kind: "freeThen", keeps: 270 });
    expect(fitVerdict({ free: 20, busy, start: 540, minutes: 60 })).toEqual({ kind: "freeThen", keeps: 0 });
  });
  it("compares an untimed capture with the day's free minutes", () => {
    expect(fitVerdict({ free: 45, busy, minutes: 45 })).toEqual({ kind: "fits", free: 45 });
    expect(fitVerdict({ free: 45, busy, minutes: 60 })).toEqual({ kind: "full", over: 15 });
  });
});

describe("go to", () => {
  const pages = [{ label: "Today" }, { label: "Inbox" }, { label: "Calendar" }, { label: "Settings" }];
  it("matches page names by prefix, with or without 'go to'", () => {
    expect(matchingPages("cal", pages)).toEqual([{ label: "Calendar" }]);
    expect(matchingPages("go to In", pages)).toEqual([{ label: "Inbox" }]);
    expect(matchingPages("lunch", pages)).toEqual([]);
  });
});
