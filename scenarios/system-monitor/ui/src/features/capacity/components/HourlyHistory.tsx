import { HourlyProcesses } from './HourlyProcesses';
import { useState } from 'react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatConsumerCores, formatPoolAmount, orderPools, parseInstant, poolShortLabel } from '../capacityFormat';
import type { PoolUsage } from '../types';
import './HourlyHistory.css';

const hourMs = 3_600_000;
const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' });
const stamp = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' });

export function HourlyHistory({ pools, observedAt }: { pools: PoolUsage[]; observedAt: string }) {
  const [selected, select] = useState<number>();
  const observed = parseInstant(observedAt);
  if (!observed) return <p role="status">Observation time unavailable.</p>;
  const end = Math.floor(observed.getTime() / hourMs) * hourMs;
  const start = end - 23 * hourMs;
  const times = Array.from({ length: 24 }, (_, i) => start + i * hourMs);
  const series = orderPools(pools).map(pool => {
    const readings = new Map(pool.recentHours.filter(h => h.samples > 0n).map(h => [Date.parse(h.hour), h]));
    return { pool, slots: times.map(t => readings.get(t)) };
  });
  const latest = times.reduce((last, _, i) => series.some(row => row.slots[i]) ? i : last, -1);
  const index = selected !== undefined && selected >= start && selected <= end ? (selected - start) / hourMs : latest;
  const instant = start + index * hourMs;
  const label = stamp.format(instant) + ' UTC';
  return <SurfaceCard className="record-card record-card--lead hourly-history">
    <div className="record-heading"><h2>Hourly occupancy</h2>{latest >= 0 && <span>{label}</span>}</div>
    {latest < 0 ? <p>No samples in the last 24 hours.</p> : <>
      <p>Includes active reservations beyond measured use. Bars stop at capacity.</p>
      <div className="record-key">
        <span className="capacity-hour__mean">Average</span>
        <span className="capacity-hour__peak">Peak</span>
        <span className="hourly-gap">No sample</span>
      </div>
      <div>
        <input className="hourly-scrub" type="range" aria-label="Inspect recorded hour" aria-valuetext={label}
          min={0} max={23} value={index} onChange={event => { select(start + Number(event.target.value) * hourMs); }} />
        <div className="record-heading">{[0, 6, 12, 18, 23].map(i => <span key={i}>{clock.format(start + i * hourMs)}</span>)}</div>
      </div>
      {series.map(({ pool, slots }) => {
        const reading = slots[index];
        const name = poolShortLabel(pool.pool, pool.gpuIndex);
        const amount = (value: bigint) => pool.pool === 'cpu' ? formatConsumerCores(value) : formatPoolAmount(pool.pool, value);
        return <section key={pool.pool} aria-label={name}>
          <div className="record-heading">
            <h3>{name}</h3>
            {reading ? <span className="hourly-values">
              <span>{amount(reading.usedMean)} average</span>
              <b>{amount(reading.usedPeak)} peak</b>
            </span> : <span>No sample</span>}
          </div>
          <div className="hourly-columns" aria-hidden="true">
            {slots.map((slot, i) => {
              const height = (value: bigint) => slot && slot.total > 0n ? String(Math.min(100, Number(value) / Number(slot.total) * 100)) + '%' : '0%';
              return <div key={i} data-current={i === index} data-gap={!slot} data-over={slot && slot.total > 0n && slot.usedPeak > slot.total}>
                {slot && slot.total > 0n && <>
                  <i style={{ height: height(slot.usedPeak) }} />
                  <i style={{ height: height(slot.usedMean) }} />
                </>}
              </div>;
            })}
          </div>
          {reading && reading.total > 0n && reading.usedPeak > reading.total &&
            <p className="hourly-excess">Peak exceeded capacity by {amount(reading.usedPeak - reading.total)}</p>}
          {reading && <details>
            <summary>{String(reading.samples)} {reading.samples === 1n ? 'sample' : 'samples'} · {reading.total > 0n ? amount(reading.total) + ' capacity' : 'Capacity unavailable'}</summary>
            <p>Peak reserved {amount(reading.heldPeak)} · Peak that cannot yield {amount(reading.firmPeak)}</p>
          </details>}
        </section>;
      })}
      <HourlyProcesses key={instant} start={instant} end={Math.min(observed.getTime(), instant + hourMs)} />
      <p>UTC · The current hour is still being recorded. Peaks may occur at different times.</p>
    </>}
  </SurfaceCard>;
}
