import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { ChevronRight } from 'lucide-react';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useSay } from './computers.js';
import { useCompute } from './context.js';
import { toDate } from './format.js';
import { Progress, cx } from './primitives.js';
import type { DayItem } from './task.js';
import { isAgents, isLong, repeatWord, taskStatus, titleOf } from './task.js';

interface TaskRowProps {
  task: Task;
  computer?: Computer | undefined;
  /** Say which computer it is on, for a list with more than one. */
  showComputer?: boolean;
}

export function TaskRow({ task, computer, showComputer }: TaskRowProps) {
  const say = useSay();
  const { open } = useCompute();
  const { dot, text } = taskStatus(task, computer, say);
  const details = say.f.dots([
    text,
    showComputer ? computer?.name ?? task.computerName : '',
    isAgents(task) ? say.w.task.forWho(task.who?.name ?? '') : '',
    repeatWord(task.spec?.repeat?.rule, say.w),
  ]);
  return (
    <button type="button" className="vc-task" onClick={() => { open({ kind: 'task', id: task.id }); }}>
      <i className={cx('vc-dot', `vc-dot-${dot}`)} aria-hidden="true" />
      <span>
        <b>{titleOf(task)}</b>
        <small>{details}</small>
        {task.state === TaskState.RUNNING && !isLong(task) && !task.stale && task.progress !== undefined && <Progress value={task.progress} />}
      </span>
      <ChevronRight size={18} aria-hidden="true" />
    </button>
  );
}

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const ROW = 40;
/** In these states the end time is a promise. Later ones say for themselves what is happening. */
const HAS_END = [ComputerState.ON, ComputerState.PLANNED, ComputerState.STARTING];
const THIN_ROW = 14;
const THIN_TRACK = 24;

const QUARTER = HOUR / 4;

interface BarProps {
  item: DayItem;
  label: string;
  name: string;
  /** Both in hundredths of the day. */
  left: number;
  width: number;
  top: number;
  trackWidth: number;
}

/** One stretch. Press it to open its task, or pull a planned one to another time and agree there. */
function Bar({ item, label, name, left, width, top, trackWidth }: BarProps) {
  const { open, now } = useCompute();
  const pull = useRef<{ x: number; by: number } | undefined>(undefined);
  const [by, setBy] = useState(0);
  const canPull = item.kind === 'plan' && !item.again && trackWidth > 0;
  const onRow = getComputedDirection();
  const settle = () => {
    const moved = pull.current?.by ?? 0;
    pull.current = undefined;
    setBy(0);
    if (moved) open({ kind: 'task', id: item.id, startAt: new Date(Math.max(now.getTime(), item.start.getTime() + moved)) });
  };
  return (
    <button
      type="button"
      className={cx('vc-bar', `vc-bar-${item.kind}`, canPull && 'vc-pull', by !== 0 && 'vc-pulled')}
      style={{ insetInlineStart: `${String(left + (by / DAY) * 100)}%`, width: `${String(width)}%`, top }}
      title={label}
      aria-label={label}
      onPointerDown={event => {
        if (!canPull || event.button !== 0) return;
        event.currentTarget.setPointerCapture(event.pointerId);
        pull.current = { x: event.clientX, by: 0 };
      }}
      onPointerMove={event => {
        const from = pull.current;
        if (!from) return;
        const next = Math.round((((event.clientX - from.x) * onRow) / trackWidth) * DAY / QUARTER) * QUARTER;
        pull.current = { x: from.x, by: next };
        setBy(next);
      }}
      onPointerCancel={() => { pull.current = undefined; setBy(0); }}
      onClick={event => {
        // Letting go after a pull also clicks. A key press never pulls.
        if (event.detail !== 0 && pull.current?.by) settle();
        else {
          pull.current = undefined;
          open({ kind: 'task', id: item.id });
        }
      }}
    >
      {name && <span>{name}</span>}
    </button>
  );
}

/** Which way the day runs across the screen: 1 for left to right, -1 for right to left. */
const getComputedDirection = (): 1 | -1 => (typeof document !== 'undefined' && document.documentElement.dir === 'rtl' ? -1 : 1);

interface DayTrackProps {
  items: readonly DayItem[];
  computer: Computer;
  /** The first moment on the track. */
  from: Date;
  /** Whose day it is, where a page shows more than one. */
  label?: string;
  /** A thin day to look at, for a screen too small to press its bars. The page needs another way to open a task. */
  dense?: boolean;
}

/** The marks above a day, every three hours on the hour. */
export function DayTicks({ from }: { from: Date }) {
  const { f } = useSay();
  const marks = useMemo(() => {
    const midnight = f.startOfDay(from).getTime();
    const out: Date[] = [];
    for (let i = 0; i < 17 && out.length < 9; i++) {
      const mark = midnight + i * 3 * HOUR;
      if (mark > from.getTime() + HOUR && mark < from.getTime() + DAY - HOUR / 2) out.push(new Date(mark));
    }
    return out;
  }, [f, from]);
  return (
    <div className="vc-ticks" aria-hidden="true">
      {marks.map(mark => <span key={mark.getTime()} style={{ insetInlineStart: `${String(((mark.getTime() - from.getTime()) / DAY) * 100)}%` }}>{f.hour(mark)}</span>)}
    </div>
  );
}

/** A day of tasks on one computer. Every bar opens its task, unless the day is thin. */
export function DayTrack({ items, computer, from, label = '', dense = false }: DayTrackProps) {
  const say = useSay();
  const { f, w, now } = say;
  const box = useRef<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    setWidth(element.clientWidth);
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(() => { setWidth(element.clientWidth); });
    watch.observe(element);
    return () => { watch.disconnect(); };
  }, [dense]);

  const begin = from.getTime();
  const x = (time: number) => Math.max(0, Math.min(100, ((time - begin) / DAY) * 100));
  const ends: number[] = [];
  const placed = items
    .filter(item => (item.end?.getTime() ?? Infinity) > begin && item.start.getTime() < begin + DAY)
    .map(item => {
      const until = item.end?.getTime() ?? Infinity;
      let row = ends.findIndex(end => end <= item.start.getTime());
      if (row < 0) row = ends.length;
      ends[row] = until;
      return { item, row, left: x(item.start.getTime()), right: x(until) };
    });
  const pixels = width / 100;
  const last = HAS_END.includes(computer.state) ? computer.rental?.endsAt : undefined;

  const says = (item: DayItem): string => (item.end ? w.day.toOne(item.title, f.when(item.start), f.when(item.end)) : w.day.allTheTime(item.title));
  const rows = Math.max(1, ends.length);
  const heading = label || w.day.today;
  const marks = (
    <>
      {last && <i className="vc-gone" style={{ insetInlineStart: `${String(x(toDate(last).getTime()))}%` }} aria-hidden="true" />}
      {begin < now.getTime() && <i className="vc-nowline" style={{ insetInlineStart: `${String(x(now.getTime()))}%` }} aria-hidden="true" />}
    </>
  );
  const dim = computer.state === ComputerState.NOT_ANSWERING && 'vc-dim';

  if (dense) {
    return (
      <div
        className={cx('vc-track', 'vc-thin', dim)}
        role="img"
        aria-label={[heading, ...placed.map(({ item }) => says(item))].join(w.common.period)}
        style={{ height: Math.max(THIN_TRACK, rows * THIN_ROW + 4) }}
      >
        {marks}
        {placed.map(({ item, row, left, right }) => (
          <i
            key={`${item.id}${String(item.start.getTime())}`}
            className={cx('vc-bar', `vc-bar-${item.kind}`)}
            style={{ insetInlineStart: `${String(left)}%`, width: `${String(right - left)}%`, top: rows === 1 ? 5 : row * THIN_ROW + 2 }}
          />
        ))}
      </div>
    );
  }
  return (
    <div ref={box} className={cx('vc-track', dim)} role="group" aria-label={heading} style={{ height: rows * ROW + 6 }}>
      {marks}
      {placed.map(({ item, row, left, right }) => {
        const next = placed.filter(other => other.row === row && other.left > left).sort((a, b) => a.left - b.left)[0];
        const wide = item.title.length * 7.3 + 22;
        const gap = ((next?.left ?? 100) - right) * pixels;
        // The name goes in its bar when it fits, beside it when there is room, and is always in the label.
        const inside = (right - left) * pixels >= wide || (gap < wide && right - left > 9);
        const top = row * ROW + 7;
        return (
          <span key={`${item.id}${String(item.start.getTime())}`}>
            <Bar item={item} label={says(item)} left={left} width={right - left} top={top} trackWidth={width} name={inside ? item.title : ''} />
            {!inside && gap > 64 && (
              <em aria-hidden="true" style={{ insetInlineStart: `${String(right)}%`, top, maxWidth: Math.floor(gap) }}>{item.title}</em>
            )}
          </span>
        );
      })}
    </div>
  );
}

/** Where a day's track starts: the hour before now. */
export const trackStart = (now: Date): Date => new Date(Math.floor((now.getTime() - 20 * 60_000) / HOUR) * HOUR - HOUR);
