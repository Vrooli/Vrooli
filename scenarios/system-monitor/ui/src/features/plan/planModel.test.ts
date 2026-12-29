import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { createFormat, gbToBytes, wordsFor } from '@vrooli/compute-ui';
import { ComputerSchema } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { TaskSchema, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { describe, expect, it } from 'vitest';
import { freeUntil, plannedUse, sameTimeLater } from './planModel';

const at = (iso: string) => new Date(iso);
const clockIn = (timeZone: string) => createFormat({ locale: 'en-US', timeZone, now: () => at('2026-06-18T18:20:00Z'), words: wordsFor('en') });

describe('the same time on another day', () => {
  it.each([
    ['an ordinary week', 'America/New_York', '2026-06-18T17:00:00Z', 1, '2026-06-19T17:00:00Z'],
    ['the clocks going back', 'America/New_York', '2026-10-31T17:00:00Z', 1, '2026-11-01T18:00:00Z'],
    ['the clocks going forward', 'America/New_York', '2026-03-07T18:00:00Z', 1, '2026-03-08T17:00:00Z'],
    ['a half-hour change', 'Australia/Lord_Howe', '2026-04-04T02:00:00Z', 1, '2026-04-05T02:30:00Z'],
    ['a place that never changes', 'Asia/Tokyo', '2026-10-31T04:00:00Z', 6, '2026-11-06T04:00:00Z'],
  ])('keeps the time on the wall across %s', (_, zone, from, days, expected) => {
    expect(sameTimeLater(at(from), days, clockIn(zone)).toISOString()).toBe(at(expected).toISOString());
  });
});

const computer = (values: object = {}) => create(ComputerSchema, { id: 'box', hardware: { gpuMemoryBytes: gbToBytes(24) }, ...values });
const task = (startsAt: string, graphicsGb: number, values: object = {}) => create(TaskSchema, {
  id: startsAt, computerId: 'box', state: TaskState.PLANNED, startsAt: timestampFromDate(at(startsAt)),
  spec: { need: { cores: 4, gpuMemoryBytes: gbToBytes(graphicsGb), expected: { seconds: 7200n } } }, ...values,
});
const NOW = at('2026-06-18T18:00:00Z');

describe('how long a computer stays free', () => {
  it('is until the next task that needs the graphics card', () => {
    const tasks = [task('2026-06-18T20:00:00Z', 4), task('2026-06-18T22:00:00Z', 20)];
    expect(freeUntil(computer(), tasks, NOW, gbToBytes(8))).toEqual(at('2026-06-18T22:00:00Z'));
  });

  it('is until the computer ends, if that comes first', () => {
    const ending = computer({ rental: { latestEndAt: timestampFromDate(at('2026-06-18T21:00:00Z')) } });
    expect(freeUntil(ending, [task('2026-06-18T22:00:00Z', 20)], NOW, gbToBytes(8))).toEqual(at('2026-06-18T21:00:00Z'));
  });

  it('counts the later rounds of a repeating task', () => {
    const daily = task('2026-06-18T17:00:00Z', 20, { nextRounds: [timestampFromDate(at('2026-06-19T17:00:00Z'))] });
    expect(freeUntil(computer(), [daily], NOW, gbToBytes(8))).toEqual(at('2026-06-19T17:00:00Z'));
  });

  it('has no end when nothing known is in the way', () => {
    expect(freeUntil(computer(), [], NOW, gbToBytes(8))).toBeUndefined();
  });
});

describe('what planned tasks will take', () => {
  const tasks = [task('2026-06-18T20:00:00Z', 12), task('2026-06-18T21:00:00Z', 4)];
  it('adds up those that run at that moment, and only those', () => {
    expect(plannedUse(tasks, 'vram', at('2026-06-18T19:59:00Z'))).toBe(0);
    expect(plannedUse(tasks, 'vram', at('2026-06-18T21:30:00Z'))).toBe(Number(gbToBytes(16)));
    expect(plannedUse(tasks, 'cpu', at('2026-06-18T20:30:00Z'))).toBe(4000);
    expect(plannedUse(tasks, 'vram', at('2026-06-18T23:00:00Z'))).toBe(0);
  });

  it('leaves out a task that is over', () => {
    expect(plannedUse([task('2026-06-18T20:00:00Z', 12, { state: TaskState.DONE })], 'vram', at('2026-06-18T20:30:00Z'))).toBe(0);
  });
});
