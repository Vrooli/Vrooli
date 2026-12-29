import { describe, expect, it } from "vitest";

import { longestWaitingFirst, type CoverageRow } from "./useCoverage";

const row = (id: string, overdue: boolean, day?: number) =>
  ({ target: { id }, overdue, lastSuccessAt: day ? new Date(Date.UTC(2026, 11, day)) : undefined }) as CoverageRow;

describe("longestWaitingFirst", () => {
  it("puts apps without a recent backup before those the overview may leave out", () => {
    const rows = [row("fresh", false, 26), row("nothing-there", false), row("old", true, 3), row("older", false, 20), row("never", true), row("late", true, 18)];
    expect([...rows].sort(longestWaitingFirst).map((r) => r.target.id)).toEqual(["never", "old", "late", "older", "fresh", "nothing-there"]);
  });
});
