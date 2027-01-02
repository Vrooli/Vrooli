import { afterEach, expect, it, vi } from 'vitest';
import { motionActivity } from './motionActivity';

afterEach(() => { vi.useRealTimers(); });

it('rests after the last interaction and wakes once per idle period', () => {
  vi.useFakeTimers();
  const resume = vi.fn();
  const rest = vi.fn();
  const activity = motionActivity(resume, rest);
  vi.advanceTimersByTime(14_000);
  window.dispatchEvent(new Event('pointermove'));
  vi.advanceTimersByTime(14_999);
  expect(rest).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  expect(rest).toHaveBeenCalledTimes(1);
  window.dispatchEvent(new Event('keydown'));
  activity.wake();
  expect(resume).toHaveBeenCalledTimes(1);
  vi.advanceTimersByTime(15_000);
  activity.wake();
  expect(resume).toHaveBeenCalledTimes(2);
  activity.dispose();
  vi.advanceTimersByTime(30_000);
  window.dispatchEvent(new Event('wheel'));
  expect(rest).toHaveBeenCalledTimes(2);
  expect(resume).toHaveBeenCalledTimes(2);
});
