import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { isAlwaysOn, isOver, isRunning, isWaiting, toDate, toMs, type Format } from '@vrooli/compute-ui';

export const HOUR = 3_600_000;
export const DAY = 24 * HOUR;

/** Tasks are read a week ahead, so a later day would look empty without being it. */
export const LAST_DAY = 6;

/**
 * The same time of day some days later, as the person's clock shows it. Adding
 * 24 hours would be an hour out on every day after the clocks change.
 */
export function sameTimeLater(from: Date, days: number, f: Format): Date {
  if (days === 0) return from;
  const guess = from.getTime() + days * DAY;
  const wanted = f.clock(from);
  for (const minutes of [0, -60, 60, -30, 30]) {
    const candidate = new Date(guess + minutes * 60_000);
    if (f.clock(candidate) === wanted) return candidate;
  }
  // That time doesn't exist on the day the clocks go forward.
  return new Date(guess);
}

const byStart = (a: Task, b: Task): number =>
  (a.startsAt ? toDate(a.startsAt).getTime() : Infinity) - (b.startsAt ? toDate(b.startsAt).getTime() : Infinity);

export interface Sorted {
  running: Task[];
  next: Task[];
  /** Over since midnight, the latest first. */
  over: Task[];
}

/** What there is to list. A task still waiting for a computer is asked about at the top of the page instead. */
export function sortTasks(tasks: readonly Task[], f: Format): Sorted {
  const active = tasks.filter(task => !isOver(task) && !isWaiting(task));
  return {
    running: active.filter(isRunning),
    next: active.filter(task => !isRunning(task)).sort(byStart),
    over: tasks
      .filter(task => isOver(task) && task.finishedAt !== undefined && f.daysAway(task.finishedAt) === 0)
      .sort((a, b) => (b.finishedAt ? toDate(b.finishedAt).getTime() : 0) - (a.finishedAt ? toDate(a.finishedAt).getTime() : 0)),
  };
}

export const startsWithinADay = (task: Task, now: Date): boolean =>
  task.startsAt !== undefined && toDate(task.startsAt).getTime() < now.getTime() + DAY;

const ARRIVING = [ComputerState.PLANNED, ComputerState.STARTING, ComputerState.RETURNING];

export const isArriving = (computer: Computer): boolean => ARRIVING.includes(computer.state);

/** One just rented comes first, so that it is seen at once. */
export const inOrder = (computers: readonly Computer[]): Computer[] =>
  [...computers].sort((a, b) => Number(isArriving(b)) - Number(isArriving(a)));

/**
 * How long a computer stays free from a moment for work that needs this much
 * graphics memory: until a planned task takes it, or the computer ends.
 * Undefined when nothing known is in the way.
 */
export function freeUntil(computer: Computer, tasks: readonly Task[], from: Date, graphicsBytes: bigint): Date | undefined {
  const whole = computer.hardware?.gpuMemoryBytes ?? 0n;
  const taken = tasks.flatMap(task => {
    if (task.computerId !== computer.id || isOver(task) || isWaiting(task) || !task.startsAt) return [];
    const starts = [task.startsAt, ...task.nextRounds].map(toDate).filter(start => start > from);
    return whole - (task.spec?.need?.gpuMemoryBytes ?? 0n) < graphicsBytes ? starts : [];
  });
  const ends = computer.rental?.latestEndAt ?? computer.rental?.endsAt;
  const limits = [...taken, ...(ends ? [toDate(ends)] : [])].map(date => date.getTime());
  return limits.length ? new Date(Math.min(...limits)) : undefined;
}

export type Resource = 'cpu' | 'ram' | 'vram';

export const QUARTER = HOUR / 4;

/** What planned work will take of one part at a moment, in that part's own unit: thousandths of a core, or bytes. */
export function plannedUse(tasks: readonly Task[], part: Resource, at: Date): number {
  const time = at.getTime();
  return tasks.reduce((sum, task) => {
    const need = task.spec?.need;
    // Work that never stops is already in the computer's own record.
    if (!need || isOver(task) || isWaiting(task) || isAlwaysOn(task)) return sum;
    const amount = part === 'cpu' ? need.cores * 1000 : Number(part === 'ram' ? need.memoryBytes : need.gpuMemoryBytes);
    const first = task.startedAt ?? task.startsAt;
    if (!first) return sum;
    const length = need.expected ? toMs(need.expected) : HOUR;
    const spans = [
      { start: toDate(first).getTime(), end: task.endsAt ? toDate(task.endsAt).getTime() : toDate(first).getTime() + length },
      ...task.nextRounds.map(round => ({ start: toDate(round).getTime(), end: toDate(round).getTime() + length })),
    ];
    return spans.some(span => span.start <= time && time < span.end) ? sum + amount : sum;
  }, 0);
}
