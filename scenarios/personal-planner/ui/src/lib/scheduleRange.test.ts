import { describe, expect, it } from "vitest";
import { scheduleDateLabel, scheduleEndDate } from "./scheduleRange";

describe("schedule proposal civil dates", () => {
  it("keeps inclusive civil days across clock changes and year boundaries", () => {
    expect(scheduleEndDate("2026-03-07", 7)).toBe("2026-03-13");
    expect(scheduleEndDate("2026-12-10", 28)).toBe("2027-01-06");
    expect(scheduleEndDate("2028-02-29", 1)).toBe("2028-02-29");
  });

  it("only formats valid dates from the supported civil-date format", () => {
    const formatter = new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeZone: "UTC" });
    expect(scheduleDateLabel("2026-03-07", formatter)).toBe("Mar 7, 2026");
    expect(scheduleDateLabel("2026-02-29", formatter)).toBe("2026-02-29");
    expect(scheduleEndDate("", 7)).toBe("");
    expect(scheduleEndDate("2026-13-01", 7)).toBe("");
    expect(scheduleEndDate("9999-12-31", 7)).toBe("");
  });
});
