import { create } from '@bufbuild/protobuf';
import type { Timestamp } from '@bufbuild/protobuf/wkt';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { Computer, TaskSlice } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Need, Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { NeedBasis, NeedSchema, RepeatRule, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { Say } from './computer.js';
import { toDate, toMs } from './format.js';
import type { Words } from './words/index.js';

const GB = 1024 ** 3;

export const titleOf = (t: Task): string => t.spec?.title || t.spec?.command?.argv.join(' ') || '';
export const isRunning = (t: Task): boolean => t.state === TaskState.RUNNING || t.state === TaskState.ALWAYS_ON;
export const isOver = (t: Task): boolean => [TaskState.DONE, TaskState.FAILED, TaskState.STOPPED].includes(t.state);
/**
 * Something is in the way, and holdDetail says what. A setting of ours stops it even when its computer is off.
 * What the computer itself said no longer counts once it has gone silent: then that is what it waits for.
 */
export const cannotStart = (t: Task): boolean =>
  (t.hold === 'permission' && t.state === TaskState.WAITING_FOR_COMPUTER)
  || (!t.stale && ((t.hold === 'permission' && t.state === TaskState.PLANNED) || (t.hold === 'error' && t.state === TaskState.WAITING_FOR_COMPUTER)));
/** It rents a computer each time, and nobody agreed yet to paying for the next one. */
export const needsYes = (t: Task): boolean => t.hold === 'needs_yes' && !isOver(t);
/** A yes is all it needs then, so it isn't also looking for a computer. */
export const isWaiting = (t: Task): boolean => !needsYes(t) && (t.state === TaskState.NEEDS_COMPUTER || t.state === TaskState.WAITING_FOR_ANSWER);
export const isAlwaysOn = (t: Task): boolean => t.state === TaskState.ALWAYS_ON || t.spec?.alwaysOn === true;
/** Past its expected time and still going. */
export const isLong = (t: Task): boolean => t.state === TaskState.RUNNING && t.timeLeft !== undefined;
export const isAgents = (t: Task): boolean => t.who?.kind === 'agent';

/** Its computer ends before it would be done. */
export function isCutShort(t: Task, c: Computer | undefined): boolean {
  const last = c?.rental?.latestEndAt ?? c?.rental?.endsAt;
  return !isOver(t) && !isAlwaysOn(t) && !isLong(t) && c?.state === ComputerState.ON
    && last !== undefined && t.endsAt !== undefined && toDate(t.endsAt) > toDate(last);
}

export function repeatWord(rule: RepeatRule | undefined, w: Words): string {
  switch (rule) {
    case RepeatRule.DAILY: return w.task.daily;
    case RepeatRule.WEEKDAYS: return w.task.weekdays;
    case RepeatRule.WEEKLY: return w.task.weekly;
    default: return '';
  }
}

/** TaskSlice carries the rule by its name, without the prefix. */
export function sliceRepeatWord(repeat: string, w: Words): string {
  return ({ daily: w.task.daily, weekdays: w.task.weekdays, weekly: w.task.weekly } as Record<string, string | undefined>)[repeat.toLowerCase()] ?? '';
}

export function needsLine(need: Need, alwaysOn: boolean, { f, w }: Say): string {
  return [
    !alwaysOn && need.expected ? w.plan.about(f.span(toMs(need.expected))) : '',
    need.cores > 0 ? (need.cores < 1 ? w.size.underOneCore : w.size.cores(need.cores, f.number(need.cores))) : '',
    need.memoryBytes > 0n ? w.size.memory(f.bytes(need.memoryBytes)) : '',
    need.gpuMemoryBytes > 0n ? w.size.graphics(f.bytes(need.gpuMemoryBytes)) : '',
  ].filter(Boolean).join(w.common.comma);
}

/** Where the figures come from, so a guess never looks like a fact. */
export function basisWord(need: Need, { f, w }: Say): string {
  switch (need.basis) {
    case NeedBasis.GUESS: return w.plan.guess;
    case NeedBasis.TYPED: return w.plan.typed;
    case NeedBasis.LAST_RUNS: return need.runs > 0 ? w.plan.lastRuns(need.runs, f.number(need.runs)) : w.plan.measuredLast;
    case NeedBasis.MODEL_SIZE: return w.plan.modelSize;
    case NeedBasis.MEASURED: return w.plan.measured;
    default: return w.plan.guess;
  }
}

export type Dot = 'on' | 'plan' | 'did' | 'wait' | 'bad';

export function failureWord(t: Task, w: Words): string {
  switch (t.failure?.kind) {
    case 'out_of_gpu_memory': return w.task.ranOutGraphics;
    case 'out_of_memory': return w.task.ranOutMemory;
    case 'time_limit': return w.task.ranOutTime;
    case 'computer_lost': return w.task.computerLost;
    default: return w.task.failed;
  }
}

/** The one line under a task's name, and the colour of its dot. */
export function taskStatus(t: Task, c: Computer | undefined, { f, w }: Say): { dot: Dot; text: string } {
  const name = c?.name || t.computerName;
  if (cannotStart(t)) return { dot: 'wait', text: w.task.cannotStart(name) };
  switch (t.state) {
    case TaskState.FAILED: return { dot: 'bad', text: failureWord(t, w) };
    case TaskState.DONE: return { dot: 'did', text: t.finishedAt ? w.task.finished(f.when(t.finishedAt)) : w.common.done };
    case TaskState.STOPPED: return { dot: 'did', text: t.finishedAt ? w.task.stopped(f.when(t.finishedAt)) : w.task.stop };
    case TaskState.NEEDS_COMPUTER: return { dot: 'wait', text: t.holdDetail || w.task.waiting };
    case TaskState.WAITING_FOR_ANSWER: return { dot: 'wait', text: w.task.waitingAnswer };
    case TaskState.WAITING_FOR_COMPUTER: return { dot: 'wait', text: w.task.waitingFor(name) };
    default: break;
  }
  if (t.stale || c?.state === ComputerState.NOT_ANSWERING) {
    const since = c?.lastSeenAt ?? t.observedAt;
    return { dot: 'wait', text: isRunning(t) && since ? w.task.noNews(f.when(since)) : w.task.waitingFor(name) };
  }
  if (isCutShort(t, c)) {
    const last = c?.rental?.latestEndAt ?? c?.rental?.endsAt;
    return { dot: 'wait', text: last ? w.task.endsFirst(name, f.when(last)) : w.task.wontFinish };
  }
  if (t.state === TaskState.ALWAYS_ON) return { dot: 'on', text: w.task.allTheTime };
  if (isLong(t)) return { dot: 'wait', text: t.endsAt ? w.task.longDue(f.when(t.endsAt)) : w.task.runningLong };
  if (t.state === TaskState.RUNNING) return { dot: 'on', text: t.endsAt ? w.task.doneAbout(f.when(t.endsAt)) : w.computer.tasks };
  if (needsYes(t)) return { dot: 'wait', text: w.task.needsYes };
  const expected = t.spec?.need?.expected;
  if (t.startsAt) return { dot: 'plan', text: expected ? w.task.aboutFor(f.when(t.startsAt), f.span(toMs(expected))) : f.when(t.startsAt) };
  return { dot: 'plan', text: t.hold === 'quiet' ? w.task.whenQuiet : w.task.whenRoom };
}

/** One stretch on the day's track. */
export interface DayItem {
  id: string;
  title: string;
  start: Date;
  /** Absent while it runs all the time. */
  end: Date | undefined;
  kind: 'live' | 'plan' | 'always' | 'long';
  /** A later round of a repeating task. */
  again: boolean;
}

const HOUR = 3_600_000;

export function dayItems(tasks: readonly Task[], now: Date): DayItem[] {
  return tasks.flatMap((t): DayItem[] => {
    if (isOver(t) || isWaiting(t)) return [];
    const title = titleOf(t);
    if (isAlwaysOn(t)) return [{ id: t.id, title, start: toDate(t.startedAt ?? timestampFromDate(new Date(0))), end: undefined, kind: 'always', again: false }];
    const begins: Timestamp | undefined = t.startedAt ?? t.startsAt;
    if (!begins) return [];
    const start = toDate(begins);
    const length = t.spec?.need?.expected ? toMs(t.spec.need.expected) : t.endsAt ? toDate(t.endsAt).getTime() - start.getTime() : HOUR;
    const live = t.state === TaskState.RUNNING;
    const due = t.endsAt ? toDate(t.endsAt) : new Date(start.getTime() + length);
    // Still going past its time: the bar reaches past now, never ends before it.
    const end = live && due < now ? new Date(now.getTime() + (t.timeLeft ? toMs(t.timeLeft) : HOUR / 4)) : due;
    const kind: DayItem['kind'] = live ? (isLong(t) ? 'long' : 'live') : 'plan';
    const first = { id: t.id, title, start, end, kind, again: false };
    const later = t.nextRounds.map(toDate).filter(round => round > start)
      .map((round): DayItem => ({ id: t.id, title, start: round, end: new Date(round.getTime() + length), kind: 'plan', again: true }));
    return [first, ...later];
  }).sort((a, b) => a.start.getTime() - b.start.getTime());
}

/** The same from Compute Manager's own slice, for when System Monitor can't be reached. */
export function sliceItems(slices: readonly TaskSlice[]): DayItem[] {
  return slices.flatMap((t): DayItem[] => {
    if (t.alwaysOn) return [{ id: t.id, title: t.title, start: new Date(0), end: undefined, kind: 'always', again: false }];
    if (!t.startsAt || !['running', 'planned'].includes(t.state)) return [];
    const start = toDate(t.startsAt);
    return [{ id: t.id, title: t.title, start, end: t.endsAt ? toDate(t.endsAt) : new Date(start.getTime() + HOUR), kind: t.state === 'running' ? 'live' : 'plan', again: false }];
  });
}

/** The sizes a person steps through. */
export const STEPS: Record<NeedKey, readonly number[]> = {
  cores: [1, 2, 4, 8, 12, 16, 24, 32, 48, 64, 96],
  memoryGb: [2, 4, 8, 16, 24, 32, 48, 64, 128, 256, 512],
  graphicsGb: [0, 8, 12, 16, 24, 48, 96, 192],
  minutes: [30, 60, 90, 120, 180, 240, 360, 480, 720, 1440, 2880],
};

export interface Needs {
  cores: number;
  memoryGb: number;
  graphicsGb: number;
  minutes: number;
}
export type NeedKey = keyof Needs;

export const stepUp = (key: NeedKey, value: number): number | undefined => STEPS[key].find(step => step > value);
export const stepDown = (key: NeedKey, value: number): number | undefined => STEPS[key].filter(step => step < value).at(-1);

export const needsOf = (need: Need | undefined): Needs => ({
  cores: need?.cores ?? 0,
  memoryGb: Number(need?.memoryBytes ?? 0n) / GB,
  graphicsGb: Number(need?.gpuMemoryBytes ?? 0n) / GB,
  minutes: need?.expected ? Math.round(toMs(need.expected) / 60_000) : 0,
});

export const gbToBytes = (gb: number): bigint => BigInt(Math.round(gb * GB));

export const needFrom = (needs: Needs, basis: NeedBasis, runs = 0): Need => create(NeedSchema, {
  cores: needs.cores,
  memoryBytes: gbToBytes(needs.memoryGb),
  gpuMemoryBytes: gbToBytes(needs.graphicsGb),
  expected: needs.minutes > 0 ? { seconds: BigInt(needs.minutes * 60), nanos: 0 } : undefined,
  basis,
  runs,
});

