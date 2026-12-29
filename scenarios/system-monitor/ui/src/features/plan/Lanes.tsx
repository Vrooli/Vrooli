import {
  DayTicks, DayTrack, IconButton, cx, dayItems, freshReading, isDown, partName, partsOf, pill, terms, trackStart, usedPercent, useCompute, useSay,
} from '@vrooli/compute-ui';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { useMemo } from 'react';
import { LAST_DAY, inOrder, isArriving, sameTimeLater } from './planModel';
import { useNarrow } from './useNarrow';

/** Beyond this many, the ones with nothing planned fold away. */
const CROWD = 10;

function MiniMeters({ computer }: { computer: Computer }) {
  const say = useSay();
  const reading = freshReading(computer, say.now);
  if (!reading) return null;
  return (
    <span className="plan-mini">
      {partsOf(computer.hardware).map(part => {
        const used = part === 'disk' ? undefined : usedPercent(reading, computer.hardware, part);
        if (used === undefined) return null;
        return (
          <span key={part} role="img" aria-label={`${partName(part, say, true)} ${say.f.percent(used)}`}>
            <i className={`plan-${part}`} style={{ width: `${String(used)}%` }} />
          </span>
        );
      })}
    </span>
  );
}

interface LaneProps {
  computer: Computer;
  tasks: readonly Task[];
  from: Date;
  /** Its own list couldn't be read, so an empty track doesn't mean nothing is planned. */
  unread: boolean;
}

function Lane({ computer, tasks, from, unread }: LaneProps) {
  const say = useSay();
  const { open } = useCompute();
  const narrow = useNarrow();
  const { text, tone } = pill(computer, say);
  const says = isDown(computer) || isArriving(computer) ? text : unread ? say.w.computer.tasksUnknown : terms(computer, say);
  const items = useMemo(() => dayItems(tasks, say.now), [tasks, say.now]);
  return (
    <li className="plan-lane">
      <button type="button" className="plan-who" onClick={() => { open({ kind: 'peek', computerId: computer.id }); }}>
        <b>{computer.name}</b>
        <small className={cx(((isDown(computer) && tone === 'hot') || unread) && 'plan-hot')}>{says}</small>
        <MiniMeters computer={computer} />
      </button>
      <DayTrack items={items} computer={computer} from={from} label={computer.name} dense={narrow} />
    </li>
  );
}

interface LanesProps {
  computers: readonly Computer[];
  tasks: readonly Task[];
  unread: ReadonlySet<string>;
  /** Whole days from today. */
  day: number;
  onDay: (day: number) => void;
}

/** Every computer's tasks over the same 24 hours. */
export function Lanes({ computers, tasks, unread, day, onDay }: LanesProps) {
  const { f, now } = useCompute();
  const today = trackStart(now).getTime();
  const from = useMemo(() => sameTimeLater(new Date(today), day, f), [today, day, f]);
  const byComputer = useMemo(() => {
    const out = new Map<string, Task[]>();
    for (const task of tasks) out.set(task.computerId, [...(out.get(task.computerId) ?? []), task]);
    return out;
  }, [tasks]);
  const isQuiet = (computer: Computer): boolean =>
    computers.length > CROWD && !unread.has(computer.id) && !isDown(computer) && !isArriving(computer)
    && dayItems(byComputer.get(computer.id) ?? [], now).length === 0;
  const lane = (computer: Computer) => (
    <Lane key={computer.id} computer={computer} from={from} tasks={byComputer.get(computer.id) ?? none} unread={unread.has(computer.id)} />
  );
  const ordered = inOrder(computers);
  const quiet = ordered.filter(isQuiet);
  return (
    <section className="plan-box plan-lanes" aria-label="Timeline">
      <div className="plan-days">
        <IconButton icon={ChevronLeft} label="Earlier" disabled={day === 0} onClick={() => { onDay(day - 1); }} />
        <b aria-live="polite">{day === 0 ? 'Today and tonight' : `${f.when(from)}, for 24 hours`}</b>
        <IconButton icon={ChevronRight} label="Later" disabled={day >= LAST_DAY} onClick={() => { onDay(day + 1); }} />
      </div>
      <div className="plan-lane plan-lane-head"><span /><DayTicks from={from} /></div>
      <ul>{ordered.filter(computer => !quiet.includes(computer)).map(lane)}</ul>
      {quiet.length > 0 && (
        <details className="plan-fold">
          <summary>{quiet.length === 1 ? '1 computer' : `${f.number(quiet.length)} computers`} with nothing planned<ChevronDown size={18} aria-hidden="true" /></summary>
          <ul>{quiet.map(lane)}</ul>
        </details>
      )}
      <p className="plan-keys" aria-hidden="true">
        <span><i className="plan-cpu" />Processor</span>
        <span><i className="plan-memory" />Memory</span>
        {computers.some(computer => partsOf(computer.hardware).includes('graphics')) && <span><i className="plan-graphics" />Graphics</span>}
        {computers.some(computer => computer.rental?.endsAt) && <span><i className="plan-hatch" />Ended</span>}
      </p>
    </section>
  );
}

const none: readonly Task[] = [];

/** The shape of the page while the computers are asked for. */
export function LanesWaiting() {
  return (
    <section className="plan-box plan-lanes plan-wait" aria-busy="true" aria-label="Timeline">
      <ul>{[1, 2, 3, 4, 5].map(row => <li key={row} className="plan-lane"><span className="plan-who"><b /><small /></span><span className="plan-track" /></li>)}</ul>
    </section>
  );
}
