import { describe, expect, it } from 'vitest';
import { HEALTH_FRESHNESS_MS, healthObservationTimeMs, healthPresentation, isHealthObservationCurrent } from './healthPresentation';

describe('health presentation truth', () => {
  it('uses the source observation time and rejects absent, invalid, future, or expired timestamps', () => {
    const now = Date.parse('2026-12-09T12:00:00Z');
    expect(healthObservationTimeMs('2026-12-09T11:59:00Z')).toBe(now - 60_000);
    expect(healthObservationTimeMs(1_796_817_600)).toBe(Date.parse('2026-12-09T12:00:00Z'));
    expect(healthObservationTimeMs(undefined)).toBeNull();
    expect(healthObservationTimeMs('not-a-time')).toBeNull();
    expect(isHealthObservationCurrent(now - HEALTH_FRESHNESS_MS, now)).toBe(true);
    expect(isHealthObservationCurrent(now - HEALTH_FRESHNESS_MS - 1, now)).toBe(false);
    expect(isHealthObservationCurrent(now + 1, now)).toBe(false);
    expect(isHealthObservationCurrent(null, now)).toBe(false);
  });

  it.each([
    ['healthy', false, false, 'healthy', 'healthy'],
    ['degraded', false, false, 'degraded', 'degraded'],
    ['unhealthy', false, false, 'unhealthy', 'unhealthy'],
    ['future-status', false, false, 'unknown', 'unknown'],
    ['', false, false, 'unknown', 'unknown'],
    [undefined, false, false, 'unknown', 'unknown'],
    [undefined, false, true, 'loading', 'loading'],
    ['healthy', true, false, 'error', 'error'],
  ] as const)('classifies %s / error=%s / loading=%s', (status, hasError, isLoading, tone, label) => {
    expect(healthPresentation(status, hasError, isLoading)).toEqual({ tone, label });
  });

  it('shows stale observations as degraded and gives request errors priority', () => {
    expect(healthPresentation('healthy', false, false, true)).toEqual({ tone: 'degraded', label: 'stale' });
    expect(healthPresentation('healthy', true, false, true)).toEqual({ tone: 'error', label: 'error' });
  });
});
