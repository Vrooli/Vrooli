import { describe, expect, it } from "vitest";

import { clockMinute, localDateString, localInstantString, minuteClock } from "./dates";

describe("localDateString", () => {
  it("uses the browser-local calendar date instead of the UTC date", () => {
    const previousTimezone = process.env.TZ;
    process.env.TZ = "America/Los_Angeles";
    try {
      expect(localDateString(new Date("2026-10-04T06:30:00Z"))).toBe("2026-10-03");
    } finally {
      if (previousTimezone === undefined) delete process.env.TZ;
      else process.env.TZ = previousTimezone;
    }
  });
});

it("round-trips local clock times and rejects invalid ones", () => {
  expect(minuteClock(18 * 60 + 5)).toBe("18:05");
  expect(clockMinute("18:05")).toBe(18 * 60 + 5);
  expect(clockMinute("")).toBeUndefined();
  expect(clockMinute("24:00")).toBeUndefined();
});

it("writes an RFC 3339 instant with the device offset", () => {
  const now = new Date(2026, 11, 18, 18, 42, 10);
  const value = localInstantString(now);
  expect(value).toMatch(/^2026-12-18T18:42:10[+-]\d{2}:\d{2}$/);
  expect(new Date(value).getTime()).toBe(now.getTime());
});
