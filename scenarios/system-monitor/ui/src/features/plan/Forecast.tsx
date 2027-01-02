import { DayTicks, Segments, trackStart, useCompute } from '@vrooli/compute-ui';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { useMemo, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { amountIn, parseInstant, poolKind, poolName, toNumber } from '../capacity/capacityFormat';
import type { PoolUsage } from '../capacity/types';
import { DAY, HOUR, QUARTER, plannedUse, type Resource } from './planModel';

const STEPS = DAY / QUARTER;
const HIGH = 140;
const WIDE = 1000;

const partOf = (pool: PoolUsage): Resource | undefined => {
  const kind = poolKind(pool.resourceKind || pool.pool);
  return kind === 'other' ? undefined : kind;
};

/** What is or will be in use at a moment. Undefined where nothing was recorded and nothing can be foreseen. */
function usedAt(pool: PoolUsage, part: Resource, tasks: readonly Task[], at: Date, now: Date): number | undefined {
  const time = at.getTime();
  const hourOf = (value: string) => parseInstant(value)?.getTime() ?? NaN;
  const holds = (hour: string) => time >= hourOf(hour) && time < hourOf(hour) + HOUR;
  const total = toNumber(pool.total);
  const [current] = pool.ahead;
  const thisHour = current ? hourOf(current.hour) : Math.floor(now.getTime() / HOUR) * HOUR;
  if (time < thisHour) {
    const recorded = pool.recentHours.find(hour => holds(hour.hour) && hour.samples > 0n);
    return recorded && Math.min(total, toNumber(recorded.usedMean));
  }
  if (time < thisHour + HOUR) return pool.now && Math.min(total, toNumber(pool.now.used));
  const expected = pool.ahead.find(hour => holds(hour.hour));
  return expected?.known ? Math.min(total, toNumber(expected.firm) + plannedUse(tasks, part, at)) : undefined;
}

interface ForecastProps {
  pools: readonly PoolUsage[];
  chosen: PoolUsage;
  onChoose: (pool: string) => void;
  /** The tasks on this computer. */
  tasks: readonly Task[];
}

/** One part of one computer over the next 24 hours: what it usually does then, and what is planned on top. */
export function Forecast({ pools, chosen, onChoose, tasks }: ForecastProps) {
  const { f, now } = useCompute();
  const [at, setAt] = useState<number>();
  const today = trackStart(now).getTime();
  const from = useMemo(() => new Date(today), [today]);
  const part = partOf(chosen);
  const values = useMemo(
    () => Array.from({ length: STEPS }, (_, step) => (part ? usedAt(chosen, part, tasks, new Date(today + step * QUARTER), now) : undefined)),
    [chosen, part, tasks, today, now],
  );
  const present = Math.max(0, Math.min(STEPS - 1, Math.floor((now.getTime() - today) / QUARTER)));
  const step = at ?? present;
  const total = toNumber(chosen.total);
  const value = values[step];
  const amount = (raw: number) => amountIn(chosen.pool, raw);
  const time = new Date(today + step * QUARTER);
  const isNow = step === present;
  const said = isNow ? 'Now' : f.when(time);
  const unknown = 'Not known';
  const readings = value === undefined ? unknown : `${amount(value).text} in use, ${amount(total - value).number} free`;

  const move = (event: PointerEvent<HTMLElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    if (box.width > 0) setAt(Math.max(0, Math.min(STEPS - 1, Math.floor(((event.clientX - box.left) / box.width) * STEPS))));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const next = { ArrowLeft: step - 1, ArrowRight: step + 1, ArrowDown: step - 1, ArrowUp: step + 1, PageDown: step - 12, PageUp: step + 12, Home: 0, End: STEPS - 1 }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    setAt(Math.max(0, Math.min(STEPS - 1, next)));
  };

  return (
    <section className="plan-box" aria-label="Next 24 hours">
      <div className="plan-title">
        <h2>Next 24 hours</h2>
        {pools.length > 1 && (
          <Segments label="Show" value={chosen.pool} options={pools.map(pool => ({ value: pool.pool, label: poolName(pool, pools) }))} onChange={onChoose} />
        )}
      </div>
      <p className="plan-read">
        <b>{said}</b>
        {value === undefined ? <span>{unknown}</span> : (
          <>
            <span><i className="plan-used" />{amount(value).text} in use</span>
            <span><i className="plan-free" />{amount(total - value).number} free</span>
          </>
        )}
      </p>
      <div
        className="plan-chart"
        role="slider"
        tabIndex={0}
        aria-label={`${poolName(chosen, pools)} over the next 24 hours`}
        aria-valuemin={0}
        aria-valuemax={STEPS - 1}
        aria-valuenow={step}
        aria-valuetext={`${said}: ${readings}`}
        onPointerMove={move}
        onPointerDown={move}
        onPointerLeave={() => { setAt(undefined); }}
        onBlur={() => { setAt(undefined); }}
        onKeyDown={onKeyDown}
      >
        <small>{amount(total).text}</small>
        <Shape values={values} total={total} />
        <i style={{ insetInlineStart: `${String((step / STEPS) * 100)}%` }} aria-hidden="true" />
      </div>
      <DayTicks from={from} />
    </section>
  );
}

/** Stretches of steps, and hatching where nothing is known. An unknown hour is never drawn as an empty one. */
function Shape({ values, total }: { values: readonly (number | undefined)[]; total: number }) {
  const x = (step: number) => (step / STEPS) * WIDE;
  const y = (value: number) => (8 + (1 - (total > 0 ? value / total : 0)) * (HIGH - 8)).toFixed(1);
  const runs: { known: boolean; from: number; values: number[] }[] = [];
  values.forEach((value, step) => {
    const last = runs.at(-1);
    if (last && last.known === (value !== undefined)) last.values.push(value ?? 0);
    else runs.push({ known: value !== undefined, from: step, values: [value ?? 0] });
  });
  return (
    <>
      <svg viewBox={`0 0 ${String(WIDE)} ${String(HIGH)}`} preserveAspectRatio="none" aria-hidden="true">
        {runs.filter(run => run.known).map(run => {
          const line = run.values.map((value, index) => (index === 0 ? `M${String(x(run.from))} ${y(value)}` : `H${String(x(run.from + index))}V${y(value)}`)).join('')
            + `H${String(x(run.from + run.values.length))}`;
          return (
            <g key={run.from}>
              <path className="plan-area" d={`${line}V${String(HIGH)}H${String(x(run.from))}Z`} />
              <path className="plan-line" d={line} vectorEffect="non-scaling-stroke" />
            </g>
          );
        })}
      </svg>
      {runs.filter(run => !run.known).map(run => (
        <i
          key={run.from}
          className="plan-unknown"
          style={{ insetInlineStart: `${String((run.from / STEPS) * 100)}%`, width: `${String((run.values.length / STEPS) * 100)}%` }}
          aria-hidden="true"
        />
      ))}
    </>
  );
}
