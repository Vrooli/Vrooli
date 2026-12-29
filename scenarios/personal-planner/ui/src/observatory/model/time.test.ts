import { afterEach, describe, expect, it } from "vitest";
import { hm, setHourCycle } from "./time";

afterEach(() => setHourCycle("24"));

describe("hm", () => {
  it("writes 24-hour times by default and wraps past midnight", () => {
    expect(hm(545)).toBe("09:05");
    expect(hm(1500)).toBe("01:00");
    expect(hm(-60)).toBe("23:00");
  });

  it("writes 12-hour times when the device chooses them", () => {
    setHourCycle("12");
    const morning = hm(545);
    expect(morning).not.toBe("09:05");
    expect(morning).toMatch(/9:05/);
    expect(hm(785)).not.toMatch(/^13:/);
  });
});
