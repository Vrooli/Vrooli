import { useState, useCallback, useEffect, useRef } from 'react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { Timestamp } from '@bufbuild/protobuf/wkt';
import { protoFetch, toApiError } from '../../../shared/api/apiFetch';
import { parseMetricsTimelineResponse } from '../../../shared/api/proto-contracts/metrics-snapshot';
import type {
  MetricHistory,
  ChartDataPoint,
  ProcessCountPoint,
  NetworkInterfaceHistory,
  APIError
} from '../../../types';
import { requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';

export interface UseMetricHistoryReturn {
  metricHistory: MetricHistory | null;
  historyLoading: boolean;
  fetchMetricsTimeline: (windowSeconds?: number, node?: string) => Promise<void>;
  clearHistory: () => void;
  invalidatePending: () => void;
  appendGpuPoint: (timestamp: string, value: number, gapBefore?: boolean, cycleId?: string) => void;
  appendDiskPoints: (timestamp: string, readRate: number, writeRate: number, gapBefore?: boolean, cycleId?: string) => void;
}

const LIVE_HISTORY_LIMIT = 180;

const appendHistoryPoint = (
  series: ChartDataPoint[] | undefined,
  point: ChartDataPoint,
  limit = LIVE_HISTORY_LIMIT
): ChartDataPoint[] => {
  const next = series ? [...series, point] : [point];
  if (next.length > limit) {
    return next.slice(next.length - limit);
  }
  return next;
};

const timestampMs = (timestamp?: Timestamp): number | undefined => {
  if (!timestamp) return undefined;
  const time = timestampDate(timestamp).getTime();
  return Number.isFinite(time) ? time : undefined;
};

const currentPointTime = (timestamp: string): number | undefined => {
  const time = Date.parse(timestamp);
  return Number.isFinite(time) && time <= Date.now() ? time : undefined;
};

type TimelineMetric = { units?: string; state: { case: string | undefined; value?: unknown } };

// Timeline staleness is evaluated at collection time; old valid points stay useful history.
const historicalValueInUnit = (metric: TimelineMetric | undefined, expectedUnit: string): number | undefined => {
  const state = metric?.state;
  return metric?.units === expectedUnit && state?.case === 'measured'
    && typeof state.value === 'number' && Number.isFinite(state.value)
    ? state.value
    : undefined;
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
  setError: (error: APIError | null) => void
): UseMetricHistoryReturn => {
  const [metricHistory, setMetricHistory] = useState<MetricHistory | null>(null);
  const [historyLoading, setHistoryLoading] = useState(false);
  const requestRef = useRef<AbortController | null>(null);

  useEffect(() => () => {
    requestRef.current?.abort();
    requestRef.current = null;
  }, []);

  const fetchMetricsTimeline = useCallback(async (windowSeconds = 120, node?: string) => {
    requestRef.current?.abort();
    const controller = new AbortController();
    requestRef.current = controller;
    setHistoryLoading(true);
    setError(null);
    try {
      const params = new URLSearchParams({ window: String(windowSeconds) });
      if (node) params.set('node', node);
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
      if (!data || !Array.isArray(data.samples)) throw new Error('Metrics history response is missing its sample list');
      if (data.windowSeconds !== windowSeconds) throw new Error(`Metrics history returned ${data.windowSeconds}s for a ${windowSeconds}s request`);
      const now = Date.now();
      type TimelineSample = (typeof data.samples)[number];
      type DatedSample = { sample: TimelineSample; time: number; iso: string; gapBefore: boolean };
      const ordered: DatedSample[] = [];
      let missingTimestampCount = 0;
      let gapBeforeNextCycle = false;
      for (const sample of data.samples) {
        if (!sample.timestamp) {
          missingTimestampCount++;
          gapBeforeNextCycle = true;
          continue;
        }
        const ms = timestampMs(sample.timestamp);
        if (ms === undefined || ms > now) {
          gapBeforeNextCycle = true;
          continue;
        }
        ordered.push({ sample, time: ms, iso: new Date(ms).toISOString(), gapBefore: gapBeforeNextCycle });
        gapBeforeNextCycle = false;
      }
      const toIso = (ts?: Timestamp): string => {
        const time = timestampMs(ts);
        return time === undefined ? '' : new Date(time).toISOString();
      };
      // The endpoint echoes a requested sampling interval; it is not the
      // scheduler cadence. Infer typical cycle spacing from the cycle timestamps
      // and preserve explicit non-measured cycles as breaks in each series.
      ordered.sort((a, b) => a.time - b.time);
      const deltas: number[] = [];
      for (let index = 1; index < ordered.length; index++) {
        const previous = ordered[index - 1];
        const current = ordered[index];
        if (previous && current && current.time > previous.time) deltas.push(current.time - previous.time);
      }
      deltas.sort((a, b) => a - b);
      const cadenceMs = deltas.length ? (deltas.at(Math.floor(deltas.length / 2)) ?? 0) : 0;
      const series = (
        pick: (sample: TimelineSample) => TimelineMetric | undefined,
        expectedUnit: string,
        bounds: { min?: number; max?: number; integer?: boolean } = { min: 0 }
      ): ChartDataPoint[] => {
        let missed = false;
        let previousTime: number | undefined;
        const result: ChartDataPoint[] = [];
        for (const { sample, time, iso, gapBefore: cycleGap } of ordered) {
          if (cycleGap) missed = true;
          const value = historicalValueInUnit(pick(sample), expectedUnit);
          if (value === undefined || (bounds.min !== undefined && value < bounds.min)
            || (bounds.max !== undefined && value > bounds.max)
            || (bounds.integer && !Number.isInteger(value))) { missed = true; continue; }
          const gapBefore = result.length > 0 && (missed || Boolean(cadenceMs && previousTime !== undefined && time - previousTime > cadenceMs * 1.5));
          result.push({ timestamp: iso, ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) });
          missed = false;
          previousTime = time;
        }
        return result;
      };
      const processSeries = (pick: (sample: TimelineSample) => (TimelineMetric & { observedAt?: Timestamp }) | undefined): ProcessCountPoint[] => {
        const result: ProcessCountPoint[] = [];
        for (const { sample, iso: cycleTimestamp, gapBefore } of ordered) {
          const metric = pick(sample);
          const time = timestampMs(metric?.observedAt);
          const timestamp = time !== undefined && time <= now ? new Date(time).toISOString() : cycleTimestamp;
          const value = historicalValueInUnit(metric, 'processes');
          const measured = time !== undefined && time <= now && value !== undefined && value >= 0 && Number.isInteger(value);
          result.push({ timestamp, ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value: measured ? value : null, ...(gapBefore ? { gapBefore: true } : {}) });
        }
        return result;
      };

      const networkInterfaceSeries = (): Record<string, NetworkInterfaceHistory> => {
        const result: Record<string, NetworkInterfaceHistory> = {};
        const missed = new Map<string, Set<keyof NetworkInterfaceHistory>>();
        const lastTimes = new Map<string, number>();
        const metrics = [
          ['receiveBytes', 'receiveBytesPerSecond', 'bytes/second'],
          ['transmitBytes', 'transmitBytesPerSecond', 'bytes/second'],
          ['receivePackets', 'receivePacketsPerSecond', 'packets/second'],
          ['transmitPackets', 'transmitPacketsPerSecond', 'packets/second'],
        ] as const;
        for (const { sample, time, iso, gapBefore: cycleGap } of ordered) {
          if (cycleGap) {
            for (const [name, history] of Object.entries(result)) {
              const missedMetrics = missed.get(name) ?? new Set<keyof NetworkInterfaceHistory>();
              for (const [seriesKey] of metrics) if (history[seriesKey].length) missedMetrics.add(seriesKey);
              missed.set(name, missedMetrics);
            }
          }
          const present = new Set<string>();
          for (const iface of sample.networkInterfaces ?? []) {
            if (!iface.name) continue;
            present.add(iface.name);
            const history = result[iface.name] ??= { receiveBytes: [], transmitBytes: [], receivePackets: [], transmitPackets: [] };
            const missedMetrics = missed.get(iface.name) ?? new Set<keyof NetworkInterfaceHistory>();
            missed.set(iface.name, missedMetrics);
            for (const [seriesKey, metricKey, expectedUnit] of metrics) {
              const metric = iface[metricKey];
              const value = historicalValueInUnit(metric, expectedUnit);
              if (value === undefined || value < 0) {
                missedMetrics.add(seriesKey);
                continue;
              }
              const previous = lastTimes.get(`${iface.name}:${seriesKey}`);
              const gapBefore = history[seriesKey].length > 0 && (missedMetrics.has(seriesKey) || Boolean(cadenceMs && previous !== undefined && time - previous > cadenceMs * 1.5));
              history[seriesKey].push({ timestamp: iso, ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) });
              missedMetrics.delete(seriesKey);
              lastTimes.set(`${iface.name}:${seriesKey}`, time);
            }
          }
          for (const [name, history] of Object.entries(result)) {
            if (present.has(name)) continue;
            const missedMetrics = missed.get(name) ?? new Set<keyof NetworkInterfaceHistory>();
            for (const [seriesKey] of metrics) {
              if (history[seriesKey].length) missedMetrics.add(seriesKey);
            }
            missed.set(name, missedMetrics);
          }
        }
        return result;
      };

      // Disk rates are read from physical-device counters at their own
      // observation time. Keep that timestamp (and the failure/reset breaks)
      // instead of relabeling them with the surrounding collection cycle.
      const diskRateSeries = (pick: (sample: TimelineSample) => (TimelineMetric & { observedAt?: Timestamp }) | undefined, expectedUnit: string): ChartDataPoint[] => {
        let missed = false;
        let previousTime: number | undefined;
        const result: ChartDataPoint[] = [];
        for (const { sample, time: cycleTime, gapBefore: cycleGap } of ordered) {
          if (cycleGap) missed = true;
          const metric = pick(sample);
          const value = historicalValueInUnit(metric, expectedUnit);
          if (!metric || value === undefined || value < 0) {
            missed = true;
            continue;
          }
          const observedTime = metric.observedAt ? timestampMs(metric.observedAt) : cycleTime;
          if (observedTime === undefined || observedTime > now) { missed = true; continue; }
          const time = observedTime;
          const observed = new Date(time);
          if (previousTime !== undefined && time <= previousTime) {
            if (time < previousTime) missed = true;
            continue;
          }
          const gapBefore = result.length > 0 && (missed || Boolean(cadenceMs && previousTime !== undefined && time - previousTime > cadenceMs * 1.5));
          result.push({ timestamp: observed.toISOString(), ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) });
          missed = false;
          previousTime = time;
        }
        return result;
      };

      // GPU observations have their own, slower cadence. A cycle timestamp
      // cannot establish when an absent or repeated GPU reading was measured.
      const gpuSeries = (): ChartDataPoint[] => {
        const observedTimes = [...new Set(ordered.flatMap(({ sample }) => {
          const gpu = sample.gpu;
          if (!gpu || historicalValueInUnit(gpu, 'percent') === undefined || !gpu.observedAt) return [];
          const time = timestampMs(gpu.observedAt);
          return time !== undefined && time <= now ? [time] : [];
        }))].sort((a, b) => a - b);
        const intervals = observedTimes.slice(1).flatMap((time, index) => {
          const previous = observedTimes[index];
          if (previous === undefined) return [];
          const delta = time - previous;
          return delta > 0 ? [delta] : [];
        }).sort((a, b) => a - b);
        const gpuCadence = intervals.length >= 2 ? (intervals.at(Math.floor((intervals.length - 1) / 2)) ?? 0) : 0;
        const result: ChartDataPoint[] = [];
        let gap = false;
        let lastTime = -Infinity;
        for (const { sample, gapBefore: cycleGap } of ordered) {
          if (cycleGap) gap = true;
          const gpu = sample.gpu;
          // No collector row in a cycle is not a failed observation; GPU
          // collection can be slower than the scheduler's other collectors.
          if (!gpu) continue;
          const value = historicalValueInUnit(gpu, 'percent');
          if (value === undefined || !gpu.observedAt) {
            gap = true;
            continue;
          }
          const time = timestampMs(gpu.observedAt);
          if (time === undefined || time > now || value < 0 || value > 100) { gap = true; continue; }
          if (time <= lastTime) continue;
          const gapBefore = result.length > 0 && (gap || Boolean(gpuCadence && time - lastTime > gpuCadence * 1.5));
          result.push({ timestamp: toIso(gpu.observedAt), ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) });
          lastTime = time;
          gap = false;
        }
        return result;
      };


      setMetricHistory(prev => {
        const base = ensureHistoryBase(prev);
        return {
          ...base,
          missingTimestampCount,
          invalidTimestampCount: data.samples.length - ordered.length - missingTimestampCount,
          windowStart: data.windowStart && timestampMs(data.windowStart) !== undefined ? toIso(data.windowStart) : undefined,
          windowEnd: data.windowEnd && timestampMs(data.windowEnd) !== undefined ? toIso(data.windowEnd) : undefined,
          windowSeconds: data.windowSeconds,
          sampleIntervalSeconds: cadenceMs / 1000,
          cpu: series(sample => sample.cpu, 'percent', { min: 0, max: 100 }),
          cpuContextSwitches: series(sample => sample.cpuContextSwitchesPerSecond, 'per second'),
          cpuInterrupts: series(sample => sample.cpuInterruptsPerSecond, 'per second'),
          cpuNormalizedLoad1: series(sample => sample.cpuNormalizedLoad1, 'load/core'),
          cpuNormalizedLoad5: series(sample => sample.cpuNormalizedLoad5, 'load/core'),
          cpuRunQueue: series(sample => sample.cpuRunQueueDepth, 'processes', { min: 0, integer: true }),
          cpuStallSome: series(sample => sample.cpuStallSomeAvg10, 'percent', { min: 0, max: 100 }),
          cpuStallFull: series(sample => sample.cpuStallFullAvg10, 'percent', { min: 0, max: 100 }),
          cpuCoreImbalance: series(sample => sample.cpuCoreImbalanceIndex, 'percentage points', { min: 0, max: 100 }),
          cpuModeIowait: series(sample => sample.cpuModeIowait, 'percent', { min: 0, max: 100 }),
          cpuModeSteal: series(sample => sample.cpuModeSteal, 'percent', { min: 0, max: 100 }),
          processTotalCount: processSeries(sample => sample.processTotalCount),
          processZombieCount: processSeries(sample => sample.processZombieCount),
          processHighThreadCount: processSeries(sample => sample.processHighThreadCount),
          processLeakCandidateCount: processSeries(sample => sample.processLeakCandidateCount),
          memory: series(sample => sample.memory, 'percent', { min: 0, max: 100 }),
          swap: series(sample => sample.swap, 'percent', { min: 0, max: 100 }),
          swapTraffic: series(sample => sample.swapTraffic, 'pages per second'),
          majorFaults: series(sample => sample.majorFaults, 'faults per second'),
          fragmentation: series(sample => sample.fragmentationIndex, 'order', { min: 0, integer: true }),
          kernelSlab: series(sample => sample.kernelMemory?.slabBytes, 'bytes'),
          kernelReclaimable: series(sample => sample.kernelMemory?.reclaimableBytes, 'bytes'),
          kernelUnreclaimable: series(sample => sample.kernelMemory?.unreclaimableBytes, 'bytes'),
          network: series(sample => sample.connections, 'count', { min: 0, integer: true }),
          networkBandwidthIn: series(sample => sample.networkBandwidthIn, 'Mbps'),
          networkBandwidthOut: series(sample => sample.networkBandwidthOut, 'Mbps'),
          networkInterfaces: networkInterfaceSeries(),
          gpu: gpuSeries(),
          diskUsage: series(sample => sample.diskUsage, 'percent', { min: 0, max: 100 }),
          diskRead: diskRateSeries(sample => sample.diskReadRate, 'MB/s'),
          diskWrite: diskRateSeries(sample => sample.diskWriteRate, 'MB/s')
        };
      });
    } catch (err) {
      if (controller.signal.aborted) return;
      setError(toApiError(err));
    } finally {
      if (requestRef.current === controller) {
        requestRef.current = null;
        setHistoryLoading(false);
      }
    }
  }, [setError]);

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
