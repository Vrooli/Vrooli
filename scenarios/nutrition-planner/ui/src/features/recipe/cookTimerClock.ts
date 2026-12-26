type TimerClock = { serverTime: number; wallTime: number; monotonicTime: number; calibrated: boolean };

export function createTimerClock(serverNow?: string): TimerClock {
  const wallTime = Date.now();
  const serverTime = serverNow ? Date.parse(serverNow) : NaN;
  const calibrated = Number.isFinite(serverTime);
  return { serverTime: calibrated ? serverTime : wallTime, wallTime, monotonicTime: performance.now(), calibrated };
}

export function timerClockNow(clock: TimerClock): number {
  return clock.serverTime + (performance.now() - clock.monotonicTime);
}

export function timerClockUncertain(clock: TimerClock): boolean {
  const wallElapsed = Date.now() - clock.wallTime;
  const monotonicElapsed = performance.now() - clock.monotonicTime;
  return !clock.calibrated || Math.abs(wallElapsed - monotonicElapsed) > 5000;
}
