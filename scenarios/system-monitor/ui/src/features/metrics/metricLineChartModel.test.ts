import { describe, expect, it } from 'vitest';
import {
  datedChartSamples,
  metricHistoryChartStatus,
} from './metricLineChartModel';

const now = Date.parse('2026-12-09T12:00:00Z');

describe('datedChartSamples', () => {
  it('omits malformed and future timestamps and counts each rejected observation', () => {
    const result = datedChartSamples([
      { timestamp: '2026-12-09T11:59:00Z', value: 1 },
      { timestamp: 'not-a-time', value: 2 },
      { timestamp: '2099-01-01T00:00:00Z', value: 3 }
    ], now);
    expect(result.points.map(point => point.value)).toEqual([1]);
    expect(result.invalidCount).toBe(2);
  });

  it('breaks continuity after an omitted observation', () => {
    const result = datedChartSamples([
      { timestamp: '2026-12-09T11:58:00Z', value: 1 },
      { timestamp: 'invalid', value: 2 },
      { timestamp: '2026-12-09T11:59:00Z', value: 3 },
    ], now);
    expect(result.points.map(point => point.gapBefore ?? false)).toEqual([false, true]);
    expect(result.invalidCount).toBe(1);
  });

  it('sorts accepted observations chronologically while preserving stable order for equal timestamps', () => {
    const first = { timestamp: '2026-12-09T11:58:00Z', value: 1 };
    const equalTime = { timestamp: '2026-12-09T11:58:00Z', value: 2 };
    const latest = { timestamp: '2026-12-09T11:59:00Z', value: 3 };
    expect(datedChartSamples([latest, first, equalTime], now).points).toEqual([first, equalTime, latest]);
  });

  it('returns no dated samples when every timestamp is invalid or future', () => {
    expect(datedChartSamples([
      { timestamp: 'invalid', value: 10 },
      { timestamp: '2099-01-01T00:00:00Z', value: 20 }
    ], now)).toEqual({ points: [], times: [], invalidCount: 2 });
  });
});

describe('metricHistoryChartStatus', () => {
  it('keeps same-window last-good history visible during a failed refresh', () => {
    expect(metricHistoryChartStatus({ windowSeconds: 3600 }, true, 3600)).toBe('ready');
  });

  it('reserves the chart while a newly selected range is loading', () => {
    expect(metricHistoryChartStatus({ windowSeconds: 3600 }, false, 21600)).toBe('loading');
  });

  it('does not show a previous range as current after its replacement request fails', () => {
    expect(metricHistoryChartStatus({ windowSeconds: 3600 }, true, 21600)).toBe('error');
  });

  it('loads when no successful range has arrived yet', () => {
    expect(metricHistoryChartStatus(null, false, 3600)).toBe('loading');
  });
});

