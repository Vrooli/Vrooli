import { describe, expect, it } from 'vitest';
import { formatRelativeTime } from './relativeTime';

describe('formatRelativeTime', () => {
  const now = new Date('2026-11-28T12:00:00Z');

  it.each([
    ['under a minute', 30_000, 'just now'],
    ['one minute', 60_000, '1m ago'],
    ['one hour', 3_600_000, '1h ago'],
    ['one day', 86_400_000, '1d ago'],
  ] as const)('formats %s with the existing compact label', (_name, agoMs, expected) => {
    expect(formatRelativeTime(new Date(now.getTime() - agoMs), now)).toBe(expected);
  });

  it('uses the local date label after a week', () => {
    const date = new Date(now.getTime() - 7 * 86_400_000);
    expect(formatRelativeTime(date, now)).toBe(date.toLocaleDateString());
  });

  it('keeps future timestamps in the just-now bucket', () => {
    expect(formatRelativeTime(new Date(now.getTime() + 60_000), now)).toBe('just now');
  });
});
