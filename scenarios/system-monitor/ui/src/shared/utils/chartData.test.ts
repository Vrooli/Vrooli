import { describe, it, expect } from 'vitest';

import { combineDiskSeries, combineFlowSeries, combineMemorySeries } from './chartData';

describe('combineMemorySeries', () => {
  it('merges memory and swap readings that share a timestamp into one point', () => {
    const result = combineMemorySeries(
      [{ timestamp: '2026-08-21T20:00:00Z', value: 37.4 }],
      [{ timestamp: '2026-08-21T20:00:00Z', value: 33.1 }]
    );
    expect(result).toEqual([{ timestamp: '2026-08-21T20:00:00Z', memory: 37.4, swap: 33.1 }]);
  });

  it('joins by collection cycle and preserves distinct cycles with a shared timestamp', () => {
    const result = combineMemorySeries(
      [
        { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-a', value: 37 },
        { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-b', value: 38 },
      ],
      [
        { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-a', value: 10 },
        { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-b', value: 11 },
      ],
    );
    expect(result).toEqual([
      { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-a', memory: 37, swap: 10 },
      { timestamp: '2026-08-21T20:00:00Z', cycleId: 'cycle-b', memory: 38, swap: 11 },
    ]);
  });

  // The whole point of the swap series is showing divergence: memory flat and
  // healthy while swap climbs. Both must survive the merge independently.
  it('keeps memory and swap independent when they diverge', () => {
    const result = combineMemorySeries(
      [
        { timestamp: '2026-08-21T20:00:00Z', value: 37 },
        { timestamp: '2026-08-21T20:00:05Z', value: 37 }
      ],
      [
        { timestamp: '2026-08-21T20:00:00Z', value: 10 },
        { timestamp: '2026-08-21T20:00:05Z', value: 46 }
      ]
    );
    expect(result.map(p => p.memory)).toEqual([37, 37]);
    expect(result.map(p => p.swap)).toEqual([10, 46]);
  });

  it('sorts by timestamp regardless of input order', () => {
    const result = combineMemorySeries(
      [
        { timestamp: '2026-08-21T20:00:10Z', value: 3 },
        { timestamp: '2026-08-21T20:00:00Z', value: 1 }
      ],
      []
    );
    expect(result.map(p => p.timestamp)).toEqual([
      '2026-08-21T20:00:00Z',
      '2026-08-21T20:00:10Z'
    ]);
  });

  // A missing swap reading must leave the key undefined so the line breaks,
  // rather than defaulting to 0 and drawing a false "swap emptied" cliff.
  it('leaves a series undefined at timestamps where it has no reading', () => {
    const result = combineMemorySeries(
      [{ timestamp: '2026-08-21T20:00:00Z', value: 37.4 }],
      []
    );
    const sample = result.at(0);
    if (!sample) throw new Error('Expected one combined memory sample');
    expect(sample.memory).toBe(37.4);
    expect(sample.swap).toBeUndefined();
  });

  it('drops non-finite readings instead of plotting them', () => {
    const result = combineMemorySeries(
      [{ timestamp: '2026-08-21T20:00:00Z', value: Number.NaN }],
      [{ timestamp: '2026-08-21T20:00:00Z', value: 12 }]
    );
    const sample = result.at(0);
    if (!sample) throw new Error('Expected one combined memory sample');
    expect(sample.memory).toBeUndefined();
    expect(sample.swap).toBe(12);
  });

  it('returns an empty array when neither series has data', () => {
    expect(combineMemorySeries(undefined, undefined)).toEqual([]);
  });
});

describe('combineDiskSeries', () => {
  it('rejects conflicting observation times within a collection cycle', () => {
    expect(combineDiskSeries(
      [{ timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 1 }],
      [{ timestamp: '2026-01-01T00:00:01Z', cycleId: 'cycle-a', value: 2 }],
    )).toEqual([]);
  });
});

describe('combineFlowSeries', () => {
  it('preserves missing samples instead of inventing zero flow', () => {
    expect(combineFlowSeries([
      { key: 'swapTraffic', points: [{ timestamp: '2026-01-01T00:00:00Z', value: 12 }] },
      { key: 'majorFaults', points: [] }
    ])).toEqual([{ timestamp: '2026-01-01T00:00:00Z', swapTraffic: 12 }]);
  });

  it('merges the swap level and traffic series for the dual-axis chart', () => {
    expect(combineFlowSeries([
      { key: 'swapLevel', points: [{ timestamp: '2026-01-01T00:00:00Z', value: 45 }] },
      { key: 'swapTraffic', points: [{ timestamp: '2026-01-01T00:00:00Z', value: 128 }] }
    ])).toEqual([{ timestamp: '2026-01-01T00:00:00Z', swapLevel: 45, swapTraffic: 128 }]);
  });

  it('does not merge different cycles that share a timestamp', () => {
    expect(combineFlowSeries([
      { key: 'swapLevel', points: [{ timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 45 }] },
      { key: 'swapTraffic', points: [{ timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-b', value: 128 }] },
    ])).toEqual([
      { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', swapLevel: 45 },
      { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-b', swapTraffic: 128 },
    ]);
  });
});
