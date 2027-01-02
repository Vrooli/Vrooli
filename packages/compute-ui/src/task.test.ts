import { create } from '@bufbuild/protobuf';
import { TaskSchema, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { describe, expect, it } from 'vitest';
import { createFormat } from './format.js';
import { taskStatus } from './task.js';
import { en } from './words/en.js';

const now = new Date('2026-12-26T12:00:00Z');
const say = { f: createFormat({ locale: 'en-US', timeZone: 'UTC', now: () => now, words: en }), w: en, now };
const { WAITING_FOR_COMPUTER, PLANNED } = TaskState;

describe('what a task that has not started waits for', () => {
  it.each([
    ['our setting says no', { state: WAITING_FOR_COMPUTER, hold: 'permission' }, en.task.cannotStart('Attic')],
    ['our setting says no, and it is off as well', { state: WAITING_FOR_COMPUTER, hold: 'permission', stale: true }, en.task.cannotStart('Attic')],
    ['the computer turned it down', { state: WAITING_FOR_COMPUTER, hold: 'error' }, en.task.cannotStart('Attic')],
    ['the computer turned it down and went silent', { state: WAITING_FOR_COMPUTER, hold: 'error', stale: true }, en.task.waitingFor('Attic')],
    ['agents may not run there', { state: PLANNED, hold: 'permission' }, en.task.cannotStart('Attic')],
    ['agents may not run there, and it went silent', { state: PLANNED, hold: 'permission', stale: true }, en.task.waitingFor('Attic')],
    ['the computer is away', { state: WAITING_FOR_COMPUTER }, en.task.waitingFor('Attic')],
  ])('%s', (_, task, text) => {
    expect(taskStatus(create(TaskSchema, { ...task, computerName: 'Attic' }), undefined, say)).toEqual({ dot: 'wait', text });
  });
});
