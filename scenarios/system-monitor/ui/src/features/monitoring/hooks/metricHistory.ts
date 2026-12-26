import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt';
import type { MetricsTimelineResponse } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import type { ChartDataPoint, MetricHistory, NetworkInterfaceHistory, ProcessCountPoint } from '../../../types';

const timestampMs = (timestamp?: Timestamp): number | undefined => {
  if (!timestamp) return undefined;
  const time = timestampDate(timestamp).getTime();
  return Number.isFinite(time) ? time : undefined;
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

export function buildMetricHistory(data: MetricsTimelineResponse, now = Date.now()): MetricHistory {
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
  const toIso = (ts?: Timestamp): string | undefined => {
    const time = timestampMs(ts);
    return time === undefined ? undefined : new Date(time).toISOString();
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
    // An absent interface is a gap the next time that series appears.
    // Track the last cycle by series, avoiding a scan of every interface ever seen.
    const histories = new Map<string, NetworkInterfaceHistory>();
    const lastCycle = new Map<ChartDataPoint[], number>();
    const metrics = [
      ['receiveBytes', 'receiveBytesPerSecond', 'bytes/second'],
      ['transmitBytes', 'transmitBytesPerSecond', 'bytes/second'],
      ['receivePackets', 'receivePacketsPerSecond', 'packets/second'],
      ['transmitPackets', 'transmitPacketsPerSecond', 'packets/second'],
    ] as const;
    for (const [index, { sample, time, iso, gapBefore }] of ordered.entries()) {
      const previous = ordered[index - 1];
      const cycleGap = gapBefore || (cadenceMs > 0 && previous && time - previous.time > cadenceMs * 1.5);
      for (const iface of sample.networkInterfaces ?? []) {
        if (!iface.name) continue;
        let history = histories.get(iface.name);
        if (!history) {
          history = { receiveBytes: [], transmitBytes: [], receivePackets: [], transmitPackets: [] };
          histories.set(iface.name, history);
        }
        for (const [seriesKey, metricKey, expectedUnit] of metrics) {
          const points = history[seriesKey];
          const value = historicalValueInUnit(iface[metricKey], expectedUnit);
          if (value === undefined || value < 0) {
            lastCycle.delete(points);
            continue;
          }
          const last = lastCycle.get(points);
          const point: ChartDataPoint = { timestamp: iso, value };
          if (sample.cycleId) point.cycleId = sample.cycleId;
          if (points.length && last !== index && (cycleGap || last !== index - 1)) point.gapBefore = true;
          points.push(point);
          lastCycle.set(points, index);
        }
      }
    }
    return Object.fromEntries(histories);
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
      result.push({ timestamp: new Date(time).toISOString(), ...(sample.cycleId ? { cycleId: sample.cycleId } : {}), value, ...(gapBefore ? { gapBefore: true } : {}) });
      lastTime = time;
      gap = false;
    }
    return result;
  };

  return {
    missingTimestampCount,
    invalidTimestampCount: data.samples.length - ordered.length - missingTimestampCount,
    windowStart: toIso(data.windowStart),
    windowEnd: toIso(data.windowEnd),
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
}
