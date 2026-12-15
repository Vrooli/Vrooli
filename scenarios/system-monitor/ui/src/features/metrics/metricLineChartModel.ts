export interface MetricChartPoint {
  timestamp: string;
  gapBefore?: boolean;
  [key: string]: string | number | boolean | null | undefined;
}

export interface DatedChartSamples {
  points: MetricChartPoint[];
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
  let gapBeforeNext = false;
  const dated = data.map((point, index) => {
    const time = Date.parse(point.timestamp);
    const valid = Number.isFinite(time) && time <= nowMs;
    const datedPoint = valid && gapBeforeNext && !point.gapBefore
      ? { ...point, gapBefore: true }
      : point;
    gapBeforeNext = !valid;
    return { point: datedPoint, index, time, valid };
  });
  const valid = dated.filter(({ valid }) => valid);
  return {
    points: valid.sort((a, b) => a.time - b.time || a.index - b.index).map(({ point }) => point),
    invalidCount: dated.length - valid.length
  };
}
