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

// The resource strip is only 50–100px wide. Keep the measured extrema in
// time order in each column, with separate endpoints for every continuous run.
export function sparkSegments(segments: Segments): Segments {
  return segments.map(run => {
    const first = run[0];
    const last = run.at(-1);
    if (!first || !last || run.length <= 2) return run;
    const preview = [first];
    const column = (x: number) => Math.min(15, Math.floor(16 * x / 600));
    let low = first;
    let high = first;
    const emit = () => {
      const [a, b] = low.x <= high.x ? [low, high] : [high, low];
      if (a !== preview.at(-1)) preview.push(a);
      if (b !== a) preview.push(b);
    };
    for (const point of run) {
      if (column(point.x) !== column(low.x)) {
        emit();
        low = high = point;
      } else {
        if (point.y < low.y) low = point;
        if (point.y > high.y) high = point;
      }
    }
    emit();
    if (last !== preview.at(-1)) preview.push(last);
    return preview;
  });
}
