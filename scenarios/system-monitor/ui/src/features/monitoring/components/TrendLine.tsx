import { SignalArea } from '../../../shared/components/SignalArea';
import { useId } from 'react';
import { sparkSegments, type Segments } from './trendSegments';

function paths(segments: Segments) {
  let line = '';
  let area = '';
  let isolated = '';
  for (const segment of segments) {
    const first = segment[0];
    const last = segment.at(-1);
    if (!first || !last) continue;
    const path = segment.map(({ x, y }, i) => (i ? 'L' : 'M') + x.toFixed(2) + ',' + y.toFixed(2)).join('');
    // A move command alone paints nothing. Draw a point and an isolated
    // stem without inventing a line through a missed sampling cycle.
    if (segment.length === 1) {
      line += path + 'h.01';
      isolated += path + 'V100';
      continue;
    }
    line += path;
    area += path + 'V100H' + first.x.toFixed(2) + 'Z';
  }
  return { line, area, isolated };
}

export function Sparkline({ segments }: { segments: Segments }) {
  return <svg className="focus-spark" viewBox="0 0 600 100" preserveAspectRatio="none" aria-hidden="true">
    <path d={paths(sparkSegments(segments)).line} fill="none" strokeLinecap="round" stroke="currentColor" strokeWidth="1.7" vectorEffect="non-scaling-stroke" />
  </svg>;
}

export function TrendLine({ segments, summary, threshold, contours = false }: {
  segments: Segments; summary: string; threshold?: number; contours?: boolean;
}) {
  const id = useId();
  const { line, area, isolated } = paths(segments);
  const color = contours ? 'url(#' + id + '-spectrum)' : 'currentColor';
  const last = segments.at(-1)?.at(-1);
  return <svg viewBox="0 0 600 100" preserveAspectRatio="none" role="img" aria-label={summary}>
    {contours ? <SignalArea id={id} width={600} color="currentColor" area={area} />
      : <path d={area} fill="currentColor" opacity=".1" />}
    {isolated && <path d={isolated} stroke={color} strokeWidth="1" opacity=".18" fill="none" vectorEffect="non-scaling-stroke" />}
    <path d={line} fill="none" stroke={color} strokeLinejoin="round" strokeLinecap="round"
      strokeWidth={contours ? 'var(--focus-stroke)' : 2} vectorEffect="non-scaling-stroke" />
    {threshold !== undefined && <line x1="0" x2="600" y1={100 - threshold} y2={100 - threshold}
      stroke="var(--color-warning-foreground)" strokeDasharray="5 5" vectorEffect="non-scaling-stroke" />}
    {last && <path className="focus-dot" d={`M${String(last.x)},${String(last.y)}h.01`} stroke="currentColor" strokeLinecap="round"
      strokeWidth={contours ? 11 : 4} vectorEffect="non-scaling-stroke" />}
  </svg>;
}
