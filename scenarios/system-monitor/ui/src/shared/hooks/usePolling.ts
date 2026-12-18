import { useEffect, useRef, useState } from 'react';

export interface PollingBackoffConfig {
  enabled: boolean;
  maxIntervalMs: number;
}

/**
 * Runs `callback` on a fixed interval while `enabled` is true.
 * Automatically clears the interval on unmount or when deps change.
 * Does NOT invoke `callback` immediately — callers should trigger
 * the initial fetch separately (e.g. in a useEffect).
 *
 * When `backoff` is enabled, a rejected callback or explicit `false` result
 * doubles the next delay (up to `maxIntervalMs`); success resets it to
 * `intervalMs`. The return value is the delay currently scheduled. Changing
 * `resetKey` starts a fresh schedule for a new subject.
 */
export function usePolling(
  callback: () => unknown | PromiseLike<unknown>,
  intervalMs: number,
  enabled = true,
  backoff?: PollingBackoffConfig,
  resetKey?: unknown
): number {
  const savedCallback = useRef(callback);
  savedCallback.current = callback;
  const currentIntervalRef = useRef(intervalMs);
  const [currentIntervalMs, setCurrentIntervalMs] = useState(intervalMs);
  const backoffRef = useRef(backoff);
  backoffRef.current = backoff;

  // Reset interval when base interval changes
  useEffect(() => {
    currentIntervalRef.current = intervalMs;
    setCurrentIntervalMs(intervalMs);
  }, [intervalMs, enabled, resetKey]);

  useEffect(() => {
    if (!enabled || intervalMs <= 0) return;

    let timeoutId: ReturnType<typeof setTimeout>;
    let cancelled = false;

    const tick = async () => {
      if (cancelled) return;
      try {
        const result = await savedCallback.current();
        if (cancelled) return;
        // Success: reset to base interval
        if (backoffRef.current?.enabled) {
          currentIntervalRef.current = result === false
            ? Math.min(currentIntervalRef.current * 2, backoffRef.current.maxIntervalMs)
            : intervalMs;
          setCurrentIntervalMs(currentIntervalRef.current);
        }
      } catch {
        if (cancelled) return;
        // Failure: double interval up to max
        if (backoffRef.current?.enabled) {
          currentIntervalRef.current = Math.min(
            currentIntervalRef.current * 2,
            backoffRef.current.maxIntervalMs
          );
          setCurrentIntervalMs(currentIntervalRef.current);
        }
      }
      timeoutId = setTimeout(() => { void tick(); }, currentIntervalRef.current);
    };

    timeoutId = setTimeout(() => { void tick(); }, currentIntervalRef.current);

    return () => { cancelled = true; clearTimeout(timeoutId); };
  }, [intervalMs, enabled, resetKey]);

  return currentIntervalMs;
}
