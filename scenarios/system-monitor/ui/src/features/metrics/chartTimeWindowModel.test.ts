import { describe, expect, it } from 'vitest';
import {
  deriveChartTimeBounds,
  panChartTimeWindow,
  resolveChartTimeWindow,
  zoomChartTimeWindow,
  type ChartTimeWindowState,
} from './chartTimeWindowModel';

const points = (start: number, count: number, stepSeconds = 60) =>
  Array.from({ length: count }, (_, index) => ({ timestamp: new Date(start + index * stepSeconds * 1_000).toISOString() }));

describe('shared chart time window', () => {
  const bounds = { start: 0, end: 60_000 };

  it('uses the union of valid dated observations and excludes invalid or future points', () => {
    expect(deriveChartTimeBounds([
      points(10_000, 2, 30),
      [{ timestamp: 'invalid' }, { timestamp: new Date(100_000).toISOString() }],
      points(0, 1),
    ], 60_000)).toEqual({ start: 0, end: 40_000 });
  });

  it('zooms and pans one absolute interval that every signal can share', () => {
    const zoomed = zoomChartTimeWindow(bounds, bounds, 'in');
    expect(zoomed).toEqual({ start: 7_500, end: 52_500 });
    expect(panChartTimeWindow(zoomed, bounds, 1)).toEqual({ start: 15_000, end: 60_000 });
  });

  it('resets on a requested range change, follows new samples at the live edge, and preserves a historical inspection', () => {
    const state: ChartTimeWindowState = {
      rangeKey: '1h', extent: bounds, window: { start: 15_000, end: 60_000 },
    };
    const extended = { start: 0, end: 70_000 };
    expect(resolveChartTimeWindow(state, extended, '1h')).toEqual({ start: 25_000, end: 70_000 });
    expect(resolveChartTimeWindow(state, extended, '6h')).toEqual(extended);
    expect(resolveChartTimeWindow({ ...state, window: { start: 10_000, end: 40_000 } }, extended, '1h'))
      .toEqual({ start: 10_000, end: 40_000 });
  });

  it('keeps windows within the available time extent', () => {
    expect(panChartTimeWindow({ start: 0, end: 60_000 }, bounds, -1)).toEqual({ start: 0, end: 60_000 });
    expect(zoomChartTimeWindow(bounds, bounds, 'out')).toBe(bounds);
  });
});
