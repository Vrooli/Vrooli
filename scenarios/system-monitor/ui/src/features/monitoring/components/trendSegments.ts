import type { ChartDataPoint } from '../../../types';

export function trendSegments(points: ChartDataPoint[], start: number, end: number, interval: number, max = 100) {
  const segments: { x: number; y: number }[][] = [];
  let previous = -Infinity;
  for (const point of points) {
    const at = Date.parse(point.timestamp);
    if (!(end > start && at >= start && at <= end && point.value >= 0 && point.value <= max)) {
      previous = -Infinity;
      continue;
    }
    if (point.gapBefore || at <= previous || previous === -Infinity || (interval > 0 && at - previous > interval * 1500)) {
      segments.push([]);
    }
    segments.at(-1)?.push({ x: 600 * (at - start) / (end - start), y: 100 - point.value / max * 100 });
    previous = at;
  }
  return segments;
}

export type Segments = ReturnType<typeof trendSegments>;
