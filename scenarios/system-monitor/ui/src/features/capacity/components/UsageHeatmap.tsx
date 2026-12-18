import { useId, useState, type KeyboardEvent, type MouseEvent } from 'react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { ButtonGroup } from '@vrooli/react-component-library/ButtonGroup/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { ActionButton } from '../../../shared/components/ActionButton';
import {
  formatClock,
  formatPoolAmount,
  formatWhen,
  heatLevel,
  hostTime,
  inQuietWindow,
  lowestForecastRoom,
  parseInstant,
  parseQuietHours,
  percentOf,
  poolKind,
  poolSublabel,
  poolWeekWindows,
  toNumber,
  type HostClock,
  type QuietWindow,
} from '../capacityFormat';
import type { PoolUsage } from '../types';
import './capacityMeaning.css';
import './UsageHeatmap.css';

interface UsageHeatmapProps {
  /** Pools in reading order (GPUs, memory, CPU). */
  pools: PoolUsage[];
  /** The configured quiet hours, "HH:MM-HH:MM". */
  quietHours: string;
  /** When the usage record was read (RFC3339); marks the current hour. */
  observedAt: string;
  /** The machine's clock at that reading: the grid's hours are its local hours. */
  clock: HostClock;
}

/** Monday first, as people read a week; the engine indexes Sunday as 0. */
const DAYS = [
  { weekday: 1, short: 'Mon', long: 'Monday' },
  { weekday: 2, short: 'Tue', long: 'Tuesday' },
  { weekday: 3, short: 'Wed', long: 'Wednesday' },
  { weekday: 4, short: 'Thu', long: 'Thursday' },
  { weekday: 5, short: 'Fri', long: 'Friday' },
  { weekday: 6, short: 'Sat', long: 'Saturday' },
  { weekday: 0, short: 'Sun', long: 'Sunday' },
] as const;
const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const pad = (hour: number) => String(hour).padStart(2, '0');

const cellPct = (pool: PoolUsage, weekday: number, hour: number): number =>
  pool.week.find(day => day.weekday === weekday)?.firmPct[hour] ?? -1;

type Selection = { kind: 'week'; weekday: number; hour: number } | { kind: 'ahead'; index: number } | null;

/**
 * "When is it busy?" For one pool at a time: the highest firm use seen in each
 * hour of the week on the machine's clock (not the reader's), and the next 24
 * hours' forecast room beside it. An honest empty state names the quiet hours
 * deferred work waits for until there is history. Tapping an hour reads it out.
 */
export const UsageHeatmap = ({ pools, quietHours, observedAt, clock }: UsageHeatmapProps) => {
  const id = useId().replace(/:/g, '');
  const [selectedPool, setSelectedPool] = useState<string | null>(null);
  const [selection, setSelection] = useState<Selection>(null);
  const [expanded, setExpanded] = useState(false);
  const pool = pools.find(candidate => candidate.pool === selectedPool) ?? pools[0];

  if (!pool) {
    return (
      <SurfaceCard className="usage-heatmap usage-heatmap--empty cap-meaning">
        <p className="usage-heatmap__empty">
          No usage recorded yet. The runtime supervisor records one reading of each pool every pass; this view fills in as hours pass.
        </p>
      </SurfaceCard>
    );
  }

  const label = poolSublabel(pool);
  const kind = poolKind(pool.resourceKind || pool.pool);
  const quiet = parseQuietHours(quietHours);
  const { weekday: nowDay, hour: nowHour } = hostTime(parseInstant(observedAt) ?? new Date(), clock);
  const total = toNumber(pool.total);
  const knownCells = pool.week.reduce((count, day) => count + day.firmPct.filter(pct => pct >= 0).length, 0);
  const knownAhead = pool.ahead.filter(hour => hour.known);
  const activeWeekday = selection?.kind === 'week' ? selection.weekday : nowDay;
  const activeHour = selection?.kind === 'week' ? selection.hour : nowHour;
  const activeWeekdayIndex = DAYS.findIndex(day => day.weekday === activeWeekday);
  const activeAheadIndex = selection?.kind === 'ahead' ? selection.index : 0;
  const weekCellId = (weekday: number, hour: number) => `${id}-week-${String(weekday)}-${String(hour)}`;
  const aheadCellId = (index: number) => `${id}-ahead-${String(index)}`;
  const windows = poolWeekWindows(pool);
  const forecastValues = pool.ahead.map(hour => hour.known && total > 0 ? percentOf(toNumber(hour.room), total) : null);
  const lowestRoom = lowestForecastRoom(pool);
  const nowSummary = pool.now
    ? `${String(Math.round(percentOf(toNumber(pool.now.used), total)))}% accounted now · ${formatPoolAmount(pool.pool, pool.now.free)} free`
    : 'Current reading unavailable';

  const choosePool = (name: string) => {
    setSelectedPool(name);
    setSelection(null);
  };

  const onGridClick = (event: MouseEvent<HTMLElement>) => {
    const cell = event.target instanceof Element ? event.target.closest<HTMLElement>('td[data-hour]') : null;
    if (!cell) return;
    const weekday = Number(cell.dataset.weekday);
    const hour = Number(cell.dataset.hour);
    if (Number.isInteger(weekday) && Number.isInteger(hour)) setSelection({ kind: 'week', weekday, hour });
  };
  const onAheadClick = (event: MouseEvent<HTMLElement>) => {
    const cell = event.target instanceof Element ? event.target.closest<HTMLElement>('li[data-index]') : null;
    const index = Number(cell?.dataset.index);
    if (cell && Number.isInteger(index)) setSelection({ kind: 'ahead', index });
  };
  const onGridKeyDown = (event: KeyboardEvent<HTMLTableElement>) => {
    let weekdayIndex = activeWeekdayIndex;
    let hour = activeHour;
    if (event.key === 'ArrowLeft') hour = Math.max(0, hour - 1);
    else if (event.key === 'ArrowRight') hour = Math.min(23, hour + 1);
    else if (event.key === 'ArrowUp') weekdayIndex = Math.max(0, weekdayIndex - 1);
    else if (event.key === 'ArrowDown') weekdayIndex = Math.min(DAYS.length - 1, weekdayIndex + 1);
    else return;
    event.preventDefault();
    const day = DAYS[weekdayIndex];
    if (day) setSelection({ kind: 'week', weekday: day.weekday, hour });
  };
  const onAheadKeyDown = (event: KeyboardEvent<HTMLOListElement>) => {
    let index = activeAheadIndex;
    if (event.key === 'ArrowLeft') index = Math.max(0, index - 1);
    else if (event.key === 'ArrowRight') index = Math.min(pool.ahead.length - 1, index + 1);
    else if (event.key === 'Home') index = 0;
    else if (event.key === 'End') index = pool.ahead.length - 1;
    else return;
    event.preventDefault();
    if (pool.ahead[index]) setSelection({ kind: 'ahead', index });
  };

  return (
    <div className={`usage-heatmap rhythm-focus rhythm-focus--${kind} cap-meaning`}>
      <SurfaceCard className="rhythm-card rhythm-card--week">
        <div className="rhythm-card__head">
          <div className="rhythm-card__title">
            <span className="rhythm-eyebrow">Week rhythm</span>
            <h3>{label} · when it is busy</h3>
            <p>Highest firm use in each local hour · {String(knownCells)} recorded {knownCells === 1 ? 'hour' : 'hours'}</p>
          </div>
          <ActionButton
            type="button"
            variant="secondary"
            aria-expanded={expanded}
            onClick={() => { setExpanded(value => !value); }}
          >
            {expanded ? 'Hide full week' : 'Expand full week'}
          </ActionButton>
        </div>

        {pools.length > 1 && (
          <ButtonGroup label="Pool to show" variant="segmented" collapse="never" className="usage-heatmap__pools">
            {pools.map(candidate => (
              <Button
                key={candidate.pool}
                type="button"
                size="sm"
                variant="ghost"
                aria-pressed={candidate.pool === pool.pool}
                onClick={() => { choosePool(candidate.pool); }}
              >
                {poolSublabel(candidate)}
              </Button>
            ))}
          </ButtonGroup>
        )}

        {knownCells === 0 && (
          <p className="usage-heatmap__empty" role="status">
            No history for {label} yet. Until the broker has recorded these hours, deferred work waits for the quiet hours
            {quiet ? <>, <strong>{quiet.label}</strong></> : quietHours ? <> ({quietHours})</> : ' set in capacity policy'}.
          </p>
        )}

        <div className={`usage-heatmap__week ${expanded ? 'usage-heatmap__week--expanded' : ''}`}>
          <table
            className="usage-heatmap__grid"
            role="grid"
            tabIndex={0}
            aria-label={`Hourly firm use of ${label}, Monday through Sunday`}
            aria-activedescendant={weekCellId(activeWeekday, activeHour)}
            onClick={onGridClick}
            onKeyDown={onGridKeyDown}
          >
            <caption className="cap-visually-hidden">
              Highest firm use of {label} in each local hour of the week, as a percent of the pool.
            </caption>
            <thead>
              <tr>
                <th scope="col"><span className="cap-visually-hidden">Day</span></th>
                {HOURS.map(hour => (
                  <th key={hour} scope="col" data-now={hour === nowHour || undefined}>
                    <span aria-hidden="true">{hour % 6 === 0 ? pad(hour) : ''}</span>
                    <span className="cap-visually-hidden">{pad(hour)}:00</span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {DAYS.map(day => (
                <tr key={day.weekday}>
                  <th scope="row" data-now={day.weekday === nowDay || undefined}>
                    <abbr title={day.long}>{day.short}</abbr>
                  </th>
                  {HOURS.map(hour => {
                    const pct = cellPct(pool, day.weekday, hour);
                    const isNow = day.weekday === nowDay && hour === nowHour;
                    const text = pct < 0 ? 'no history' : `${String(pct)}%`;
                    const isSelected = selection?.kind === 'week' && selection.weekday === day.weekday && selection.hour === hour;
                    return (
                      <td
                        key={hour}
                        id={weekCellId(day.weekday, hour)}
                        role="gridcell"
                        aria-selected={isSelected}
                        aria-label={`${day.long} ${pad(hour)}:00, ${text}${isNow ? ', now' : ''}`}
                        data-weekday={day.weekday}
                        data-hour={hour}
                        data-level={heatLevel(pct)}
                        data-now={isNow || undefined}
                        data-selected={isSelected || undefined}
                        title={`${day.short} ${pad(hour)}:00 · ${text}`}
                      >
                        <span className="cap-visually-hidden">{isNow ? `${text}, now` : text}</span>
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
            {quiet && (
              <tfoot>
                <tr className="usage-heatmap__quiet">
                  <th scope="row"><span aria-hidden="true">Quiet</span><span className="cap-visually-hidden">Quiet hours</span></th>
                  {HOURS.map(hour => (
                    <td key={hour} data-quiet={inQuietWindow(quiet, hour) || undefined}>
                      <span className="cap-visually-hidden">{inQuietWindow(quiet, hour) ? 'quiet' : ''}</span>
                    </td>
                  ))}
                </tr>
              </tfoot>
            )}
          </table>
        </div>

        <div className="rhythm-card__meta">
          <span>
            {quiet ? `Quiet hours ${quiet.label}` : quietHours ? `Quiet hours ${quietHours}` : 'Quiet hours not configured'}
            {' · '}hatched cells have no history
          </span>
          <span>{nowSummary}</span>
        </div>

        {windows && (
          <div className="rhythm-card__insights">
            <span className="rhythm-insight">Quietest window <strong>{windows.quiet.label}</strong> · {String(Math.round(windows.quiet.pct))}% firm</span>
            <span className="rhythm-insight">Busiest window <strong>{windows.busy.label}</strong> · {String(Math.round(windows.busy.pct))}% firm</span>
          </div>
        )}

        <p className="usage-heatmap__legend" aria-hidden="true">
          <span className="usage-heatmap__scale">
            <span>0%</span>
            {['0', '1', '2', '3', '4', '5'].map(level => <i key={level} data-level={level} />)}
            <span>100% firm</span>
          </span>
          <span><span className="cap-swatch" data-meaning="none" /> no history</span>
          {quiet && <span><i className="usage-heatmap__quiet-key" /> quiet hours {quiet.label}</span>}
          <span><i className="usage-heatmap__now-key" /> now</span>
        </p>
      </SurfaceCard>

      <SurfaceCard className="rhythm-card rhythm-card--forecast">
        <div className="rhythm-card__head">
          <div className="rhythm-card__title">
            <span className="rhythm-eyebrow">Next 24 hours</span>
            <h3>{label} forecast room</h3>
            <p>Room after expected firm use · {String(knownAhead.length)} of 24 hours known</p>
          </div>
        </div>

        <div
          className="usage-forecast__chart"
          role="img"
          aria-label={`${label} forecast room for the next 24 hours, ${String(knownAhead.length)} of 24 hours known`}
        >
          <svg className="usage-forecast__svg" viewBox="0 0 600 118" preserveAspectRatio="none" aria-hidden="true">
            <defs>
              <linearGradient id={`${id}-forecast-fill`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style={{ stopColor: 'var(--rhythm-accent)', stopOpacity: 0.34 }} />
                <stop offset="1" style={{ stopColor: 'var(--rhythm-accent)', stopOpacity: 0.02 }} />
              </linearGradient>
              <pattern id={`${id}-forecast-hatch`} width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
                <line x1="0" y1="0" x2="0" y2="6" className="usage-forecast__hatch-line" />
              </pattern>
            </defs>
            <line x1="0" y1="110" x2="600" y2="110" className="usage-forecast__baseline" />
            <line x1="0" y1="59" x2="600" y2="59" className="usage-forecast__gridline" />
            {forecastValues.map((value, index) => value === null ? (
              <rect
                key={`gap-${String(index)}`}
                x={(index / 24) * 600}
                y="4"
                width={600 / 24}
                height="108"
                fill={`url(#${id}-forecast-hatch)`}
              />
            ) : null)}
            {forecastSegments(forecastValues).map(segment => {
              const first = segment[0];
              const last = segment[segment.length - 1];
              if (!first || !last) return null;
              return (
                <g key={`${String(first.index)}-${String(last.index)}`}>
                  <path
                    className="usage-forecast__area"
                    d={`M${String(first.x)} 110 ${segment.map(point => `L${String(point.x)} ${String(point.y)}`).join(' ')} L${String(last.x)} 110 Z`}
                    fill={`url(#${id}-forecast-fill)`}
                  />
                  <path
                    className="usage-forecast__line"
                    d={`M${segment.map(point => `${String(point.x)} ${String(point.y)}`).join(' L')}`}
                  />
                </g>
              );
            })}
          </svg>
        </div>

        <div className="usage-heatmap__ahead">
          <div className="usage-heatmap__ahead-head">
            <span className="usage-heatmap__ahead-label">Room by hour</span>
            <span className="usage-heatmap__ahead-hint">Select an hour to read it</span>
          </div>
          <ol
            className="usage-heatmap__ahead-cells"
            role="listbox"
            tabIndex={0}
            aria-orientation="horizontal"
            aria-label={`Forecast firm use of ${label} for the next 24 hours`}
            aria-activedescendant={pool.ahead.length > 0 ? aheadCellId(activeAheadIndex) : undefined}
            onClick={onAheadClick}
            onKeyDown={onAheadKeyDown}
          >
            {pool.ahead.map((hour, index) => {
              const pct = hour.known ? Math.round(percentOf(toNumber(hour.firm), total)) : -1;
              const at = formatClock(hour.hour, clock);
              const isSelected = selection?.kind === 'ahead' && selection.index === index;
              return (
                <li
                  key={hour.hour || index}
                  id={aheadCellId(index)}
                  role="option"
                  aria-selected={isSelected}
                  aria-label={`${at}: ${hour.known ? `${String(pct)}% expected, room ${formatPoolAmount(pool.pool, hour.room)}` : 'no forecast'}`}
                  data-index={index}
                  data-level={heatLevel(pct)}
                  data-now={index === 0 || undefined}
                  data-selected={isSelected || undefined}
                  title={`${at} · ${hour.known ? `${String(pct)}% expected` : 'no forecast'}`}
                >
                  <span className="cap-visually-hidden">
                    {at}: {hour.known ? `${String(pct)}% expected, room ${formatPoolAmount(pool.pool, hour.room)}` : 'no forecast'}
                  </span>
                </li>
              );
            })}
          </ol>
          <ol className="usage-heatmap__ahead-axis" aria-hidden="true">
            {pool.ahead.map((hour, index) => (
              <li key={hour.hour || index}>{index === 0 ? 'Now' : index % 6 === 0 ? formatClock(hour.hour, clock) : ''}</li>
            ))}
          </ol>
        </div>

        <div className="rhythm-card__insights">
          <span className="rhythm-insight">
            Lowest forecast room <strong>{lowestRoom === null ? 'unknown' : formatPoolAmount(pool.pool, lowestRoom.room)}</strong>
          </span>
          <span className="rhythm-insight">Unknown hours <strong>{String(24 - knownAhead.length)}</strong></span>
        </div>
      </SurfaceCard>

      {selection && (
        <p className="usage-heatmap__readout rhythm-readout" aria-live="polite">
          {readout(pool, selection, label, quiet, quietHours, knownAhead.length, clock)}
        </p>
      )}
    </div>
  );
};

interface ForecastPoint {
  index: number;
  x: number;
  y: number;
}

function forecastSegments(values: Array<number | null>): ForecastPoint[][] {
  const segments: ForecastPoint[][] = [];
  let current: ForecastPoint[] = [];
  values.forEach((value, index) => {
    if (value === null) {
      if (current.length > 0) segments.push(current);
      current = [];
      return;
    }
    current.push({ index, x: (index / 23) * 600, y: 110 - (106 * value) / 100 });
  });
  if (current.length > 0) segments.push(current);
  return segments;
}

function busiestHour(pool: PoolUsage): { day: string; hour: number; pct: number } | null {
  let best: { day: string; hour: number; pct: number } | null = null;
  for (const day of DAYS) {
    for (const hour of HOURS) {
      const pct = cellPct(pool, day.weekday, hour);
      if (pct >= 0 && (!best || pct > best.pct)) best = { day: day.short, hour, pct };
    }
  }
  return best;
}

function readout(pool: PoolUsage, selection: Selection, label: string, quiet: QuietWindow | null, quietRaw: string, knownAhead: number, clock: HostClock): string {
  const quietText = quiet ? quiet.label : quietRaw || 'the configured quiet hours';
  if (selection?.kind === 'week') {
    const day = DAYS.find(candidate => candidate.weekday === selection.weekday);
    const pct = cellPct(pool, selection.weekday, selection.hour);
    const when = `${day?.long ?? ''} ${pad(selection.hour)}:00`;
    const inQuiet = quiet && inQuietWindow(quiet, selection.hour) ? ' It is inside the quiet hours.' : '';
    return pct < 0
      ? `${when}: no history for this hour yet.${inQuiet}`
      : `${when}: firm use reached ${String(pct)}% of ${label} at most.${inQuiet}`;
  }
  if (selection?.kind === 'ahead') {
    const hour = pool.ahead[selection.index];
    if (!hour) return '';
    const when = selection.index === 0 ? `This hour (${formatClock(hour.hour, clock)})` : formatWhen(hour.hour, clock);
    return hour.known
      ? `${when}: expected firm use ${formatPoolAmount(pool.pool, hour.firm)}, leaving ${formatPoolAmount(pool.pool, hour.room)} for deferred work.`
      : `${when}: no history for this hour, so deferred work follows the quiet hours (${quietText}).`;
  }
  const busiest = busiestHour(pool);
  if (!busiest) return `Tap an hour to read it. Deferred work follows the quiet hours (${quietText}) until ${label} has history.`;
  let roomiest: { hour: string; room: number } | null = null;
  for (const hour of pool.ahead) {
    if (hour.known && (!roomiest || toNumber(hour.room) > roomiest.room)) roomiest = { hour: hour.hour, room: toNumber(hour.room) };
  }
  const history = `Busiest so far: ${busiest.day} ${pad(busiest.hour)}:00, up to ${String(busiest.pct)}% firm. Over ${String(pool.hours)} recorded hours ${label} peaked at ${String(pool.peakUsedPct)}% occupied, ${String(pool.meanUsedPct)}% on average.`;
  const ahead = roomiest && knownAhead > 0
    ? ` Most room in the next 24 h: ${formatClock(roomiest.hour, clock)}, with ${formatPoolAmount(pool.pool, roomiest.room)} for deferred work.`
    : ` No forecast for the next 24 h yet; deferred work follows the quiet hours (${quietText}).`;
  return `${history}${ahead} Tap an hour to read it.`;
}
