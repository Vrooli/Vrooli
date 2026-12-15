import type { MetricChartPoint } from './metricLineChartModel';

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

function pointX(point: MetricChartPoint, start: number, end: number): number {
  const { left, right } = METRIC_PLOT_BOUNDS;
  if (end <= start) return (left + right) / 2;
  const time = Date.parse(point.timestamp);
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
  return pointX({ timestamp }, start, end);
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
  return { x: pointX(point, start, end), y: metricAxisY(value, domain, scale) };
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
): string {
  if (!data.length) return '';
  const { start, end } = resolveTimeDomain(data, timeDomain);
  const commands: string[] = [];
  let open = false;
  for (const point of data) {
    if (point.gapBefore) open = false;
    const value = point[line.dataKey];
    if (!finiteValue(value) || (valueDomain && (value < valueDomain[0] || value > valueDomain[1])) || (scale === 'log' && value <= 0)) {
      open = false;
      continue;
    }
    const x = pointX(point, start, end);
    const y = metricAxisY(value, domain, scale);
    commands.push(`${open ? 'L' : 'M'}${x.toFixed(2)},${y.toFixed(2)}`);
    open = true;
  }
  return commands.join(' ');
}

export function metricAxisTicks(domain: [number, number], scale: MetricChartScale): number[] {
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

/** Find the nearest observation in the chronological, dated series used by the chart. */
export function nearestMetricSample(data: readonly MetricChartPoint[], timestamp: number): MetricChartPoint | undefined {
  if (!data.length || !Number.isFinite(timestamp)) return undefined;
  let low = 0;
  let high = data.length;
  while (low < high) {
    const middle = low + Math.floor((high - low) / 2);
    const time = Date.parse(data[middle]?.timestamp ?? '');
    if (!Number.isFinite(time)) return nearestMetricSampleLinear(data, timestamp);
    if (time < timestamp) low = middle + 1;
    else high = middle;
  }

  const after = data[low];
  const before = data[low - 1];
  if (!before) return after;
  if (!after) return before;
  const beforeTime = Date.parse(before.timestamp);
  const afterTime = Date.parse(after.timestamp);
  if (!Number.isFinite(beforeTime) || !Number.isFinite(afterTime)) return nearestMetricSampleLinear(data, timestamp);
  return timestamp - beforeTime <= afterTime - timestamp ? before : after;
}

function nearestMetricSampleLinear(data: readonly MetricChartPoint[], timestamp: number): MetricChartPoint | undefined {
  let nearest: MetricChartPoint | undefined;
  let distance = Number.POSITIVE_INFINITY;
  for (const point of data) {
    const time = Date.parse(point.timestamp);
    const nextDistance = Math.abs(time - timestamp);
    if (Number.isFinite(time) && nextDistance < distance) {
      nearest = point;
      distance = nextDistance;
    }
  }
  return nearest;
}
