export type HealthTone = 'healthy' | 'degraded' | 'unhealthy' | 'error' | 'loading' | 'unknown';

export interface HealthPresentation {
  tone: HealthTone;
  label: string;
}

export const HEALTH_FRESHNESS_MS = 2 * 60_000;

export function healthObservationTimeMs(timestamp: string | number | undefined): number | null {
  if (typeof timestamp === 'number') {
    const milliseconds = timestamp * 1000;
    return Number.isFinite(milliseconds) && milliseconds > 0 ? milliseconds : null;
  }
  if (typeof timestamp === 'string') {
    const milliseconds = Date.parse(timestamp);
    return Number.isFinite(milliseconds) ? milliseconds : null;
  }
  return null;
}

export function isHealthObservationCurrent(observedAt: number | null | undefined, now = Date.now()): boolean {
  return observedAt !== null && observedAt !== undefined
    && Number.isFinite(observedAt)
    && observedAt <= now
    && now - observedAt <= HEALTH_FRESHNESS_MS;
}

/** Unknown or future health values stay neutral; only an explicit healthy value is green. */
export function healthPresentation(
  status: string | undefined,
  hasError: boolean,
  isLoading: boolean,
  isStale = false,
): HealthPresentation {
  if (hasError) return { tone: 'error', label: 'error' };
  if (isStale) return { tone: 'degraded', label: 'stale' };
  const normalized = status?.trim().toLowerCase();
  if (normalized === 'healthy') return { tone: 'healthy', label: 'healthy' };
  if (normalized === 'degraded') return { tone: 'degraded', label: 'degraded' };
  if (normalized === 'unhealthy') return { tone: 'unhealthy', label: 'unhealthy' };
  if (!normalized && isLoading) return { tone: 'loading', label: 'loading' };
  return { tone: 'unknown', label: 'unknown' };
}
