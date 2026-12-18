import { useId, useMemo, useState, type CSSProperties } from 'react';
import { Clock3, Layers } from 'lucide-react';
import {
  formatClock,
  formatPoolAmount,
  formatWhen,
  orderPools,
  parseInstant,
  poolKind,
  poolShortLabel,
  toNumber,
  type HostClock,
} from '../capacityFormat';
import type { PoolUsage } from '../types';
import {
  HOUR_MS,
  TIMELINE_AHEAD_HOURS,
  TIMELINE_PAST_HOURS,
  TIMELINE_TOTAL_SLOTS,
  jobDisplayName,
  type EvaluatedJob,
} from '../scheduleModel';
import './CapacityTimeline.css';

const GRID_FRACTIONS = [0, 0.25, 0.5, 0.75, 1];
const LABEL_FRACTIONS = [0, 4, 8, 12, 16, 20, 24, 28];

export interface TimelineSummaryChip {
  label: string;
  tone?: 'good' | 'warn' | 'muted';
}

export interface TimelineSummary {
  headline: string;
  detail: string;
  chips?: TimelineSummaryChip[];
}

interface Slot {
  time: number;
  index: number;
  recorded?: {
    samples: bigint;
    usedPeak: bigint;
    usedMean: bigint;
    firmPeak: bigint;
    heldPeak: bigint;
    total: bigint;
  };
  forecast?: { known: boolean; firm: bigint; room: bigint };
}

interface TimelineProps {
  pools: PoolUsage[];
  observedAt?: string;
  clock?: HostClock;
  jobs?: EvaluatedJob[];
  selectedJobId?: string | null;
  onSelectJob?: (id: string) => void;
  summary?: TimelineSummary;
  className?: string;
  embedded?: boolean;
  compact?: boolean;
  minimal?: boolean;
  showLane?: boolean;
}

function poolTitle(pool: PoolUsage): string {
  if (pool.resourceKind === 'cpu' || pool.pool === 'cpu') return 'CPU · cores';
  const short = pool.pool === 'ram' ? 'Memory' : poolShortLabel(pool.pool, pool.gpuIndex);
  return `${short} · GiB`;
}

function itemRequestForPool(item: EvaluatedJob, pool: PoolUsage): number {
  if (!item.demand) return 0;
  const demand = item.demand;
  const kind = poolKind(pool.pool);
  if (kind === 'ram') return Math.max(0, demand.memoryMib) * 1024 * 1024;
  if (kind === 'cpu') return Math.max(0, demand.cpuMillis);
  if (kind === 'vram') {
    if (demand.gpuIndex !== undefined && demand.gpuIndex !== pool.gpuIndex) return 0;
    return Math.max(0, demand.gpuMemoryMib ?? 0) * 1024 * 1024;
  }
  return 0;
}

function amplitude(value: bigint | number): number {
  return Math.max(0, toNumber(value));
}

/**
 * A step path over one value per hourly slot. Missing slots break the line so
 * a gap is never drawn as zero. Values apply from the start of their slot.
 */
function stepPath(values: (number | null)[], y: (value: number) => number, svgWidth: number): string {
  const slotWidth = svgWidth / values.length;
  let path = '';
  let open = false;
  values.forEach((value, index) => {
    if (value === null) { open = false; return; }
    const x0 = index * slotWidth;
    const x1 = (index + 1) * slotWidth;
    const top = y(value);
    if (!open) {
      path += `M${x0} ${top}H${x1}`;
      open = true;
      return;
    }
    const previous = values[index - 1];
    if (previous === null || previous === undefined) {
      path += `M${x0} ${top}H${x1}`;
      return;
    }
    path += `V${top}H${x1}`;
  });
  return path;
}

function areaPath(values: (number | null)[], y: (value: number) => number, baseline: number, svgWidth: number): string {
  const slotWidth = svgWidth / values.length;
  let path = '';
  let start = -1;
  const flush = (end: number) => {
    if (start < 0) return;
    const points = values.slice(start, end + 1).filter((value): value is number => value !== null);
    if (points.length === 0) return;
    const x0 = start * slotWidth;
    path += `M${x0} ${baseline}L${x0} ${y(points[0] ?? 0)}H${x0 + slotWidth}`;
    for (let i = 1; i < points.length; i += 1) {
      const x = (start + i) * slotWidth;
      path += `V${y(points[i] ?? 0)}H${x + slotWidth}`;
    }
    path += `V${baseline}H${x0}Z`;
    start = -1;
  };
  values.forEach((value, index) => {
    if (value === null) { flush(index - 1); return; }
    if (start < 0) start = index;
  });
  flush(values.length - 1);
  return path;
}

function statusClass(status: EvaluatedJob['forecastStatus']): string {
  return status === 'room' ? 'room' : status === 'tight' ? 'tight' : status === 'conflict' || status === 'no-opening' ? 'warn' : 'unknown';
}

/**
 * "When can this run?" The timeline shows recent recorded hours, the current
 * hour and the next 24 forecast hours for one pool at a time, with the planned
 * jobs laid out beneath it. Every series figure is the broker's own reading;
 * job blocks are a preview and never reserve capacity.
 */
export function CapacityTimeline({ pools, observedAt, clock, jobs, selectedJobId, onSelectJob, summary, className, embedded = false, compact = false, minimal = false, showLane = true }: TimelineProps) {
  const gradientId = useId().replace(/:/g, '');
  const hatchId = useId().replace(/:/g, '');
  const unknownId = useId().replace(/:/g, '');
  const candidatePools = useMemo(() => orderPools(pools).filter(pool =>
    poolKind(pool.resourceKind || pool.pool) === 'ram' || poolKind(pool.resourceKind || pool.pool) === 'cpu' || poolKind(pool.resourceKind || pool.pool) === 'vram',
  ), [pools]);
  const [selectedPool, setSelectedPool] = useState<string | null>(null);
  const pool = candidatePools.find(item => item.pool === selectedPool)
    ?? candidatePools.find(item => poolKind(item.resourceKind || item.pool) === 'ram')
    ?? candidatePools[0];

  const observed = parseInstant(observedAt ?? '') ?? new Date();
  const currentHour = Math.floor(observed.getTime() / HOUR_MS) * HOUR_MS;
  const startHour = currentHour - TIMELINE_PAST_HOURS * HOUR_MS;
  const currentIndex = TIMELINE_PAST_HOURS;
  const slots = useMemo<Slot[]>(() => {
    if (!pool) return [];
    const recorded = new Map(pool.recentHours
      .filter(hour => hour.samples > 0n)
      .map(hour => [Date.parse(hour.hour), hour]));
    const ahead = new Map(pool.ahead.map(hour => [Date.parse(hour.hour), hour]));
    return Array.from({ length: TIMELINE_TOTAL_SLOTS }, (_, index) => {
      const time = startHour + index * HOUR_MS;
      const reading = recorded.get(time);
      const forecast = ahead.get(time);
      return {
        time,
        index,
        ...(reading ? { recorded: reading } : {}),
        ...(forecast ? { forecast } : {}),
      };
    });
  }, [pool, startHour]);

  const [inspected, setInspected] = useState<number | null>(null);
  const cursorIndex = inspected ?? currentIndex;
  const cursor = slots[cursorIndex];
  const selectedItem = jobs?.find(item => item.job.id === selectedJobId) ?? jobs?.[0];

  if (!pool || slots.length === 0 || !cursor) {
    return <section className={`plan-timeline${className ? ` ${className}` : ''}`}>
      <h2 className="plan-timeline__title">Capacity timeline</h2>
      <p className="plan-timeline__empty">No usage record is available yet. The timeline fills in as the broker records hours.</p>
    </section>;
  }

  const total = amplitude(pool.total);
  const scheduledBySlot = slots.map(slot => {
    const base = slot.recorded ? 0 : slot.forecast?.known ? amplitude(slot.forecast.firm) : 0;
    const layers: { item: EvaluatedJob; index: number; amount: number; selected: boolean }[] = [];
    for (const [index, item] of (jobs ?? []).entries()) {
      const amount = itemRequestForPool(item, pool);
      if (amount <= 0) continue;
      if (!item.occurrences.some(occurrence => slot.time >= occurrence.start && slot.time < occurrence.end)) continue;
      layers.push({ item, index, amount, selected: item.job.id === (selectedJobId ?? jobs?.[0]?.job.id) });
    }
    const added = layers.reduce((sum, layer) => sum + layer.amount, 0);
    return { base, layers, added };
  });

  const values = slots.flatMap((slot, index) => {
    const base = slot.recorded ? amplitude(slot.recorded.usedPeak) : 0;
    const scheduled = scheduledBySlot[index];
    return [
      base,
      slot.recorded ? amplitude(slot.recorded.firmPeak) : 0,
      slot.recorded ? amplitude(slot.recorded.heldPeak) : 0,
      slot.forecast?.known ? amplitude(slot.forecast.firm) : 0,
      scheduled ? scheduled.base + scheduled.added : 0,
    ];
  });
  const scale = Math.max(total, ...values, 1);

  const svgWidth = 1000;
  const baseline = 214;
  const top = 10;
  const y = (value: number) => baseline - ((baseline - top) * Math.min(1, Math.max(0, value / scale)));

  const recordedFirm = slots.map(slot => slot.recorded ? amplitude(slot.recorded.firmPeak) : null);
  const recordedUsed = slots.map(slot => slot.recorded ? amplitude(slot.recorded.usedPeak) : null);
  const recordedReserved = slots.map(slot => slot.recorded ? amplitude(slot.recorded.heldPeak) : null);
  const forecastFirm = slots.map(slot =>
    !slot.recorded && slot.forecast?.known && slot.time > currentHour ? amplitude(slot.forecast.firm) : null,
  );
  const currentFraction = Math.max(0, Math.min(1, (observed.getTime() - startHour) / (TIMELINE_TOTAL_SLOTS * HOUR_MS)));
  const currentX = currentFraction * svgWidth;

  const phaseFor = (slot: Slot) => slot.time < currentHour ? 'History' : slot.time === currentHour ? 'Now' : 'Plan';
  const cursorPhase = phaseFor(cursor);
  const cursorReading = cursor.recorded
    ? {
      reserved: formatPoolAmount(pool.pool, cursor.recorded.heldPeak),
      accounted: formatPoolAmount(pool.pool, cursor.recorded.usedPeak),
      firm: formatPoolAmount(pool.pool, cursor.recorded.firmPeak),
      total: formatPoolAmount(pool.pool, cursor.recorded.total),
    }
    : null;
  const cursorForecast = cursor.forecast?.known ? {
    firm: formatPoolAmount(pool.pool, cursor.forecast.firm),
    room: formatPoolAmount(pool.pool, cursor.forecast.room),
    total: formatPoolAmount(pool.pool, pool.total),
  } : null;
  const cursorScheduled = scheduledBySlot[cursorIndex]?.added ?? 0;
  const cursorScheduledText = cursorScheduled > 0 ? formatPoolAmount(pool.pool, cursorScheduled) : null;
  const timeLabel = formatClock(new Date(cursor.time), clock);
  const phaseLabel = cursorPhase === 'Plan'
    ? (cursorForecast ? 'Plan · forecast' : 'Plan · forecast unknown')
    : cursorPhase === 'Now' ? (cursorReading ? 'Now' : cursorForecast ? 'Now · forecast' : 'Now') : 'History';
  const stats: [string, string][] = cursorReading
    ? [
      ['Reserved', cursorReading.reserved],
      ['Accounted for', cursorReading.accounted],
      ['Cannot yield', cursorReading.firm],
      ['Total', cursorReading.total],
    ]
    : cursorForecast
      ? [
        ['Forecast cannot yield', cursorForecast.firm],
        ['Forecast room', cursorForecast.room],
        ['Total', cursorForecast.total],
      ]
      : [
        ['Total', formatPoolAmount(pool.pool, pool.total)],
      ];
  if (cursorScheduledText) stats.push(['Scheduled', cursorScheduledText]);
  const missingMessage = cursorReading
    ? ''
    : cursorForecast
      ? 'Forecast from this hour of the week. Recheck with the broker before starting.'
      : cursorPhase === 'Plan'
        ? 'Forecast unknown: no history for this hour of the week. Gaps are not zero.'
        : 'No sample recorded for this hour.';
  const valueText = `${timeLabel} · ${phaseLabel}. ${stats.map(([label, value]) => `${label}: ${value}`).join('. ')}${missingMessage ? `. ${missingMessage}` : ''}`;

  const unknownForecastCount = slots.filter(slot => slot.time > currentHour && !slot.forecast?.known).length;
  const slotWidth = svgWidth / slots.length;
  const timelineStart = startHour;
  const timelineSpan = TIMELINE_TOTAL_SLOTS * HOUR_MS;
  const laneItems = jobs === undefined ? [] : jobs.flatMap((item, index) =>
    item.occurrences.map(occurrence => ({ item, index, occurrence })),
  ).sort((a, b) => a.occurrence.start - b.occurrence.start);
  const rowEnds: number[] = [];
  const laneRows = laneItems.map(entry => {
    let row = rowEnds.findIndex(end => entry.occurrence.start >= end);
    if (row < 0) {
      row = rowEnds.length;
      rowEnds.push(entry.occurrence.end);
    } else {
      rowEnds[row] = entry.occurrence.end;
    }
    return { ...entry, row };
  });
  const laneCount = Math.max(1, rowEnds.length);

  const timelineClasses = ['plan-timeline', embedded ? 'plan-timeline--embedded' : '', compact ? 'plan-timeline--compact' : '', className ?? ''].filter(Boolean).join(' ');
  return <section className={timelineClasses} aria-label="Capacity timeline" data-testid="capacity-timeline">
    {summary && <div className="plan-timeline__summary">
      <div className="plan-timeline__summary-copy">
        <span className="plan-timeline__eyebrow">Live Timeline · preview only</span>
        <strong className="plan-timeline__headline">{summary.headline}</strong>
        <p className="plan-timeline__detail">{summary.detail}</p>
      </div>
      {summary.chips && summary.chips.length > 0 && <div className="plan-timeline__chips">
        {summary.chips.map(chip => <span key={chip.label} className="plan-timeline__chip" data-tone={chip.tone ?? 'muted'}>{chip.label}</span>)}
      </div>}
    </div>}
    <div className="plan-timeline__head">
      <div>
        <h2 className="plan-timeline__title">{poolTitle(pool)}</h2>
        {!compact && !minimal && <p className="plan-timeline__context">
          <Clock3 size={15} aria-hidden="true" />
          {formatWhen(observedAt ?? observed.toISOString(), clock)} snapshot · Recent hours and the next {TIMELINE_AHEAD_HOURS} forecast hours · Drag to inspect
        </p>}
      </div>
      <div className="plan-timeline__tabs" role="group" aria-label="Resource to plot">
        {candidatePools.map(item => {
          const label = poolKind(item.resourceKind || item.pool) === 'cpu' ? 'CPU' : poolKind(item.resourceKind || item.pool) === 'ram' ? 'Memory' : 'GPU memory';
          return <button key={item.pool} type="button" aria-pressed={item.pool === pool.pool}
            onClick={() => { setSelectedPool(item.pool); setInspected(null); }}>{label}</button>;
        })}
      </div>
    </div>
    {!compact && <div className="plan-timeline__legend" aria-hidden="true">
      <span style={{ '--ink': 'var(--color-gpu)' } as CSSProperties}><i />Reserved</span>
      <span style={{ '--ink': 'var(--color-primary)' } as CSSProperties}><i />Cannot yield</span>
      <span style={{ '--ink': 'var(--color-warning)' } as CSSProperties}><i />Accounted for</span>
      {jobs && jobs.length > 0 && <span style={{ '--ink': 'var(--focus-blue)' } as CSSProperties}><i data-hatch="true" />Scheduled load</span>}
      <span className="plan-timeline__legend-gap"><i data-gap="true" />Unknown forecast</span>
    </div>}

    <div className="plan-timeline__plot">
      <div className="plan-timeline__ylabels" aria-hidden="true">
        {[...GRID_FRACTIONS].reverse().map(fraction => (
          <span key={fraction}>{formatPoolAmount(pool.pool, scale * fraction)}</span>
        ))}
      </div>
      <div className="plan-timeline__canvas">
        <svg viewBox={`0 0 ${svgWidth} 220`} preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="var(--color-primary)" stopOpacity=".38" />
              <stop offset="1" stopColor="var(--color-primary)" stopOpacity=".03" />
            </linearGradient>
            <pattern id={hatchId} width="10" height="10" patternUnits="userSpaceOnUse" patternTransform="rotate(35)">
              <rect width="10" height="10" fill="var(--color-info)" fillOpacity=".12" />
              <line x1="0" y1="0" x2="0" y2="10" stroke="var(--focus-blue)" strokeWidth="2.4" />
            </pattern>
            <pattern id={unknownId} width="8" height="8" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="8" stroke="var(--color-text-muted)" strokeOpacity=".22" strokeWidth="1.4" />
            </pattern>
          </defs>
          {GRID_FRACTIONS.map(fraction => (
            <path key={fraction} d={`M0 ${y(scale * fraction)}H${svgWidth}`} stroke="var(--chart-grid)" strokeDasharray="4 6" vectorEffect="non-scaling-stroke" />
          ))}
          {total > 0 && total < scale && (
            <path d={`M0 ${y(total)}H${svgWidth}`} stroke="var(--color-text-muted)" strokeDasharray="7 5" vectorEffect="non-scaling-stroke" />
          )}
          {slots.map(slot => {
            const known = Boolean(slot.recorded) || Boolean(slot.forecast?.known);
            return known ? null : <rect key={`gap-${slot.time}`} x={slot.index * slotWidth + 1} y={top} width={slotWidth - 2} height={baseline - top}
              fill={`url(#${unknownId})`} stroke="var(--chart-grid)" strokeDasharray="3 5" vectorEffect="non-scaling-stroke" />;
          })}
          <path d={areaPath(recordedFirm, y, baseline, svgWidth)} fill={`url(#${gradientId})`} />
          <path d={stepPath(recordedFirm, y, svgWidth)} fill="none" stroke="var(--color-primary)" strokeWidth="2.4" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(forecastFirm, y, svgWidth)} fill="none" stroke="var(--color-primary)" strokeWidth="2.4" strokeDasharray="6 5" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(recordedUsed, y, svgWidth)} fill="none" stroke="var(--color-warning)" strokeWidth="2.1" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(recordedReserved, y, svgWidth)} fill="none" stroke="var(--color-gpu)" strokeWidth="2.4" vectorEffect="non-scaling-stroke" />
          {slots.map((slot, index) => {
            const scheduled = scheduledBySlot[index];
            if (!scheduled || scheduled.layers.length === 0) return null;
            const known = Boolean(slot.recorded) || Boolean(slot.forecast?.known);
            let cumulative = scheduled.base;
            return <g key={`scheduled-${slot.time}`} opacity={known ? 1 : 0.62}>
              {scheduled.layers.map(layer => {
                const from = cumulative;
                cumulative += layer.amount;
                const topY = y(cumulative);
                const baseY = y(Math.min(from, scale));
                return <rect key={`${slot.time}-${layer.item.job.id}`} x={slot.index * slotWidth + 2} y={Math.min(topY, baseY)}
                  width={slotWidth - 4} height={Math.max(3, Math.abs(baseY - topY))}
                  fill={`url(#${hatchId})`} stroke={layer.selected ? 'var(--color-primary)' : 'var(--focus-blue)'}
                  strokeWidth={layer.selected ? 1.8 : 1.1} vectorEffect="non-scaling-stroke" />;
              })}
            </g>;
          })}
          <path d={`M${currentX} ${top}V${baseline}`} stroke="var(--color-primary)" strokeWidth="1.6" strokeOpacity=".9" vectorEffect="non-scaling-stroke" />
          <circle cx={currentX} cy={baseline} r="4.5" fill="var(--color-primary)" />
          <path d={`M${(cursor.index + 0.5) * slotWidth} ${top}V${baseline}`} stroke="var(--color-text-heading)" strokeWidth="1.4" strokeOpacity={cursor.index === currentIndex ? 0 : 0.8} strokeDasharray="4 4" vectorEffect="non-scaling-stroke" />
          <circle cx={(cursor.index + 0.5) * slotWidth} cy={baseline} r="4.5" fill="var(--color-text-heading)" fillOpacity={cursor.index === currentIndex ? 0 : 1} />
        </svg>
        <span className="plan-timeline__now" style={{ left: `${currentFraction * 100}%` }}>Now · {formatClock(observed, clock)}</span>
        <input type="range" aria-label="Inspect capacity timeline" min={0} max={slots.length - 1}
          value={cursorIndex} aria-valuetext={valueText} onChange={event => { setInspected(Number(event.target.value)); }} />
      </div>
    </div>
    <div className="plan-timeline__xaxis" aria-hidden="true">
      {slots.map(slot => LABEL_FRACTIONS.includes(slot.index)
        ? <span key={slot.time} style={{ left: `${((slot.index + 0.5) / slots.length) * 100}%` }}>{formatClock(new Date(slot.time), clock)}</span>
        : null)}
    </div>

    {showLane && jobs !== undefined && <div className="plan-timeline__lane">
      <span className="plan-timeline__lane-label"><Layers size={13} aria-hidden="true" />Jobs</span>
      <div className="plan-timeline__lane-track" role="group" aria-label="Planned jobs on the timeline"
        style={{ blockSize: `${String(0.5 + laneCount * 2.45)}rem` }}>
        {laneItems.length === 0 && <span className="plan-timeline__lane-empty">Plan a job and it will appear here.</span>}
        {laneRows.map(({ item, index, occurrence, row }) => {
          const left = ((occurrence.start - timelineStart) / timelineSpan) * 100;
          const width = ((occurrence.end - occurrence.start) / timelineSpan) * 100;
          if (width <= 0 || left >= 100 || left + width <= 0) return null;
          const clampedLeft = Math.max(0, left);
          const clampedRight = Math.min(100, left + width);
          const selected = selectedItem?.job.id === item.job.id;
          const name = jobDisplayName(item.job);
          const timeRange = `${formatClock(occurrence.start, clock)}–${formatClock(occurrence.end, clock)}`;
          const label = `${name}, ${timeRange}, ${item.forecastStatus === 'room' ? 'room forecast' : item.forecastStatus === 'conflict' ? 'overlaps another job' : item.forecastStatus === 'no-opening' ? 'no forecast opening' : item.forecastStatus === 'unknown' ? 'forecast unknown' : item.forecastStatus}`;
          return <button key={`${item.job.id}-${String(occurrence.start)}`} type="button"
            className="plan-timeline__job"
            data-job-color={index % 4}
            data-status={statusClass(item.forecastStatus)}
            data-selected={selected}
            style={{ left: `${clampedLeft}%`, width: `${Math.max(0.8, clampedRight - clampedLeft)}%`, top: `${String(0.25 + row * 2.45)}rem`, height: '2.1rem' }}
            aria-label={label}
            aria-pressed={selected}
            title={`${name} · ${timeRange}`}
            onClick={onSelectJob ? () => { onSelectJob(item.job.id); } : undefined}>
            <span>{name}</span>
            <small>{formatClock(occurrence.start, clock)}</small>
          </button>;
        })}
        <span className="plan-timeline__lane-now" style={{ left: `${currentFraction * 100}%` }} aria-hidden="true" />
      </div>
    </div>}

    {!compact && <div className="plan-timeline__readout" aria-live="off">
      <strong>{timeLabel} · {phaseLabel}</strong>
      <dl className="plan-timeline__stats">
        {stats.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
      </dl>
      {missingMessage && <p className="plan-timeline__gap-note">{missingMessage}</p>}
    </div>}
    {!compact && !minimal && <p className="plan-timeline__footnote">
      {unknownForecastCount > 0
        ? `${String(unknownForecastCount)} of ${String(TIMELINE_AHEAD_HOURS)} forecast hours are unknown. Unknown hours stay as gaps; the forecast never reserves capacity.`
        : 'Forecast hours come from the weekly usage pattern. A forecast never reserves capacity.'}
      {' '}Planned jobs are a preview; the queue rechecks capacity before starting.
    </p>}
  </section>;

}

export type { TimelineProps };
