import { useId, useMemo, useState, type CSSProperties } from 'react';
import { Clock3 } from 'lucide-react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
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
import './CapacityTimeline.css';

const hourMs = 3_600_000;
const HISTORY_SLOTS = 12;
const FORECAST_SLOTS = 12;
const GRID_FRACTIONS = [0, 0.25, 0.5, 0.75, 1];

export interface PlanDemand {
  cpuMillis: number;
  memoryMib: number;
  durationMinutes?: number;
  gpuIndex?: number;
  gpuMemoryMib?: number;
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
  demand?: PlanDemand;
  selectedWindow?: { start: string; end: string };
  className?: string;
}

function poolTitle(pool: PoolUsage): string {
  if (pool.resourceKind === 'cpu' || pool.pool === 'cpu') return 'CPU · cores';
  const short = pool.pool === 'ram' ? 'Memory' : poolShortLabel(pool.pool, pool.gpuIndex);
  return `${short} · GiB`;
}

function requestForPool(pool: PoolUsage, demand?: PlanDemand): number {
  if (!demand) return 0;
  switch (poolKind(pool.pool)) {
    case 'ram':
      return Math.max(0, demand.memoryMib) * 1024 * 1024;
    case 'cpu':
      return Math.max(0, demand.cpuMillis);
    case 'vram':
      if (!(demand.gpuMemoryMib && demand.gpuMemoryMib > 0)) return 0;
      if (demand.gpuIndex !== undefined && demand.gpuIndex !== pool.gpuIndex) return 0;
      return Math.max(0, demand.gpuMemoryMib) * 1024 * 1024;
    default:
      return 0;
  }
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
    const points = values.slice(start, end + 1) as number[];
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

/**
 * "When could a job start?" The timeline shows the last 12 recorded hours,
 * the current hour and the next 12 forecast hours for one pool at a time.
 * Every figure is the broker's own reading. Forecast gaps stay visible.
 */
export function CapacityTimeline({ pools, observedAt, clock, demand, selectedWindow, className }: TimelineProps) {
  const gradientId = useId().replace(/:/g, '');
  const hatchId = useId().replace(/:/g, '');
  const unknownId = useId().replace(/:/g, '');
  const candidatePools = useMemo(() => orderPools(pools).filter(pool =>
    poolKind(pool.pool) === 'ram' || poolKind(pool.pool) === 'cpu' || poolKind(pool.pool) === 'vram',
  ), [pools]);
  const [selectedPool, setSelectedPool] = useState<string | null>(null);
  const pool = candidatePools.find(item => item.pool === selectedPool)
    ?? candidatePools.find(item => poolKind(item.pool) === 'ram')
    ?? candidatePools[0];

  const observed = parseInstant(observedAt ?? '') ?? new Date();
  const currentHour = Math.floor(observed.getTime() / hourMs) * hourMs;
  const startHour = currentHour - (HISTORY_SLOTS - 1) * hourMs;
  const slots = useMemo<Slot[]>(() => {
    if (!pool) return [];
    const recorded = new Map(pool.recentHours
      .filter(hour => hour.samples > 0n)
      .map(hour => [Date.parse(hour.hour), hour]));
    const ahead = new Map(pool.ahead.map(hour => [Date.parse(hour.hour), hour]));
    return Array.from({ length: HISTORY_SLOTS + FORECAST_SLOTS }, (_, index) => {
      const time = startHour + index * hourMs;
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

  const currentIndex = HISTORY_SLOTS - 1;
  const [inspected, setInspected] = useState<number | null>(null);
  const cursorIndex = inspected ?? currentIndex;
  const cursor = slots[cursorIndex];

  if (!pool || slots.length === 0 || !cursor) {
    return <SurfaceCard className={`plan-timeline${className ? ` ${className}` : ''}`}>
      <h2 className="plan-timeline__title">Capacity timeline</h2>
      <p className="plan-timeline__empty">No usage record is available yet. The timeline fills in as the broker records hours.</p>
    </SurfaceCard>;
  }

  const total = amplitude(pool.total);
  const request = requestForPool(pool, demand);
  const proposedStart = selectedWindow
    ? Date.parse(selectedWindow.start)
    : demand?.durationMinutes
      ? currentHour + hourMs
      : currentHour;
  const proposedCount = selectedWindow
    ? Math.max(1, Math.ceil((Date.parse(selectedWindow.end) - Date.parse(selectedWindow.start)) / hourMs))
    : Math.max(1, Math.ceil((demand?.durationMinutes ?? 0) / 60) || 1);
  const proposedFrom = Math.max(0, Math.min(slots.length - 1, Math.floor((proposedStart - startHour) / hourMs)));
  const proposedTo = Math.min(slots.length, proposedFrom + proposedCount);

  const proposedFor = (slot: Slot): number => {
    if (!request || slot.index < proposedFrom || slot.index >= proposedTo) return 0;
    const base = slot.recorded ? 0 : slot.forecast?.known ? amplitude(slot.forecast.firm) : 0;
    return base + request;
  };

  const values = slots.flatMap(slot => {
    const list = [
      slot.recorded ? amplitude(slot.recorded.usedPeak) : 0,
      slot.recorded ? amplitude(slot.recorded.firmPeak) : 0,
      slot.recorded ? amplitude(slot.recorded.heldPeak) : 0,
      slot.forecast?.known ? amplitude(slot.forecast.firm) : 0,
      proposedFor(slot),
    ];
    return list;
  });
  const scale = Math.max(total, ...values, 1);

  const svgWidth = 1000;
  const baseline = 210;
  const top = 10;
  const y = (value: number) => baseline - ((baseline - top) * Math.min(1, Math.max(0, value / scale)));

  const recordedFirm = slots.map(slot => slot.recorded ? amplitude(slot.recorded.firmPeak) : null);
  const recordedUsed = slots.map(slot => slot.recorded ? amplitude(slot.recorded.usedPeak) : null);
  const recordedReserved = slots.map(slot => slot.recorded ? amplitude(slot.recorded.heldPeak) : null);
  const forecastFirm = slots.map(slot =>
    !slot.recorded && slot.forecast?.known && slot.time > currentHour ? amplitude(slot.forecast.firm) : null,
  );
  const currentFraction = Math.max(0, Math.min(1, (observed.getTime() - startHour) / (slots.length * hourMs)));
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
  const cursorProposed = proposedFor(cursor) > 0
    ? formatPoolAmount(pool.pool, request)
    : null;
  const timeLabel = formatClock(new Date(cursor.time), clock);
  const phaseLabel = cursorPhase === 'Plan'
    ? (cursorForecast ? 'Plan · forecast' : 'Plan · forecast unknown')
    : cursorPhase === 'Now' ? (cursorReading ? 'Now' : cursorForecast ? 'Now · forecast' : 'Now') : 'History';
  const stats = cursorReading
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
        ...(cursorProposed ? [['Proposed job', cursorProposed] as [string, string]] : []),
      ]
      : [
        ['Total', formatPoolAmount(pool.pool, pool.total)],
      ];
  const missingMessage = cursorReading
    ? ''
    : cursorForecast
      ? 'Forecast from this hour of the week. Recheck with the broker before starting.'
      : cursorPhase === 'Plan'
        ? 'Forecast unknown: no history for this hour of the week. Gaps are not zero.'
        : 'No sample recorded for this hour.';
  const valueText = `${timeLabel} · ${phaseLabel}. ${stats.map(([label, value]) => `${label}: ${value}`).join('. ')}${missingMessage ? `. ${missingMessage}` : ''}`;

  const unknownForecastCount = slots.filter(slot => slot.time > currentHour && !slot.forecast?.known).length;
  const labelIndices = [0, 4, 8, 12, 16, 20, 23];
  const slotWidth = svgWidth / slots.length;

  return <SurfaceCard className={`plan-timeline${className ? ` ${className}` : ''}`}>
    <div className="plan-timeline__head">
      <h2 className="plan-timeline__title">{poolTitle(pool)}</h2>
      <div className="plan-timeline__tabs" role="group" aria-label="Resource to plot">
        {candidatePools.map(item => {
          const label = poolKind(item.pool) === 'cpu' ? 'CPU' : poolKind(item.pool) === 'ram' ? 'Memory' : 'GPU memory';
          return <button key={item.pool} type="button" aria-pressed={item.pool === pool.pool}
            onClick={() => { setSelectedPool(item.pool); setInspected(null); }}>{label}</button>;
        })}
      </div>
    </div>
    <p className="plan-timeline__context">
      <Clock3 size={15} aria-hidden="true" />
      {formatWhen(observedAt ?? observed.toISOString(), clock)} snapshot · Recorded hours and the next {FORECAST_SLOTS} forecast hours · Drag to inspect
    </p>
    <div className="plan-timeline__legend" aria-hidden="true">
      <span style={{ '--ink': 'var(--color-gpu)' } as CSSProperties}><i />Reserved</span>
      <span style={{ '--ink': 'var(--color-primary)' } as CSSProperties}><i />Cannot yield</span>
      <span style={{ '--ink': 'var(--color-warning)' } as CSSProperties}><i />Accounted for</span>
      <span style={{ '--ink': 'var(--focus-blue)' } as CSSProperties}><i data-hatch="true" />Proposed job</span>
      <span className="plan-timeline__legend-gap"><i data-gap="true" />Unknown forecast</span>
    </div>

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
            const known = slot.recorded || slot.forecast?.known;
            return known ? null : <rect key={`gap-${slot.time}`} x={slot.index * slotWidth + 1} y={top} width={slotWidth - 2} height={baseline - top}
              fill={`url(#${unknownId})`} stroke="var(--chart-grid)" strokeDasharray="3 5" vectorEffect="non-scaling-stroke" />;
          })}
          <path d={areaPath(recordedFirm, y, baseline, svgWidth)} fill={`url(#${gradientId})`} />
          <path d={stepPath(recordedFirm, y, svgWidth)} fill="none" stroke="var(--color-primary)" strokeWidth="2.4" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(forecastFirm, y, svgWidth)} fill="none" stroke="var(--color-primary)" strokeWidth="2.4" strokeDasharray="6 5" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(recordedUsed, y, svgWidth)} fill="none" stroke="var(--color-warning)" strokeWidth="2.1" vectorEffect="non-scaling-stroke" />
          <path d={stepPath(recordedReserved, y, svgWidth)} fill="none" stroke="var(--color-gpu)" strokeWidth="2.4" vectorEffect="non-scaling-stroke" />
          {request > 0 && slots.slice(proposedFrom, proposedTo).map(slot => {
            const base = slot.recorded ? 0 : slot.forecast?.known ? amplitude(slot.forecast.firm) : 0;
            const value = base + request;
            const topY = y(value);
            const baseY = y(Math.min(base, scale));
            return <rect key={`proposed-${slot.time}`} x={(slot.index) * slotWidth + 2} y={Math.min(topY, baseY)}
              width={slotWidth - 4} height={Math.max(3, Math.abs(baseY - topY))}
              fill={`url(#${hatchId})`} stroke="var(--focus-blue)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />;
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
      {slots.map(slot => labelIndices.includes(slot.index)
        ? <span key={slot.time} style={{ left: `${((slot.index + 0.5) / slots.length) * 100}%` }}>{formatClock(new Date(slot.time), clock)}</span>
        : null)}
    </div>

    <div className="plan-timeline__readout" aria-live="off">
      <strong>{timeLabel} · {phaseLabel}</strong>
      <dl className="plan-timeline__stats">
        {stats.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
      </dl>
      {missingMessage && <p className="plan-timeline__gap-note">{missingMessage}</p>}
    </div>
    <p className="plan-timeline__footnote">
      {unknownForecastCount > 0
        ? `${String(unknownForecastCount)} of ${String(FORECAST_SLOTS)} forecast hours are unknown. Unknown hours stay as gaps; the forecast never reserves capacity.`
        : 'Forecast hours come from the weekly usage pattern. A forecast never reserves capacity.'}
      {request > 0 && ` Proposed job overlay uses the planner’s current memory, GPU and CPU request.`}
    </p>
  </SurfaceCard>;
}
