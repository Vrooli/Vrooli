import { useCallback, useEffect, useRef, useState } from 'react';
import { usePolling } from '../../../shared/hooks/usePolling';
import { extractErrorMessage } from '../../../shared/api/apiFetch';
import { fetchForensicsSummary } from '../api';
import type { ForensicsSummary } from '../types';
import { isAbortError } from '../../../shared/utils/errors';
import { requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';

export interface UseForensicsSummaryResult {
  summary: ForensicsSummary | null;
  isLoading: boolean;
  error: string | null;
  lastReceivedAt: string | null;
  refresh: () => Promise<void>;
}

/**
 * Polls /api/v1/forensics/summary every 60 seconds.
 * Uses a single in-flight AbortController to prevent overlapping fetches.
 */
export function useForensicsSummary(intervalMs = 60_000): UseForensicsSummaryResult {
  const [summary, setSummary] = useState<ForensicsSummary | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastReceivedAt, setLastReceivedAt] = useState<string | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  const refresh = useCallback(async () => {
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    setIsLoading(true);
    try {
      const result = await requestWithDeadline(controller, signal => fetchForensicsSummary(signal));
      if (result.kind === 'aborted') return;
      if (result.kind === 'timeout') {
        setError(requestTimeoutError().detail?.message ?? 'Forensics request timed out.');
        return;
      }
      const data = result.value;
      setSummary(data);
      setLastReceivedAt(new Date().toISOString());
      setError(null);
    } catch (err) {
      if (isAbortError(err)) return;
      setError(extractErrorMessage(err, 'Failed to load forensics summary'));
    } finally {
      if (abortRef.current === controller) {
        abortRef.current = null;
        setIsLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    void refresh();
    return () => {
      const controller = abortRef.current;
      abortRef.current = null;
      controller?.abort();
    };
  }, [refresh]);

  usePolling(refresh, intervalMs, true);

  return { summary, isLoading, error, lastReceivedAt, refresh };
}
