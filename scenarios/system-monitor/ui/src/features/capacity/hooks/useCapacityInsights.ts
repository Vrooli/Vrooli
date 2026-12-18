import { useCallback, useEffect, useRef, useState } from 'react';
import { usePolling } from '../../../shared/hooks/usePolling';
import { extractErrorMessage } from '../../../shared/api/apiFetch';
import { isAbortError } from '../../../shared/utils/errors';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import { fetchCapacityConsumers, fetchCapacityFootprints, fetchCapacityQueue, fetchCapacityUsage } from '../api';
import type { ConsumerOrder } from '../types';

// These reads sense the host. Only mount the readers visible on this route.
// Preserve the previous snapshot on failure and discard overtaken requests.
function useObservation<T>(fetch: (signal: AbortSignal) => Promise<T>, fallback: string, intervalMs: number) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const pending = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setLoading(true);
    const outcome = await settleRequestWithDeadline(controller, fetch);
    if (pending.current !== controller) return;
    if (outcome.status === 'fulfilled') {
      setData(outcome.value);
      setError(null);
    } else if (outcome.status === 'rejected' && !isAbortError(outcome.reason)) {
      setError(extractErrorMessage(outcome.reason, fallback));
    }
    setLoading(false);
  }, [fetch, fallback]);
  useEffect(() => {
    void refresh();
    return () => {
      pending.current?.abort();
      pending.current = null;
    };
  }, [refresh]);
  usePolling(refresh, intervalMs, true);
  return { data, error, loading, refresh };
}

export function useUsageRecord(intervalMs = 60_000, recent = false) {
  const read = useCallback((signal: AbortSignal) => recent ? fetchCapacityUsage(signal, true) : fetchCapacityUsage(signal), [recent]);
  return useObservation(read, 'Failed to read the usage record', intervalMs);
}

export function useWorkloads(intervalMs = 60_000) {
  const [order, setOrder] = useState<ConsumerOrder>('memory');
  const [requested, requestOrder] = useState<ConsumerOrder>('memory');
  const read = useCallback((signal: AbortSignal) => fetchCapacityConsumers(requested, signal), [requested]);
  const snapshot = useObservation(read, 'Failed to read who is using the machine', intervalMs);
  const data = snapshot.data;
  const chooseConsumersOrder = (choice: ConsumerOrder) => {
    setOrder(choice);
    // Older servers return only one order. Never sort a truncated list locally.
    if (!data?.rankings.some(rank => rank.sort === choice)) requestOrder(choice);
  };
  return {
    consumers: data, consumersError: snapshot.error, isConsumersLoading: snapshot.loading,
    consumersOrder: order, chooseConsumersOrder, refresh: snapshot.refresh,
  };
}

export function useCapacityInsights(intervalMs = 60_000) {
  // The plan timeline draws the recorded hours beside the forecast, so the
  // usage read includes the rolling 24-hour series.
  const usage = useUsageRecord(intervalMs, true);
  const queue = useObservation(fetchCapacityQueue, 'Failed to read the deferred-work queue', intervalMs);
  const footprints = useObservation(fetchCapacityFootprints, 'Failed to read the sizing evidence', intervalMs);
  return {
    usage: usage.data, usageError: usage.error,
    queue: queue.data, queueError: queue.error,
    footprints: footprints.data, footprintsError: footprints.error,
    isLoading: usage.loading || queue.loading || footprints.loading,
    refresh: async () => { await Promise.all([usage.refresh(), queue.refresh(), footprints.refresh()]); },
  };
}
