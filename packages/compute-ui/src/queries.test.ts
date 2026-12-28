import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { TaskSchema, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { describe, expect, it } from 'vitest';
import { turningWatch } from './queries.js';

const NOW = new Date('2026-12-26T12:00:00Z');
const at = (seconds: number) => timestampFromDate(new Date(NOW.getTime() + seconds * 1000));

describe('looking more often at tasks', () => {
  it.each([
    ['planned to start right now', { state: TaskState.PLANNED, startsAt: at(0) }, true],
    ['started a few seconds ago', { state: TaskState.RUNNING, startedAt: at(-5) }, true],
    ['long at work and about to be done', { state: TaskState.RUNNING, startedAt: at(-7200), endsAt: at(20) }, true],
    ['run again as soon as it can', { state: TaskState.PLANNED, createdAt: at(-86_400) }, true],
    ['run again, and on its way to its computer', { state: TaskState.WAITING_FOR_COMPUTER, createdAt: at(-86_400) }, true],
    ['just planned, for when there is room', { state: TaskState.PLANNED, createdAt: at(-3), hold: 'busy_ahead' }, true],
    ['waiting for room for an hour', { state: TaskState.PLANNED, createdAt: at(-3600), hold: 'no_room' }, false],
    ['waiting for a computer that is away', { state: TaskState.WAITING_FOR_COMPUTER, createdAt: at(-3600), stale: true }, false],
    ['planned for tonight', { state: TaskState.PLANNED, startsAt: at(36_000) }, false],
    ['in the middle of a long run', { state: TaskState.RUNNING, startedAt: at(-3600), endsAt: at(3600) }, false],
    ['an hour over its time', { state: TaskState.RUNNING, startedAt: at(-7200), endsAt: at(-3600) }, false],
    ['finished a moment ago', { state: TaskState.DONE, startedAt: at(-10), endsAt: at(-2) }, false],
  ])('%s', (_, task, often) => {
    expect(turningWatch()([create(TaskSchema, task)], NOW)).toBe(often);
  });

  it('stops after five minutes when a task that could start does not, and begins anew when it is run again', () => {
    const watch = turningWatch();
    const later = (minutes: number) => new Date(NOW.getTime() + minutes * 60_000);
    const due = create(TaskSchema, { id: 'one', state: TaskState.WAITING_FOR_COMPUTER, createdAt: at(-86_400) });
    const done = create(TaskSchema, { id: 'one', state: TaskState.DONE, createdAt: at(-86_400) });
    expect(watch([due], NOW)).toBe(true);
    expect(watch([due], later(4))).toBe(true);
    expect(watch([due], later(6))).toBe(false);
    expect(watch([done], later(7))).toBe(false);
    expect(watch([due], later(8))).toBe(true);
  });
});
