import { useId, useState, type KeyboardEvent, type MouseEvent } from 'react';
import { hostTime, hourName, inQuietWindow, parseInstant, parseQuietHours, poolWeekWindows, type HostClock } from '../capacityFormat';
import type { PoolUsage } from '../types';
import './UsageHeatmap.css';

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
const WINDOW_HOURS = 6;

/** Undefined for an hour with no record, which is not the same as an idle one. */
function cellPct(pool: PoolUsage, weekday: number, hour: number): number | undefined {
  const pct = pool.week.find(day => day.weekday === weekday)?.firmPct[hour];
  return pct === undefined || pct < 0 ? undefined : pct;
}

const said = (pct: number | undefined): string => (pct === undefined ? 'no record' : `${String(pct)}% in use`);

interface WeekGridProps {
  pool: PoolUsage;
  /** What the pool is called on the page: "Memory". */
  name: string;
  /** The computer's own time, when it should be marked. */
  now?: { weekday: number; hour: number } | undefined;
}

/** The most this part was busy in each hour of the week, on the computer's own clock. Choose an hour to read it. */
export function WeekGrid({ pool, name, now }: WeekGridProps) {
  const id = useId();
  const [picked, setPicked] = useState<{ weekday: number; hour: number }>();
  const active = picked ?? now ?? { weekday: 1, hour: 0 };
  const cellId = (weekday: number, hour: number) => `${id}-${String(weekday)}-${String(hour)}`;

  const onClick = (event: MouseEvent<HTMLElement>) => {
    const cell = event.target instanceof Element ? event.target.closest<HTMLElement>('td[data-hour]') : null;
    if (cell) setPicked({ weekday: Number(cell.dataset.weekday), hour: Number(cell.dataset.hour) });
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const row = DAYS.findIndex(day => day.weekday === active.weekday);
    const step = { ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] }[event.key];
    if (!step) return;
    event.preventDefault();
    const [down = 0, along = 0] = step;
    const day = DAYS[Math.max(0, Math.min(DAYS.length - 1, row + down))];
    if (day) setPicked({ weekday: day.weekday, hour: Math.max(0, Math.min(23, active.hour + along)) });
  };

  const day = picked && DAYS.find(one => one.weekday === picked.weekday);
  return (
    <>
      <table
        className="week-grid"
        role="grid"
        tabIndex={0}
        aria-label={`How busy ${name} is in each hour of the week`}
        aria-activedescendant={cellId(active.weekday, active.hour)}
        onClick={onClick}
        onKeyDown={onKeyDown}
      >
        <tbody>
          {DAYS.map(({ weekday, short, long }) => (
            <tr key={weekday}>
              <th scope="row" data-now={weekday === now?.weekday || undefined}><abbr title={long}>{short}</abbr></th>
              {HOURS.map(hour => {
                const pct = cellPct(pool, weekday, hour);
                const isPicked = picked?.weekday === weekday && picked.hour === hour;
                return (
                  <td
                    key={hour}
                    id={cellId(weekday, hour)}
                    role="gridcell"
                    aria-selected={isPicked}
                    aria-label={`${long} ${hourName(hour)}, ${said(pct)}`}
                    data-weekday={weekday}
                    data-hour={hour}
                    data-unknown={pct === undefined || undefined}
                    title={`${short} ${hourName(hour)}, ${said(pct)}`}
                    style={pct === undefined ? undefined : { ['--week-use' as string]: pct / 100 }}
                  />
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="week-axis" aria-hidden="true"><span>Midnight</span><span>Noon</span><span>Midnight</span></p>
      <p className="week-read" aria-live="polite">
        {picked && day && `${day.long} ${hourName(picked.hour)}: ${said(cellPct(pool, picked.weekday, picked.hour))}.`}
      </p>
    </>
  );
}

interface UsageHeatmapProps {
  pool: PoolUsage;
  name: string;
  /** The configured quiet hours, "HH:MM-HH:MM". */
  quietHours: string;
  /** When the usage record was read (RFC3339). */
  observedAt: string;
  /** The computer's clock at that reading: the grid's hours are its local hours. */
  clock: HostClock;
}

/** When one part of the computer is usually busy, and what waiting tasks do until that is known. */
export function UsageHeatmap({ pool, name, quietHours, observedAt, clock }: UsageHeatmapProps) {
  const now = hostTime(parseInstant(observedAt) ?? new Date(), clock);
  const windows = poolWeekWindows(pool);
  const quiet = parseQuietHours(quietHours);
  const span = (start: number) => `${hourName(start)} to ${hourName(start + WINDOW_HOURS)}`;
  const quietSpan = quiet && `${hourName(HOURS.find(hour => inQuietWindow(quiet, hour) && !inQuietWindow(quiet, (hour + 23) % 24)) ?? 0)} to ${hourName(Math.ceil(quiet.endHour))}`;
  return (
    <section className="plan-box" aria-label="When it’s usually busy">
      <h2>When it’s usually busy</h2>
      <WeekGrid pool={pool} name={name} now={now} />
      <p>
        {windows
          ? `Quietest from ${span(windows.quiet.start)}.`
          : `Not enough of a record yet.${quietSpan ? ` Until there is, tasks that wait for a quiet time start from ${quietSpan}.` : ''}`}
      </p>
    </section>
  );
}
