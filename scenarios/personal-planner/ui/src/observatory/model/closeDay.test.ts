import { describe, expect, it } from "vitest";
import { closeDayReducer, INITIAL, mondayAfter, movesOf, targetDate, tomorrowFreeAfter, type CloseDayAction, type LeftItem } from "./closeDay";

const TODAY = "2026-12-18"; // a Friday
const item = (id: string, minutes: number): LeftItem => ({ workItemId: id, allocationId: `a-${id}`, revision: 1n, workRevision: 3n, minutes, title: id });
const LEFT = [item("brief", 45), item("groceries", 30), item("aquila", 20), item("dentist", 5)];
const run = (...actions: CloseDayAction[]) => actions.reduce(closeDayReducer, INITIAL);

describe("close the day", () => {
  it("walks three steps and stays within them", () => {
    expect(run({ type: "step", step: 1 }).step).toBe(1);
    expect(run({ type: "step", step: 5 }).step).toBe(2);
    expect(run({ type: "step", step: -1 }).step).toBe(0);
  });

  it("sends everything to tomorrow by default, as v4 preselects", () => {
    const moves = movesOf(INITIAL, LEFT, TODAY);
    expect(moves.map((m) => m.kind)).toEqual(["carry", "carry", "carry", "carry"]);
    expect(moves.every((m) => m.kind === "carry" && m.date === "2026-12-19" && m.reason === "deprioritized")).toBe(true);
  });

  it("maps each destination to its command", () => {
    const s = run(
      { type: "dest", id: "brief", dest: "monday" },
      { type: "pick", id: "groceries", date: "2026-12-23" },
      { type: "dest", id: "aquila", dest: "inbox" },
      { type: "dest", id: "dentist", dest: "drop" },
      { type: "reason", id: "brief", reason: "underestimated" },
    );
    const moves = movesOf(s, LEFT, TODAY);
    expect(moves).toEqual([
      { kind: "carry", item: LEFT[0], date: "2026-12-21", reason: "underestimated" },
      { kind: "carry", item: LEFT[1], date: "2026-12-23", reason: "deprioritized" },
      { kind: "inbox", item: LEFT[2] },
      { kind: "drop", item: LEFT[3] },
    ]);
  });

  it("toggles a reason off with a second press", () => {
    const s = run({ type: "reason", id: "brief", reason: "blocked" }, { type: "reason", id: "brief", reason: "blocked" });
    expect(s.reason.brief).toBeUndefined();
  });

  it("skips a pick until a day is chosen", () => {
    const s = run({ type: "dest", id: "brief", dest: "pick" });
    expect(targetDate(s, "brief", TODAY)).toBeNull();
    expect(movesOf(s, LEFT, TODAY).some((m) => m.item.workItemId === "brief")).toBe(false);
  });

  it("finds the next Monday, even from a Monday or Sunday", () => {
    expect(mondayAfter("2026-12-18")).toBe("2026-12-21");
    expect(mondayAfter("2026-12-21")).toBe("2026-12-28");
    expect(mondayAfter("2026-12-20")).toBe("2026-12-21");
  });

  it("previews tomorrow's free time less what lands there", () => {
    const s = run({ type: "dest", id: "brief", dest: "monday" }, { type: "dest", id: "dentist", dest: "drop" });
    expect(tomorrowFreeAfter(240, movesOf(s, LEFT, TODAY), TODAY)).toBe(240 - 30 - 20);
  });

  it("keeps the note and resets", () => {
    const s = run({ type: "note", note: "Ran long" });
    expect(s.note).toBe("Ran long");
    expect(closeDayReducer(s, { type: "reset" })).toBe(INITIAL);
  });
});
