export interface MetricChartPoint {
  timestamp: string;
  gapBefore?: boolean;
  [key: string]: string | number | boolean | null | undefined;
}

export interface DatedChartSamples {
  points: MetricChartPoint[];
  times: number[];
  invalidCount: number;
}


export type MetricHistoryChartStatus = 'loading' | 'ready' | 'error';

/** A chart is ready only for the range that produced its current observations. */
export function metricHistoryChartStatus(
  history: { windowSeconds: number } | null,
  hasError: boolean,
  requestedWindowSeconds: number,
): MetricHistoryChartStatus {
  if (history?.windowSeconds === requestedWindowSeconds) return 'ready';
  return hasError ? 'error' : 'loading';
}

/** Keep the chart and sample navigator on real, non-future observations in time order. */
export function datedChartSamples(data: MetricChartPoint[], nowMs: number): DatedChartSamples {
  const points: MetricChartPoint[] = [];
  const times: number[] = [];
  let sorted = true;
  let gap = false;
  for (const point of data) {
    const time = Date.parse(point.timestamp);
    if (!Number.isFinite(time) || time > nowMs) {
      gap = true;
      continue;
    }
    if (time < (times.at(-1) ?? -Infinity)) sorted = false;
    points.push(gap && !point.gapBefore ? { ...point, gapBefore: true } : point);
    times.push(time);
    gap = false;
  }
  const invalidCount = data.length - points.length;
  if (sorted) return { points, times, invalidCount };
  const order = points.map((point, i) => ({ point, time: times[i] ?? NaN })).sort((a, b) => a.time - b.time);
  return { points: order.map(item => item.point), times: order.map(item => item.time), invalidCount };
}

/** Lower bound for inclusive starts, upper bound for inclusive ends with duplicate times. */
export function sampleBoundary(times: readonly number[], target: number, afterEqual = false): number {
  let low = 0;
  let high = times.length;
  while (low < high) {
    const middle = Math.floor((low + high) / 2);
    const time = times[middle] ?? Infinity;
    if (time < target || (afterEqual && time === target)) low = middle + 1;
    else high = middle;
  }
  return low;
}
