import { SaveForecast } from './SavedForecast';
import { useId, useState } from 'react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatAmountBytes, formatClock } from '../capacityFormat';
import type { PoolUsage } from '../types';
import './MemoryHeadroom.css';

const hourLabel = new Intl.DateTimeFormat(undefined, {
  weekday: 'short', hour: 'numeric', minute: '2-digit', timeZoneName: 'shortOffset',
});

type Run = { start: string; end: string };
const hourMs = 3_600_000;

// The memory series includes the current hour. Job starts begin next hour.
// Align by instant, including repeated clock hours and fractional final hours.
type Point = Pick<PoolUsage['ahead'][number], 'hour' | 'known' | 'room'>;

function forecastHours(ahead: Point[], windows?: Run[]): Point[] {
  const first = windows?.[0];
  const last = windows?.at(-1);
  if (!first || !last) return ahead;
  const start = Date.parse(first.start);
  const count = Math.ceil((Date.parse(last.end) - start) / hourMs);
  if (!Number.isFinite(count) || count < 1 || count > 24) return [];
  const points = new Map(ahead.map(h => [Date.parse(h.hour), h]));
  return Array.from({ length: count }, (_, i) => {
    const at = start + i * hourMs;
    return points.get(at) ?? { hour: new Date(at).toISOString(), known: false, room: 0n };
  });
}

function runReading(hours: Point[], run: Run) {
  const start = Date.parse(run.start);
  const offset = hours.findIndex(h => Date.parse(h.hour) === start);
  const count = (Date.parse(run.end) - start) / hourMs;
  if (offset < 0 || !(count > 0) || offset + count > hours.length) return;
  const covered = hours.slice(offset, offset + Math.ceil(count));
  const text = covered.every(h => h.known)
    ? formatAmountBytes(Math.min(...covered.map(h => Number(h.room)))) + ' minimum forecast room during this run'
    : 'Memory forecast incomplete for this run';
  return { offset, count, text: hourLabel.format(new Date(start)) + ' · ' + text };
}

/** One step per broker hour. Unknown hours are gaps, never interpolated. */
export function MemoryHeadroom({ pool, ram, run, windows, observedAt }: { observedAt?: string; pool: PoolUsage; ram: string; run?: Run; windows?: Run[] }) {
  const gradient = useId();
  const [selected, select] = useState(0);
  const hours = forecastHours(pool.ahead, windows);
  const index = Math.min(selected, hours.length - 1);
  const current = hours[index];
  if (!current || hours.some(h => !Number.isFinite(Date.parse(h.hour)))) return null;

  const request = Number(ram) > 0 && Number(ram) <= 2097151 ? Math.ceil(Number(ram) * 1024) * 2 ** 20 : 0;
  const known = hours.filter(h => h.known);
  const peak = Math.max(0, ...known.map(h => Number(h.room)));
  const scale = Math.max(peak, request, 1);
  const y = (bytes: number) => 96 - 90 * bytes / scale;
  const reading = hourLabel.format(new Date(current.hour)) + ' · ' +
    (current.known ? formatAmountBytes(current.room) + ' forecast room' : 'Unknown');
  const band = run && runReading(hours, run);
  const width = 480 / hours.length;
  const missing = hours.length - known.length;
  return <SurfaceCard className="job-fit__chart">
    <div className="job-fit__chart-head">
      <h4>Local memory forecast</h4>
      {known.length > 0 && <span>{formatAmountBytes(peak)} peak</span>}
    </div>
    {known.length > 0 ? <>
      <div className="job-fit__plot">
        <svg viewBox="0 0 480 100" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id={gradient} x1="0" y1="0" x2="0" y2="1">
              <stop stopColor="var(--color-primary)" stopOpacity=".36" />
              <stop offset="1" stopColor="var(--color-primary)" stopOpacity=".02" />
            </linearGradient>
          </defs>
          {hours.map((hour, i) => {
            const x = width * i;
            if (!hour.known) return <rect key={hour.hour} x={x+1} width={width-2} height={96} fill="currentColor" opacity=".09" />;
            const top = y(Number(hour.room));
            const prev = hours[i-1];
            return <g key={hour.hour}>
              <rect x={x} y={top} width={width} height={96-top} fill={`url(#${gradient})`} />
              <path d={['M', x, prev?.known ? y(Number(prev.room)) : top, 'V', top, 'h', width].join(' ')}
                stroke="var(--color-primary)" strokeWidth="2" vectorEffect="non-scaling-stroke" fill="none" />
            </g>;
          })}
          {request > 0 && <path d={['M0', y(request), 'h480'].join(' ')} stroke="var(--color-warning-foreground)" strokeDasharray="5 4" vectorEffect="non-scaling-stroke" />}
          <rect x={(band?.offset ?? index)*width} y="1" width={(band?.count ?? 1)*width} height="98"
            fill="currentColor" fillOpacity=".09" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
        </svg>
        {!band && <input type="range" aria-label="Inspect memory forecast" min={0} max={hours.length-1}
          value={index} aria-valuetext={reading} onChange={e => { select(Number(e.target.value)); }} />}
      </div>
      <div className="job-fit__axis" aria-hidden="true">{hours.map((h,i) =>
        i % Math.ceil(hours.length/4) === 0 ? <span key={h.hour}>{formatClock(h.hour)}</span> : null)}</div>
      <p aria-live={band ? "polite" : undefined} aria-atomic="true">{band?.text ?? reading}</p>
      <p className="text-muted job-fit__legend">{request > 0 && <span className="job-fit__reference">{formatAmountBytes(request)} requested</span>}
        {missing > 0 && <span>{missing} of {hours.length} hours unknown</span>}</p>
      <SaveForecast observedAt={observedAt} request={request}
        hours={band ? hours.slice(band.offset, band.offset + Math.ceil(band.count)) : hours}
        runEnd={band && run ? Date.parse(run.end) : undefined} />
    </> : <p>No memory forecast for these hours. Check current capacity again before starting.</p>}
  </SurfaceCard>;
}
