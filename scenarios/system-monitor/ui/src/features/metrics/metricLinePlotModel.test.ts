import { describe, expect, it } from 'vitest';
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
    [[0, 1.6], [0, 0.5, 1, 1.6]],
    [[490, 1010], [490, 600, 800, 1010]],
    [[0, 0.4], [0, 0.1, 0.2, 0.3, 0.4]],
  ] as Array<[[number, number], number[]]>)('uses readable linear intervals for %j', (domain, expected) => {
    expect(metricAxisTicks(domain, 'linear')).toEqual(expected);
  });

  it('leaves room beside both endpoints on logarithmic axes', () => {
    expect(metricAxisTicks([.99, 101], 'log')).toEqual([.99, 10, 101]);
  });

  it('keeps axis ticks finite, ordered, unique, and inside the requested domain', () => {
    for (const domain of [[0.17, 0.93], [-12, 37], [1e-8, 1e-7], [0, 1e9]] as Array<[number, number]>) {
      const ticks = metricAxisTicks(domain, 'linear');
      expect(ticks[0]).toBe(domain[0]);
      expect(ticks.at(-1)).toBe(domain[1]);
      expect(ticks.every(Number.isFinite)).toBe(true);
      expect(ticks.every((tick, index) => tick >= domain[0] && tick <= domain[1] && (index === 0 || tick > (ticks[index - 1] ?? -Infinity)))).toBe(true);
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
    const latest = outOfOrder[0];
    if (!latest) throw new Error("Missing fixture");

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

    expect(buildMetricLinePath(sparse, { dataKey: 'value' }, [0, 100], 'linear', undefined, window).path)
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
    const times = samples.map(sample => Date.parse(sample.timestamp));
    expect(nearestMetricSample(times, Date.parse(firstTimestamp) - 1)).toBe(0);
    expect(nearestMetricSample(times, Date.parse('2026-01-01T00:00:05Z'))).toBe(0);
    expect(nearestMetricSample(times, Date.parse(lastTimestamp) + 1)).toBe(1);
    expect(nearestMetricSample(times, Number.NaN)).toBe(-1);
  });

  it('keeps pointer lookup logarithmic for long histories', () => {
    let reads = 0;
    const history = new Proxy(Array.from({ length: 65536 }, (_, i) => i * 1000), {
      get(target, key, receiver): unknown {
        if (key !== 'length') reads++;
        return Reflect.get(target, key, receiver);
      }
    });
    expect(nearestMetricSample(history, 777200)).toBe(777);
    expect(reads).toBeLessThanOrEqual(18);
  });

  it('returns independent closed fills and visible singleton dots around gaps', () => {
    const points = [20, 40, 50, 60, null, 30].map((cpu, i) => ({
      cpu, timestamp: new Date(i * 1000).toISOString(), gapBefore: i === 2,
    }));
    const { area, dots } = buildMetricLinePath(points, { dataKey: 'cpu' }, [0, 100], 'linear');
    expect(area).toBe('M0.00,220.00 L200.00,168.00 V272 H0.00 Z M400.00,142.00 L600.00,116.00 V272 H400.00 Z');
    expect(dots).toBe('M1000.00,194.00h0');
  });

  it('starts a new path at missing observations and explicit collector gaps', () => {
    const points: MetricChartPoint[] = [
      { timestamp: firstTimestamp, cpu: 10 },
      { timestamp: '2026-01-01T00:00:05Z', cpu: null },
      { timestamp: lastTimestamp, cpu: 30, gapBefore: true },
    ];
    const path = buildMetricLinePath(points, { dataKey: 'cpu' }, [0, 40], 'linear').path;
    expect((path.match(/M/g) ?? [])).toHaveLength(2);
    expect((path.match(/L/g) ?? [])).toHaveLength(0);
  });

  it('omits nonpositive log values instead of placing them on a healthy line', () => {
    const points: MetricChartPoint[] = [
      { timestamp: firstTimestamp, cpu: 1 },
      { timestamp: '2026-01-01T00:00:05Z', cpu: 0 },
      { timestamp: lastTimestamp, cpu: 10 },
    ];
    expect((buildMetricLinePath(points, { dataKey: 'cpu' }, [1, 10], 'log').path.match(/M/g) ?? [])).toHaveLength(2);
  });
});
