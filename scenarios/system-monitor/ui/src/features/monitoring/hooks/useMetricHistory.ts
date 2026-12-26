import { useState, useCallback, useEffect, useRef } from 'react';
import { buildMetricHistory } from './metricHistory';
import { protoFetch, toApiError } from '../../../shared/api/apiFetch';
import { parseMetricsTimelineResponse } from '../../../shared/api/proto-contracts/metrics-snapshot';
import type {
  MetricHistory,
  ChartDataPoint,
  APIError
} from '../../../types';
import { requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';

export interface UseMetricHistoryReturn {
  metricHistory: MetricHistory | null;
  historyLoading: boolean;
  fetchMetricsTimeline: (windowSeconds?: number, node?: string, binding?: string) => Promise<void>;
  clearHistory: () => void;
  invalidatePending: () => void;
  appendGpuPoint: (timestamp: string, value: number, gapBefore?: boolean, cycleId?: string) => void;
  appendDiskPoints: (timestamp: string, readRate: number, writeRate: number, gapBefore?: boolean, cycleId?: string) => void;
}

const LIVE_HISTORY_LIMIT = 180;

const appendHistoryPoint = (
  series: ChartDataPoint[] | undefined,
  point: ChartDataPoint
): ChartDataPoint[] => {
  const next = series?.slice(1 - LIVE_HISTORY_LIMIT) ?? [];
  next.push(point);
  return next;
};

const currentPointTime = (timestamp: string): number | undefined => {
  const time = Date.parse(timestamp);
  return Number.isFinite(time) && time <= Date.now() ? time : undefined;
};

// Appends replace their target array, so unrelated historical series can stay shared.
const ensureHistoryBase = (history: MetricHistory | null): MetricHistory => ({
  ...history,
  windowSeconds: history?.windowSeconds ?? 0,
  sampleIntervalSeconds: history?.sampleIntervalSeconds ?? 0,
  cpu: history?.cpu ?? [],
  memory: history?.memory ?? [],
  swap: history?.swap ?? [],
  network: history?.network ?? [],
});

export const useMetricHistory = (
  setError: (error: APIError | null) => void,
  interfaceHistory = false,
): UseMetricHistoryReturn => {
  const [metricHistory, setMetricHistory] = useState<MetricHistory | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const requestRef = useRef<AbortController | null>(null);

  useEffect(() => () => {
    requestRef.current?.abort();
    requestRef.current = null;
  }, []);

  const fetchMetricsTimeline = useCallback(async (windowSeconds = 120, node?: string, binding?: string) => {
    requestRef.current?.abort();
    const controller = new AbortController();
    requestRef.current = controller;
    setHistoryLoading(true);
    setError(null);
    try {
      const params = new URLSearchParams({ window: String(windowSeconds) });
      if (node) params.set("node", node);
      if (node && binding !== undefined) params.set("binding", binding);
      params.set('view', interfaceHistory ? 'network' : 'chart');
      const result = await requestWithDeadline(
        controller,
        signal => protoFetch(`/metrics/timeline?${params}`, parseMetricsTimelineResponse, { signal }),
      );
      if (result.kind === 'aborted') return;
      if (result.kind === 'timeout') {
        setError(requestTimeoutError());
        return;
      }
      const data = result.value;
      if (!Array.isArray(data?.samples)) throw new Error('Metrics history response is missing its sample list');
      if (data.windowSeconds !== windowSeconds) throw new Error(`Metrics history returned ${String(data.windowSeconds)}s for a ${String(windowSeconds)}s request`);
      setMetricHistory(buildMetricHistory(data));
    } catch (err) {
      if (controller.signal.aborted) return;
      setError(toApiError(err));
    } finally {
      if (requestRef.current === controller) {
        requestRef.current = null;
        setHistoryLoading(false);
      }
    }
  }, [interfaceHistory, setError]);

  const appendGpuPoint = useCallback((timestamp: string, value: number, gapBefore = false, cycleId?: string) => {
    setMetricHistory(prev => {
      const base = ensureHistoryBase(prev);
      const last = base.gpu?.at(-1)?.timestamp;
      const currentTime = currentPointTime(timestamp);
      if (currentTime === undefined || !Number.isFinite(value) || value < 0 || value > 100
        || last === timestamp || (last && Number.isFinite(Date.parse(last)) && currentTime < Date.parse(last))) return base;
      return {
        ...base,
        gpu: appendHistoryPoint(base.gpu, { timestamp, ...(cycleId ? { cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) })
      };
    });
  }, []);

  const appendDiskPoints = useCallback((timestamp: string, readRate: number, writeRate: number, gapBefore = false, cycleId?: string) => {
    setMetricHistory(prev => {
      const base = ensureHistoryBase(prev);
      const currentTime = currentPointTime(timestamp);
      if (currentTime === undefined) return base;
      if (base.diskRead?.at(-1)?.timestamp === timestamp && base.diskWrite?.at(-1)?.timestamp === timestamp) return base;
      const lastReadTime = Date.parse(base.diskRead?.at(-1)?.timestamp ?? '');
      const lastWriteTime = Date.parse(base.diskWrite?.at(-1)?.timestamp ?? '');
      return {
        ...base,
        diskRead: Number.isFinite(readRate) && readRate >= 0 && (!Number.isFinite(lastReadTime) || currentTime > lastReadTime)
          ? appendHistoryPoint(base.diskRead, { timestamp, ...(cycleId ? { cycleId } : {}), value: readRate, ...(gapBefore ? { gapBefore: true } : {}) })
          : base.diskRead,
        diskWrite: Number.isFinite(writeRate) && writeRate >= 0 && (!Number.isFinite(lastWriteTime) || currentTime > lastWriteTime)
          ? appendHistoryPoint(base.diskWrite, { timestamp, ...(cycleId ? { cycleId } : {}), value: writeRate, ...(gapBefore ? { gapBefore: true } : {}) })
          : base.diskWrite
      };
    });
  }, []);

  const invalidatePending = useCallback(() => {
    requestRef.current?.abort();
    requestRef.current = null;
    setHistoryLoading(false);
  }, []);
  const clearHistory = useCallback(() => { invalidatePending(); setMetricHistory(null); setError(null); }, [invalidatePending, setError]);

  return {
    metricHistory,
    historyLoading,
    fetchMetricsTimeline,
    clearHistory,
    invalidatePending,
    appendGpuPoint,
    appendDiskPoints
  };
};
