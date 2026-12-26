/**
 * Pure data-builder functions for chart series.
 *
 * Extracted from metricHelpers.tsx so that the JSX render helpers can stay
 * in that file while pure transforms live in shared/utils.
 */

import type { ChartDataPoint } from '../../types';

interface SingleSeriesPoint {
	[key: string]: string | number | boolean | undefined;
  timestamp: string;
  cycleId?: string;
  value: number;
	gapBefore?: boolean;
}

const cycleKey = (point: { cycleId?: string; timestamp: string }): string =>
  point.cycleId ? `cycle:${point.cycleId}` : `legacy-time:${point.timestamp}`;

/** Normalise a time series while preserving the source collection identity. */
export const buildSingleSeriesData = (series?: ChartDataPoint[]): SingleSeriesPoint[] => {
  if (!series || series.length === 0) {
    return [];
  }
  return [...series]
    .map(point => ({ timestamp: point.timestamp, value: Number(point.value), ...(point.cycleId ? { cycleId: point.cycleId } : {}), ...(point.gapBefore ? { gapBefore: true } : {}) }))
    .filter(point => !Number.isNaN(point.value))
    .sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
};

/** Join disk rates by cycle identity and reject conflicting times within a cycle. */
export const combineDiskSeries = (readSeries?: ChartDataPoint[], writeSeries?: ChartDataPoint[]) => {
  type DiskCycle = { key: string; timestamp: string; cycleId?: string; read?: number; write?: number; gapBefore?: boolean };
  const combined = new Map<string, DiskCycle>();
  const conflictingCycles = new Set<string>();
  const add = (point: ChartDataPoint, direction: 'read' | 'write') => {
    const key = cycleKey(point);
    const existing = combined.get(key);
    if (existing && existing.timestamp !== point.timestamp) {
      conflictingCycles.add(key);
      return;
    }
    const cycle = existing ?? { key, timestamp: point.timestamp, ...(point.cycleId ? { cycleId: point.cycleId } : {}) };
    cycle[direction] = Number.isFinite(point.value) ? point.value : undefined;
    cycle.gapBefore = cycle.gapBefore || point.gapBefore || undefined;
    combined.set(key, cycle);
  };
  (readSeries ?? []).forEach(point => { add(point, 'read'); });
  (writeSeries ?? []).forEach(point => { add(point, 'write'); });
  return Array.from(combined.values())
    .filter(({ key }) => !conflictingCycles.has(key))
    .map(({ key: _key, ...point }) => point)
    .sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
};

/**
 * Merge memory and swap series by collection cycle (timestamp for legacy data).
 *
 * The two are plotted together deliberately: memory utilisation can sit in a
 * healthy band while swap fills, and that divergence is invisible on a
 * memory-only chart. Points are kept `undefined` rather than zero when a
 * series has no reading at that timestamp, so the chart renderer breaks the line instead
 * of drawing a false drop to 0%.
 */
export const combineMemorySeries = (
  memorySeries?: ChartDataPoint[],
  swapSeries?: ChartDataPoint[]
) => {
  const combined = new Map<string, { timestamp: string; cycleId?: string; memory?: number; swap?: number }>();
  const upsert = (point: ChartDataPoint, key: 'memory' | 'swap') => {
    const value = Number(point.value);
    if (!Number.isFinite(value)) return;
    const observationKey = cycleKey(point);
    const existing = combined.get(observationKey) ?? { timestamp: point.timestamp, ...(point.cycleId ? { cycleId: point.cycleId } : {}) };
    existing[key] = value;
    combined.set(observationKey, existing);
  };
	(memorySeries ?? []).forEach(point => { upsert(point, 'memory'); });
	(swapSeries ?? []).forEach(point => { upsert(point, 'swap'); });
  return Array.from(combined.values()).sort(
    (a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime()
  );
};

export const combineFlowSeries = (series: Array<{ key: string; points?: ChartDataPoint[] }>) => {
  type FlowPoint = { timestamp: string; cycleId?: string } & Record<string, string | number>;
  const combined = new Map<string, FlowPoint>();
  for (const { key, points } of series) for (const point of points ?? []) {
    const value = Number(point.value);
    if (!Number.isFinite(value)) continue;
    const observationKey = cycleKey(point);
    const existing: FlowPoint = combined.get(observationKey) ?? { timestamp: point.timestamp, ...(point.cycleId ? { cycleId: point.cycleId } : {}) };
    existing[key] = value;
    combined.set(observationKey, existing);
  }
  return Array.from(combined.values()).sort((a, b) => new Date(String(a.timestamp)).getTime() - new Date(String(b.timestamp)).getTime());
};
