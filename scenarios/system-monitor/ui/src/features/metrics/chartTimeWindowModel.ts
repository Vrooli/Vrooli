export interface ChartTimeBounds {
  start: number;
  end: number;
}

export interface ChartTimeWindow {
  start: number;
  end: number;
}

export interface ChartTimeWindowState {
  rangeKey: string;
  extent: ChartTimeBounds;
  window: ChartTimeWindow;
}

const MIN_WINDOW_MS = 1_000;
const FOLLOW_LATEST_TOLERANCE_MS = 1_000;

export function deriveChartTimeBounds(
  series: readonly (readonly { timestamp: string }[])[],
  nowMs: number,
): ChartTimeBounds | null {
  let start = Number.POSITIVE_INFINITY;
  let end = Number.NEGATIVE_INFINITY;
  for (const points of series) {
    for (const point of points) {
      const time = Date.parse(point.timestamp);
      if (!Number.isFinite(time) || time > nowMs) continue;
      start = Math.min(start, time);
      end = Math.max(end, time);
    }
  }
  return Number.isFinite(start) ? { start, end } : null;
}

function clampWindow(window: ChartTimeWindow, bounds: ChartTimeBounds): ChartTimeWindow {
  const total = Math.max(0, bounds.end - bounds.start);
  const span = Math.min(total, Math.max(0, window.end - window.start));
  const start = Math.max(bounds.start, Math.min(bounds.end - span, window.start));
  return { start, end: start + span };
}

export function resolveChartTimeWindow(
  state: ChartTimeWindowState | null,
  bounds: ChartTimeBounds | null,
  rangeKey: string,
): ChartTimeWindow | null {
  if (!bounds) return null;
  if (!state || state.rangeKey !== rangeKey) return bounds;

  const fullWindow = state.window.start <= state.extent.start && state.window.end >= state.extent.end;
  if (fullWindow) return bounds;

  const span = state.window.end - state.window.start;
  const followsLatest = state.window.end >= state.extent.end - FOLLOW_LATEST_TOLERANCE_MS;
  return clampWindow(
    followsLatest
      ? { start: bounds.end - span, end: bounds.end }
      : state.window,
    bounds,
  );
}

export function zoomChartTimeWindow(
  window: ChartTimeWindow,
  bounds: ChartTimeBounds,
  direction: 'in' | 'out',
): ChartTimeWindow {
  const total = bounds.end - bounds.start;
  const span = window.end - window.start;
  if (total <= MIN_WINDOW_MS || (direction === 'in' && span <= MIN_WINDOW_MS) || (direction === 'out' && span >= total)) return window;

  const nextSpan = direction === 'in'
    ? Math.max(MIN_WINDOW_MS, span * 0.75)
    : Math.min(total, span / 0.75);
  const center = (window.start + window.end) / 2;
  return clampWindow({ start: center - nextSpan / 2, end: center + nextSpan / 2 }, bounds);
}

export function panChartTimeWindow(
  window: ChartTimeWindow,
  bounds: ChartTimeBounds,
  direction: -1 | 1,
): ChartTimeWindow {
  const span = window.end - window.start;
  if (span >= bounds.end - bounds.start) return window;
  const shift = direction * Math.max(MIN_WINDOW_MS, span * 0.25);
  return clampWindow({ start: window.start + shift, end: window.end + shift }, bounds);
}
