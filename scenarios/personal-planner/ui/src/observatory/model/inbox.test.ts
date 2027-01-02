import { describe, expect, it } from "vitest";
import {
  capturedPhrase, dayChipOf, decisionsOf, dragDecision, groupInbox, MENU_ACTIONS, needsEstimate, ROW_ACTIONS, stackKey, stackProgress, stampOpacity, suggestTriage,
  type InboxEntry,
} from "./inbox";

const TODAY = "2026-12-18";
const ALL = ["today", "sched", "goal", "someday", "drop"] as InboxEntry["allowed"];
const src = (id: string) => ({ id, name: id, color: `var(--src-${id})`, kind: "me" as const });

function entry(key: string, extra: Partial<InboxEntry> = {}): InboxEntry {
  return { key, kind: "work", id: key, title: key, mine: true, source: src("planner.tasks"), late: false, allowed: ALL, ...extra };
}

describe("groupInbox", () => {
  const entries = [
    entry("i1"), entry("i2"),
    entry("p1", { mine: false, source: src("app:portfolio") }),
    entry("n1", { mine: false, source: src("app:nooch") }), entry("p2", { mine: false, source: src("app:portfolio") }),
  ];
  it("groups by source in server order", () => {
    expect(groupInbox(entries, "all").map((g) => [g.key, g.entries.map((e) => e.key)])).toEqual([
      ["mine", ["i1", "i2"]], ["app:portfolio", ["p1", "p2"]], ["app:nooch", ["n1"]],
    ]);
  });
  it("filters by tab", () => {
    expect(groupInbox(entries, "mine").map((g) => g.key)).toEqual(["mine"]);
    expect(groupInbox(entries, "apps").map((g) => g.key)).toEqual(["app:portfolio", "app:nooch"]);
  });
});

describe("suggestTriage", () => {
  it("late work goes to today with how late it is", () => {
    expect(suggestTriage(entry("x", { date: "2026-12-09", late: true }), TODAY, 60)).toEqual({ action: "today", why: { key: "late", values: { n: 9 } } });
  });
  it("due tomorrow → today; a later date → schedule; an asked time → schedule", () => {
    expect(suggestTriage(entry("x", { date: "2026-12-19" }), TODAY, 0)?.why.key).toBe("dueTomorrow");
    expect(suggestTriage(entry("x", { date: "2026-12-21" }), TODAY, 0)).toMatchObject({ action: "sched", why: { key: "wantedBy" } });
    expect(suggestTriage(entry("x", { date: "2026-12-22", start: 780 }), TODAY, 0)).toMatchObject({ action: "sched", why: { key: "askedTime" } });
  });
  it("small work that fits today's free time → today", () => {
    expect(suggestTriage(entry("x", { estimate: 15 }), TODAY, 120)).toMatchObject({ action: "today", why: { key: "fitsToday" } });
    expect(suggestTriage(entry("x", { estimate: 15 }), TODAY, 10)?.action).toBe("someday");
  });
  it("only suggests what the item allows", () => {
    const limited = entry("x", { date: "2026-12-09", late: true, allowed: ["someday", "drop"] });
    expect(suggestTriage(limited, TODAY, 60)?.action).toBe("someday");
    expect(suggestTriage(entry("x", { allowed: ["drop"] }), TODAY, 60)).toBeNull();
  });
  it("filed under a goal → goal; nothing at all → someday", () => {
    expect(suggestTriage(entry("x", { goalId: "g1" }), TODAY, null)?.action).toBe("goal");
    expect(suggestTriage(entry("x"), TODAY, null)).toMatchObject({ action: "someday", why: { key: "loose" } });
  });
});

describe("one at a time", () => {
  it("maps letters and arrows to decisions", () => {
    expect(["t", "S", "g", "l", "d", "ArrowRight", "ArrowLeft", "ArrowUp", "Backspace", "x"].map(stackKey))
      .toEqual(["today", "sched", "goal", "someday", "drop", "today", "someday", "sched", "drop", null]);
    expect(["k", "r", "a"].map(stackKey)).toEqual(["keep", "release", "accept"]);
  });
  it("decides a drag past 110 px and springs back otherwise", () => {
    expect(dragDecision(120, 0)).toBe("today");
    expect(dragDecision(-120, 0)).toBe("someday");
    expect(dragDecision(20, -130)).toBe("sched");
    expect(dragDecision(60, -60)).toBeNull();
  });
  it("fades stamps in with the drag", () => {
    expect(stampOpacity(60, 0)).toEqual({ r: 0.5, l: 0, u: 0 });
    expect(stampOpacity(0, -240)).toEqual({ r: 0, l: 0, u: 1 });
  });
  it("counts progress across the session", () => {
    expect(stackProgress(3, 1)).toEqual({ done: 1, total: 4, pct: 25 });
    expect(stackProgress(0, 0).pct).toBe(100);
  });
  it("phrases when something was captured", () => {
    expect([TODAY, "2026-12-17", "2026-12-16"].map((d) => capturedPhrase(d, TODAY))).toEqual(["today", "yesterday", "date"]);
  });
});

describe("dayChipOf", () => {
  it("tells a requested day from your own deadline", () => {
    expect(dayChipOf(entry("x", { date: "2026-12-19" }), TODAY)).toEqual({ kind: "dateOnly", date: "2026-12-19", warn: false });
    expect(dayChipOf(entry("x", { date: "2026-12-09", late: true }), TODAY)).toEqual({ kind: "wasDue", date: "2026-12-09", warn: true });
    expect(dayChipOf(entry("x", { due: "2027-01-04" }), TODAY)).toEqual({ kind: "due", date: "2027-01-04", warn: false });
    expect(dayChipOf(entry("x", { due: "2026-12-10" }), TODAY)).toEqual({ kind: "wasDue", date: "2026-12-10", warn: true });
    expect(dayChipOf(entry("x"), TODAY)).toBeNull();
  });
  it("suggests from a deadline when no day was asked for", () => {
    expect(suggestTriage(entry("x", { due: "2026-12-19" }), TODAY, 0)?.why.key).toBe("dueTomorrow");
  });
});

describe("answers and estimates", () => {
  const held = { reason: "withdrawn" as const, date: "2026-12-22", start: 780, minutes: 60 };
  const review = (reason: "changed" | "withdrawn" | "expired") =>
    entry("r1", { kind: "review", mine: false, source: src("app:nooch"), review: { ...held, reason }, allowed: ["keep", "release"] });
  const change = entry("c1", {
    kind: "change", mine: false, source: src("app:portfolio"), allowed: ["accept", "keep", "move"],
    change: { kind: "changed", before: "2026-12-20", after: "2026-12-30", baselineAccepted: true, promises: [], affected: [] },
  });

  it("new work shows the fixed decisions; an answer only its own, with move left to its blocks", () => {
    expect(decisionsOf(entry("w"), "row")).toBe(ROW_ACTIONS);
    expect(decisionsOf(entry("w"), "menu")).toBe(MENU_ACTIONS);
    expect(decisionsOf(review("changed"), "stack")).toEqual(["keep", "release"]);
    expect(decisionsOf(change, "menu")).toEqual(["accept", "keep"]);
  });
  it("suggests freeing time nobody needs, and leaves other answers to you", () => {
    expect(suggestTriage(review("withdrawn"), TODAY, 60)).toEqual({ action: "release", why: { key: "notNeeded", values: { name: "app:nooch" } } });
    expect(suggestTriage(review("expired"), TODAY, 60)?.action).toBe("release");
    expect(suggestTriage(review("changed"), TODAY, 60)).toBeNull();
    expect(suggestTriage(change, TODAY, 60)).toBeNull();
  });
  it("asks for a length when the server allows an estimate, and suggests nothing until then", () => {
    const unknown = entry("o1", { kind: "owner", mine: false, date: "2026-12-19", allowed: ["estimate", "someday", "drop"] });
    expect(needsEstimate(unknown)).toBe(true);
    expect(needsEstimate(entry("w"))).toBe(false);
    expect(suggestTriage(unknown, TODAY, 60)).toBeNull();
  });
});
