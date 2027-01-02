import type { Computer, Reading } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { useRef, useState } from 'react';
import type { KeyboardEvent, PointerEvent } from 'react';
import type { Part, Say } from './computer.js';
import { freshReading, noReading, usedPercent } from './computer.js';
import { partName, useSay } from './computers.js';
import { toDate } from './format.js';

const HOUR_MS = 3_600_000;
/** Two readings further apart than this have a hole between them, and the line shows it. */
const HOLE_MS = 5 * 60_000;
const HEIGHT = 64;

/** "9 of 24 cores", "26 of 64 GB". Empty when the size isn't known. */
function amount(part: Part, percent: number, computer: Computer, { f, w }: Say): string {
  const hardware = computer.hardware;
  if (!hardware) return '';
  if (part === 'cpu') {
    if (hardware.cores <= 0) return '';
    const used = (percent / 100) * hardware.cores;
    return w.size.of(used < 1 ? w.size.underOne : f.number(Math.round(used)), w.size.cores(hardware.cores, f.number(hardware.cores)));
  }
  const whole = part === 'memory' ? hardware.memoryBytes : part === 'graphics' ? hardware.gpuMemoryBytes : hardware.diskBytes;
  if (whole <= 0n) return '';
  const all = f.bytes(whole);
  const used = f.bytes((percent / 100) * Number(whole));
  // The unit is said once when it is the same.
  const unit = all.replace(/^[\p{Nd}.,٫٬\s]+/u, '');
  return w.size.of(unit && used.endsWith(unit) ? used.slice(0, -unit.length).trim() : used, all);
}

interface ReadingTileProps {
  computer: Computer;
  part: Part;
  /** The last hour, oldest first. */
  history: readonly Reading[];
}

/** One reading now, and its last hour. Touch, hover or arrow keys read any moment of it. */
export function ReadingTile({ computer, part, history }: ReadingTileProps) {
  const say = useSay();
  const { f, w, now } = say;
  const chart = useRef<HTMLDivElement | null>(null);
  const [at, setAt] = useState<number>();
  const label = partName(part, say);
  const reading = freshReading(computer, now);
  const current = usedPercent(reading, computer.hardware, part);

  if (current === undefined) {
    return (
      <li className="vc-tile">
        <h2 className="vc-part">{label}</h2>
        <p><b className="vc-dash" aria-hidden="true">–</b><span>{noReading(computer, say)}</span></p>
        <div className="vc-spark" />
      </li>
    );
  }

  const end = now.getTime();
  const points = history.flatMap(entry => {
    const value = usedPercent(entry, computer.hardware, part);
    if (value === undefined || !entry.at) return [];
    const time = toDate(entry.at).getTime();
    return time >= end - HOUR_MS && time <= end ? [{ time, value }] : [];
  });
  const newest = reading?.at ? toDate(reading.at).getTime() : end;
  if (!points.length || (points.at(-1)?.time ?? 0) < newest) points.push({ time: Math.min(newest, end), value: current });
  const x = (time: number) => ((time - (end - HOUR_MS)) / HOUR_MS) * 300;
  const y = (value: number) => 56 - value * 0.5;
  // A hole in the readings breaks the line, so nothing is drawn that wasn't read.
  const stretches: { time: number; value: number }[][] = [];
  for (const point of points) {
    const last = stretches.at(-1);
    const before = last?.at(-1);
    if (last && before && point.time - before.time <= HOLE_MS) last.push(point);
    else stretches.push([point]);
  }
  const line = stretches.map(s => s.map((p, i) => `${i ? 'L' : 'M'}${x(p.time).toFixed(1)} ${y(p.value).toFixed(1)}`).join('')).join('');
  const area = stretches.map(s => {
    const first = s[0];
    const last = s.at(-1);
    return first && last ? `${s.map((p, i) => `${i ? 'L' : 'M'}${x(p.time).toFixed(1)} ${y(p.value).toFixed(1)}`).join('')}L${x(last.time).toFixed(1)} ${String(HEIGHT)}L${x(first.time).toFixed(1)} ${String(HEIGHT)}Z` : '';
  }).join('');

  const last = points.length - 1;
  const index = at === undefined ? last : Math.min(at, last);
  const shown = points[index] ?? { time: end, value: current };
  const reads = index !== last;

  const point = (event: PointerEvent) => {
    const box = chart.current?.getBoundingClientRect();
    if (!box || box.width === 0) return;
    const share = (event.clientX - box.left) / box.width;
    const time = end - HOUR_MS + share * HOUR_MS;
    let nearest = 0;
    points.forEach((p, i) => { if (Math.abs(p.time - time) < Math.abs((points[nearest]?.time ?? 0) - time)) nearest = i; });
    setAt(nearest);
  };
  const onKeyDown = (event: KeyboardEvent) => {
    const moves: Record<string, number> = { ArrowLeft: index - 1, ArrowRight: index + 1, Home: 0, End: last };
    const next = moves[event.key];
    if (next === undefined) return;
    event.preventDefault();
    setAt(Math.max(0, Math.min(last, next)));
  };
  const ago = w.computer.ago(f.span(end - shown.time));

  return (
    <li className="vc-tile">
      <h2 className="vc-part">{label}</h2>
      <p>
        <b>{f.percent(shown.value)}</b>
        <span>{reads ? ago : amount(part, current, computer, say)}</span>
      </p>
      <div
        ref={chart}
        className="vc-spark"
        role="slider"
        tabIndex={0}
        aria-label={w.computer.lastHour(label, f.percent(current))}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(shown.value)}
        aria-valuetext={`${f.percent(shown.value)}, ${reads ? ago : w.time.now}`}
        onKeyDown={onKeyDown}
        onPointerMove={point}
        onPointerDown={point}
        onPointerLeave={() => { setAt(undefined); }}
        onBlur={() => { setAt(undefined); }}
      >
        <svg viewBox={`0 0 300 ${String(HEIGHT)}`} preserveAspectRatio="none" aria-hidden="true">
          <path className="vc-area" d={area} />
          <path className="vc-ln" d={line} vectorEffect="non-scaling-stroke" />
        </svg>
        <i style={{ left: `min(${((x(shown.time) / 300) * 100).toFixed(2)}%, 100% - 7px)`, top: `${((y(shown.value) / HEIGHT) * 100).toFixed(2)}%` }} />
      </div>
    </li>
  );
}
