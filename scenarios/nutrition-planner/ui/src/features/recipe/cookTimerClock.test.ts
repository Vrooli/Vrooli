import { afterEach, expect, it, vi } from "vitest";
import { createTimerClock, timerClockNow, timerClockUncertain } from "./cookTimerClock";

afterEach(() => vi.useRealTimers());

it("uses monotonic elapsed time until a foreground server check can replace a changed wall clock", async () => {
  vi.useFakeTimers({ toFake: ["Date", "performance"] });
  const serverNow = "2026-12-01T10:00:00.000Z";
  vi.setSystemTime(new Date("2026-12-01T09:00:00.000Z"));
  const clock = createTimerClock(serverNow);
  await vi.advanceTimersByTimeAsync(3000);
  expect(timerClockNow(clock)).toBe(Date.parse(serverNow) + 3000);
  vi.setSystemTime(new Date("2026-12-01T19:00:00.000Z"));
  expect(timerClockNow(clock)).toBe(Date.parse(serverNow) + 3000);
  expect(timerClockUncertain(clock)).toBe(true);
  const sampledAgain = createTimerClock("2026-12-01T10:00:04.000Z");
  expect(timerClockNow(sampledAgain)).toBe(Date.parse(serverNow) + 4000);
  expect(timerClockUncertain(sampledAgain)).toBe(false);
});
