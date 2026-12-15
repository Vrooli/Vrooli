import { useCallback, useEffect, useRef, useState } from 'react';
import { usePolling } from '../../../shared/hooks/usePolling';
import { extractErrorMessage } from '../../../shared/api/apiFetch';
import { isAbortError } from '../../../shared/utils/errors';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import { fetchCapacityConsumers, fetchCapacityFootprints, fetchCapacityQueue, fetchCapacityUsage } from '../api';
import type { CapacityConsumers, CapacityFootprint, CapacityQueue, CapacityUsage, ConsumerOrder } from '../types';

export interface UseCapacityInsightsResult {
  usage: CapacityUsage | null;
  queue: CapacityQueue | null;
  footprints: CapacityFootprint[] | null;
  /** Who is using the machine, units in `consumersOrder`. */
  consumers: CapacityConsumers | null;
  consumersOrder: ConsumerOrder;
  isLoading: boolean;
  isConsumersLoading: boolean;
  usageError: string | null;
  queueError: string | null;
  footprintsError: string | null;
  consumersError: string | null;
  /** Re-read the units in another order; the engine does the ordering. */
  chooseConsumersOrder: (order: ConsumerOrder) => void;
  refresh: () => Promise<void>;
}

/**
 * Loads the broker's usage record, the deferred-work queue, the sizing
 * evidence (measured footprints) and who is using the machine. They poll more
 * slowly than the claim overview: the record moves by the hour, each usage
 * read senses the host again, and the consumers read measures CPU over a
 * second, so a 15 s cadence would multiply the sensing load for no new
 * information. A failed read keeps the last good one visible. The consumers
 * read is separate from the rest so choosing another order re-reads only it.
 */
export function useCapacityInsights(intervalMs = 60_000): UseCapacityInsightsResult {
  const [usage, setUsage] = useState<CapacityUsage | null>(null);
  const [queue, setQueue] = useState<CapacityQueue | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [usageError, setUsageError] = useState<string | null>(null);
  const [queueError, setQueueError] = useState<string | null>(null);
  const [footprints, setFootprints] = useState<CapacityFootprint[] | null>(null);
  const [footprintsError, setFootprintsError] = useState<string | null>(null);
  const [consumers, setConsumers] = useState<CapacityConsumers | null>(null);
  const [consumersError, setConsumersError] = useState<string | null>(null);
  const [isConsumersLoading, setIsConsumersLoading] = useState(true);
  const [consumersOrder, setConsumersOrder] = useState<ConsumerOrder>('memory');
  const orderRef = useRef<ConsumerOrder>('memory');
  const usageAbortRef = useRef<AbortController | null>(null);
  const queueAbortRef = useRef<AbortController | null>(null);
  const footprintsAbortRef = useRef<AbortController | null>(null);
  const consumersAbortRef = useRef<AbortController | null>(null);

  const readConsumers = useCallback(async () => {
    consumersAbortRef.current?.abort();
    const controller = new AbortController();
    consumersAbortRef.current = controller;
    setIsConsumersLoading(true);
    const outcome = await settleRequestWithDeadline(controller, signal => fetchCapacityConsumers(orderRef.current, signal));
    if (consumersAbortRef.current !== controller || outcome.status === 'aborted') return;
    if (outcome.status === 'fulfilled') {
      setConsumers(outcome.value);
      setConsumersError(null);
    } else if (!isAbortError(outcome.reason)) {
      setConsumersError(extractErrorMessage(outcome.reason, 'Failed to read who is using the machine'));
    }
    setIsConsumersLoading(false);
  }, []);

  const chooseConsumersOrder = useCallback((order: ConsumerOrder) => {
    orderRef.current = order;
    setConsumersOrder(order);
    void readConsumers();
  }, [readConsumers]);

  const readInsights = useCallback(async () => {
    usageAbortRef.current?.abort();
    queueAbortRef.current?.abort();
    footprintsAbortRef.current?.abort();
    const usageController = new AbortController();
    const queueController = new AbortController();
    const footprintsController = new AbortController();
    usageAbortRef.current = usageController;
    queueAbortRef.current = queueController;
    footprintsAbortRef.current = footprintsController;
    setIsLoading(true);
    const [usageResult, queueResult, footprintResult] = await Promise.all([
      settleRequestWithDeadline(usageController, fetchCapacityUsage),
      settleRequestWithDeadline(queueController, fetchCapacityQueue),
      settleRequestWithDeadline(footprintsController, fetchCapacityFootprints),
    ]);
    if (usageAbortRef.current !== usageController || queueAbortRef.current !== queueController || footprintsAbortRef.current !== footprintsController) return;
    if (usageResult.status === 'fulfilled') {
      setUsage(usageResult.value);
      setUsageError(null);
    } else if (usageResult.status === 'rejected' && !isAbortError(usageResult.reason)) {
      setUsageError(extractErrorMessage(usageResult.reason, 'Failed to read the usage record'));
    }
    if (queueResult.status === 'fulfilled') {
      setQueue(queueResult.value);
      setQueueError(null);
    } else if (queueResult.status === 'rejected' && !isAbortError(queueResult.reason)) {
      setQueueError(extractErrorMessage(queueResult.reason, 'Failed to read the deferred-work queue'));
    }
    if (footprintResult.status === 'fulfilled') {
      setFootprints(footprintResult.value);
      setFootprintsError(null);
    } else if (footprintResult.status === 'rejected' && !isAbortError(footprintResult.reason)) {
      setFootprintsError(extractErrorMessage(footprintResult.reason, 'Failed to read the sizing evidence'));
    }
    setIsLoading(false);
  }, []);

  const refresh = useCallback(async () => {
    await Promise.all([readInsights(), readConsumers()]);
  }, [readInsights, readConsumers]);

  useEffect(() => {
    void refresh();
    return () => {
      usageAbortRef.current?.abort();
      queueAbortRef.current?.abort();
      footprintsAbortRef.current?.abort();
      consumersAbortRef.current?.abort();
      usageAbortRef.current = null;
      queueAbortRef.current = null;
      footprintsAbortRef.current = null;
      consumersAbortRef.current = null;
    };
  }, [refresh]);

  usePolling(refresh, intervalMs, true);

  return {
    usage, queue, footprints, consumers, consumersOrder, isLoading, isConsumersLoading,
    usageError, queueError, footprintsError, consumersError, chooseConsumersOrder, refresh,
  };
}
