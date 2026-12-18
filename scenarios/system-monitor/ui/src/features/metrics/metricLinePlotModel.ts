import { sampleBoundary, type MetricChartPoint } from './metricLineChartModel';

export type MetricChartAxis = 'left' | 'right';
export type MetricAxisDomain = [number | 'auto', number | 'auto'];
export type MetricChartScale = 'linear' | 'log';
export interface MetricChartTimeDomain { start: number; end: number }

export interface MetricPlotLine {
  dataKey: string;
  yAxisId?: MetricChartAxis;
}

export interface PlotBounds {
  top: number;
  bottom: number;
  left: number;
  right: number;
}

export const METRIC_PLOT_SIZE = { width: 1000, height: 300 } as const;
export const METRIC_PLOT_BOUNDS: PlotBounds = { top: 12, bottom: 28, left: 0, right: 0 };

const finiteValue = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);

export function resolveMetricAxisDomain(
  data: readonly MetricChartPoint[],
  lines: readonly MetricPlotLine[],
  axis: MetricChartAxis,
  requested: MetricAxisDomain,
  scale: MetricChartScale,
  valueDomains: Readonly<Record<string, [number, number] | undefined>> = {},
): [number, number] {
  if (requested[0] !== 'auto' && requested[1] !== 'auto'
    && requested[1] > requested[0] && (scale === 'linear' || requested[0] > 0)) {
    return [requested[0], requested[1]];
  }
  let observedMin = Number.POSITIVE_INFINITY;
  let observedMax = Number.NEGATIVE_INFINITY;
  for (const point of data) {
    for (const line of lines) {
      if ((line.yAxisId ?? 'left') !== axis) continue;
      const value = point[line.dataKey];
      const bounds = valueDomains[line.dataKey];
      if (!finiteValue(value) || (bounds && (value < bounds[0] || value > bounds[1])) || (scale === 'log' && value <= 0)) continue;
      observedMin = Math.min(observedMin, value);
      observedMax = Math.max(observedMax, value);
    }
  }

  const hasData = Number.isFinite(observedMin) && Number.isFinite(observedMax);
  let min = requested[0] === 'auto' ? (hasData ? observedMin : scale === 'log' ? 1 : 0) : requested[0];
  let max = requested[1] === 'auto' ? (hasData ? observedMax : scale === 'log' ? 10 : 1) : requested[1];
  if (scale === 'log') {
    if (min <= 0) min = hasData ? Math.max(Number.MIN_VALUE, observedMin) : 1;
    if (max <= min) max = min * 10;
  } else if (max <= min) {
    const pad = Math.max(Math.abs(min) * 0.1, 1);
    if (requested[0] === 'auto') min -= pad;
    if (requested[1] === 'auto') max += pad;
    if (max <= min) max = min + 1;
  }
  return [min, max];
}

function pointX(time: number, start: number, end: number): number {
  const { left, right } = METRIC_PLOT_BOUNDS;
  if (end <= start) return (left + METRIC_PLOT_SIZE.width - right) / 2;
  return left + ((time - start) / (end - start)) * (METRIC_PLOT_SIZE.width - left - right);
}

function resolveTimeDomain(
  data: readonly MetricChartPoint[],
  requested?: MetricChartTimeDomain,
): MetricChartTimeDomain {
  if (requested && Number.isFinite(requested.start) && Number.isFinite(requested.end)) return requested;
  let start = Number.POSITIVE_INFINITY;
  let end = Number.NEGATIVE_INFINITY;
  for (const point of data) {
    const time = Date.parse(point.timestamp);
    if (!Number.isFinite(time)) continue;
    start = Math.min(start, time);
    end = Math.max(end, time);
  }
  return Number.isFinite(start) ? { start, end } : { start: 0, end: 0 };
}

export function metricChartTimePosition(
  data: readonly MetricChartPoint[],
  timestamp: string,
  timeDomain?: MetricChartTimeDomain,
): number | undefined {
  if (!data.length || !Number.isFinite(Date.parse(timestamp))) return undefined;
  const { start, end } = resolveTimeDomain(data, timeDomain);
  if (!Number.isFinite(start) || !Number.isFinite(end)) return undefined;
  return pointX(Date.parse(timestamp), start, end);
}

export function metricChartPointPosition(
  data: readonly MetricChartPoint[],
  point: MetricChartPoint,
  dataKey: string,
  domain: [number, number],
  scale: MetricChartScale,
  valueDomain?: [number, number],
  timeDomain?: MetricChartTimeDomain,
): { x: number; y: number } | undefined {
  const value = point[dataKey];
  if (!finiteValue(value) || (valueDomain && (value < valueDomain[0] || value > valueDomain[1])) || (scale === 'log' && value <= 0)) return undefined;
  const { start, end } = resolveTimeDomain(data, timeDomain);
  return { x: pointX(Date.parse(point.timestamp), start, end), y: metricAxisY(value, domain, scale) };
}

export function metricAxisY(value: number, domain: [number, number], scale: MetricChartScale): number {
  const { top, bottom } = METRIC_PLOT_BOUNDS;
  const height = METRIC_PLOT_SIZE.height - top - bottom;
  const fraction = scale === 'log'
    ? (Math.log(value) - Math.log(domain[0])) / (Math.log(domain[1]) - Math.log(domain[0]))
    : (value - domain[0]) / (domain[1] - domain[0]);
  return top + (1 - Math.max(0, Math.min(1, fraction))) * height;
}

/** Build one path per signal so an invalid sample cannot break its peers. */
export function buildMetricLinePath(
  data: readonly MetricChartPoint[],
  line: MetricPlotLine,
  domain: [number, number],
  scale: MetricChartScale,
  valueDomain?: [number, number],
  timeDomain?: MetricChartTimeDomain,
  times?: readonly number[],
) {
  const { start, end } = resolveTimeDomain(data, timeDomain);
  const strokes: string[] = [];
  const areas: string[] = [];
  const dots: string[] = [];
  const baseline = METRIC_PLOT_SIZE.height - METRIC_PLOT_BOUNDS.bottom;
  let segment = '';
  let singleton = false;
  let firstX = '';
  let lastX = '';
  const finish = () => {
    if (!segment) return;
    strokes.push(segment);
    if (singleton) dots.push(segment + 'h0');
    else areas.push(`${segment} V${String(baseline)} H${firstX} Z`);
    segment = '';
  };
  for (let i = 0; i < data.length; i++) {
    const point = data[i];
    if (!point) continue;
    if (point.gapBefore) finish();
    const value = point[line.dataKey];
    if (!finiteValue(value) || (valueDomain && (value < valueDomain[0] || value > valueDomain[1])) || (scale === 'log' && value <= 0)) {
      finish();
      continue;
    }
    lastX = pointX(times?.[i] ?? Date.parse(point.timestamp), start, end).toFixed(2);
    singleton = !segment;
    if (singleton) firstX = lastX;
    segment += `${segment ? ' L' : 'M'}${lastX},${metricAxisY(value, domain, scale).toFixed(2)}`;
  }
  finish();
  return { path: strokes.join(' '), area: areas.join(' '), dots: dots.join(' ') };
}

// Always show both bounds. Auto-ranging often puts the final round number
// just beneath the maximum, where two labels would occupy the same row.
export function metricAxisTicks(domain: [number, number], scale: MetricChartScale): number[] {
  const ticks = axisCandidates(domain, scale);
  if (ticks.length <= 2) return ticks;
  const { top, bottom } = METRIC_PLOT_BOUNDS;
  const height = METRIC_PLOT_SIZE.height - top - bottom;
  const spacing = height * .12;
  return ticks.filter((value, index) => {
    if (index === 0 || index === ticks.length - 1) return true;
    const y = metricAxisY(value, domain, scale) - top;
    return y >= spacing && height - y >= spacing;
  });
}

function axisCandidates(domain: [number, number], scale: MetricChartScale): number[] {
  const [min, max] = domain;
  if (scale === 'linear') {
    const span = max - min;
    if (!Number.isFinite(span) || span <= 0) return [min, max];
    const roughStep = span / 4;
    const magnitude = 10 ** Math.floor(Math.log10(roughStep));
    const normalized = roughStep / magnitude;
    const niceStep = (normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 2.5 ? 2.5 : normalized <= 5 ? 5 : 10) * magnitude;
    const first = Math.ceil(min / niceStep) * niceStep;
    const ticks: number[] = [min];
    for (let tick = first, count = 0; tick < max && count < 6; tick += niceStep, count += 1) {
      if (tick > min && tick < max) ticks.push(Number(tick.toPrecision(12)));
    }
    ticks.push(max);
    return ticks;
  }
  const powers: number[] = [];
  const first = Math.ceil(Math.log10(min));
  const last = Math.floor(Math.log10(max));
  for (let exponent = first; exponent <= last; exponent += 1) powers.push(10 ** exponent);
  const ticks = [min, ...powers.filter(value => value > min && value < max), max];
  if (ticks.length <= 6) return ticks;
  const stride = (ticks.length - 1) / 5;
  return Array.from({ length: 6 }, (_, index) => ticks[Math.round(index * stride)] ?? max);
}

export function metricChartTimeTicks(
  data: readonly MetricChartPoint[],
  count = 5,
  timeDomain?: MetricChartTimeDomain,
): Array<{ x: number; timestamp: string }> {
  if (!data.length) return [];
  const { start: first, end: last } = resolveTimeDomain(data, timeDomain);
  if (!Number.isFinite(first) || !Number.isFinite(last)) return [];
  if (first === last) return [{ x: (METRIC_PLOT_BOUNDS.left + METRIC_PLOT_SIZE.width - METRIC_PLOT_BOUNDS.right) / 2, timestamp: new Date(first).toISOString() }];
  return Array.from({ length: count }, (_, index) => ({
    x: METRIC_PLOT_BOUNDS.left + (index / Math.max(1, count - 1)) * (METRIC_PLOT_SIZE.width - METRIC_PLOT_BOUNDS.left - METRIC_PLOT_BOUNDS.right),
    timestamp: new Date(first + ((last - first) * index) / Math.max(1, count - 1)).toISOString(),
  }));
}

/** Use the earlier observation when two samples are equidistant. */
export function nearestMetricSample(times: readonly number[], target: number): number {
  if (!times.length || !Number.isFinite(target)) return -1;
  const index = sampleBoundary(times, target);
  if (index === 0) return 0;
  const before = times[index - 1] ?? -Infinity;
  const after = times[index] ?? Infinity;
  if (target - before <= after - target) return index - 1;
  return index;
}
