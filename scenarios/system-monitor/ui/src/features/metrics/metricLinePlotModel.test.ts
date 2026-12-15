import { describe, expect, it, vi } from 'vitest';
import { buildMetricLinePath, metricAxisTicks, metricAxisY, metricChartPointPosition, metricChartTimePosition, metricChartTimeTicks, nearestMetricSample, resolveMetricAxisDomain } from './metricLinePlotModel';
import type { MetricChartPoint } from './metricLineChartModel';

const firstTimestamp = '2026-01-01T00:00:00Z';
const lastTimestamp = '2026-01-01T00:00:10Z';
const samples: MetricChartPoint[] = [
  { timestamp: firstTimestamp, cpu: 20, memory: 10 },
  { timestamp: lastTimestamp, cpu: 40, memory: 30 },
];

describe('metricLinePlotModel', () => {
  it('resolves each axis from only its own visible evidence', () => {
    const lines = [{ dataKey: 'cpu' }, { dataKey: 'memory', yAxisId: 'right' as const }];
    expect(resolveMetricAxisDomain(samples, lines, 'left', ['auto', 'auto'], 'linear')).toEqual([20, 40]);
    expect(resolveMetricAxisDomain(samples, lines, 'right', ['auto', 'auto'], 'linear')).toEqual([10, 30]);
  });

  it('maps log ticks and values monotonically across the plot', () => {
    const ticks = metricAxisTicks([1, 1000], 'log');
    expect(ticks).toEqual([1, 10, 100, 1000]);
    expect(metricAxisY(1, [1, 1000], 'log')).toBeGreaterThan(metricAxisY(1000, [1, 1000], 'log'));
  });

  it.each([
    [[0, 100], [0, 25, 50, 75, 100]],
    [[0, 1.6], [0, 0.5, 1, 1.5, 1.6]],
    [[0, 0.4], [0, 0.1, 0.2, 0.3, 0.4]],
  ] as Array<[[number, number], number[]]>)('uses readable linear intervals for %j', (domain, expected) => {
    expect(metricAxisTicks(domain, 'linear')).toEqual(expected);
  });

  it('keeps axis ticks finite, ordered, unique, and inside the requested domain', () => {
    for (const domain of [[0.17, 0.93], [-12, 37], [1e-8, 1e-7], [0, 1e9]] as Array<[number, number]>) {
      const ticks = metricAxisTicks(domain, 'linear');
      expect(ticks[0]).toBe(domain[0]);
      expect(ticks.at(-1)).toBe(domain[1]);
      expect(ticks.every(Number.isFinite)).toBe(true);
      expect(ticks.every((tick, index) => tick >= domain[0] && tick <= domain[1] && (index === 0 || tick > ticks[index - 1]!))).toBe(true);
    }
  });

  it('uses a single centered time label when the window contains one timestamp', () => {
    const ticks = metricChartTimeTicks([{ timestamp: firstTimestamp, cpu: 20, memory: 10 }]);
    expect(ticks).toHaveLength(1);
    expect(ticks[0]?.x).toBe(500);
  });

  it('derives the implicit time range from timestamps, not array order', () => {
    const outOfOrder: MetricChartPoint[] = [
      { timestamp: lastTimestamp, value: 80 },
      { timestamp: firstTimestamp, value: 20 },
    ];
    const latest = outOfOrder[0]!;

    expect(metricChartPointPosition(outOfOrder, latest, 'value', [0, 100], 'linear')?.x).toBe(1000);
    expect(metricChartTimeTicks(outOfOrder, 2).map(tick => tick.timestamp)).toEqual([
      new Date(firstTimestamp).toISOString(),
      new Date(lastTimestamp).toISOString(),
    ]);
  });

  it('uses the shared inspection window for paths, isolated samples, and time ticks', () => {
    const window = {
      start: Date.parse('2026-01-01T00:00:00Z'),
      end: Date.parse('2026-01-01T00:00:10Z'),
    };
    const sparse: MetricChartPoint[] = [
      { timestamp: '2026-01-01T00:00:02Z', value: 20 },
      { timestamp: '2026-01-01T00:00:08Z', value: 40 },
    ];
    const single = { timestamp: '2026-01-01T00:00:05Z', value: 30 };

    expect(buildMetricLinePath(sparse, { dataKey: 'value' }, [0, 100], 'linear', undefined, window))
      .toMatch(/^M200\.00,[\d.]+ L800\.00,[\d.]+$/);
    expect(metricChartPointPosition([single], single, 'value', [0, 100], 'linear', undefined, window)?.x).toBe(500);
    expect(metricChartTimeTicks(sparse, 5, window).map(tick => [tick.x, tick.timestamp])).toEqual([
      [0, '2026-01-01T00:00:00.000Z'],
      [250, '2026-01-01T00:00:02.500Z'],
      [500, '2026-01-01T00:00:05.000Z'],
      [750, '2026-01-01T00:00:07.500Z'],
      [1000, '2026-01-01T00:00:10.000Z'],
    ]);
    expect(metricChartTimePosition(sparse, '2026-01-01T00:00:05Z', window)).toBe(500);
    expect(metricChartTimePosition(sparse, 'invalid', window)).toBeUndefined();
  });

  it('finds nearest ordered samples at the edges and preserves the earlier sample on a tie', () => {
    expect(nearestMetricSample(samples, Date.parse(firstTimestamp) - 1)?.timestamp).toBe(firstTimestamp);
    expect(nearestMetricSample(samples, Date.parse('2026-01-01T00:00:05Z'))?.timestamp).toBe(firstTimestamp);
    expect(nearestMetricSample(samples, Date.parse(lastTimestamp) + 1)?.timestamp).toBe(lastTimestamp);
    expect(nearestMetricSample(samples, Number.NaN)).toBeUndefined();
  });

  it('keeps pointer lookup logarithmic for long histories', () => {
    const start = Date.parse(firstTimestamp);
    const history = Array.from({ length: 1024 }, (_, index) => ({
      timestamp: new Date(start + index * 1_000).toISOString(), value: index,
    }));
    const parse = vi.spyOn(Date, 'parse');
    try {
      expect(nearestMetricSample(history, start + 777_200)?.value).toBe(777);
      expect(parse).toHaveBeenCalledTimes(12);
    } finally {
      parse.mockRestore();
    }
  });

  it('starts a new path at missing observations and explicit collector gaps', () => {
    const points: MetricChartPoint[] = [
      { timestamp: firstTimestamp, cpu: 10 },
      { timestamp: '2026-01-01T00:00:05Z', cpu: null },
      { timestamp: lastTimestamp, cpu: 30, gapBefore: true },
    ];
    const path = buildMetricLinePath(points, { dataKey: 'cpu' }, [0, 40], 'linear');
    expect((path.match(/M/g) ?? [])).toHaveLength(2);
    expect((path.match(/L/g) ?? [])).toHaveLength(0);
  });

  it('omits nonpositive log values instead of placing them on a healthy line', () => {
    const points: MetricChartPoint[] = [
      { timestamp: firstTimestamp, cpu: 1 },
      { timestamp: '2026-01-01T00:00:05Z', cpu: 0 },
      { timestamp: lastTimestamp, cpu: 10 },
    ];
    expect((buildMetricLinePath(points, { dataKey: 'cpu' }, [1, 10], 'log').match(/M/g) ?? [])).toHaveLength(2);
  });
});
