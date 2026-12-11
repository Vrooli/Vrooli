import { expect, it } from 'vitest'
import { traceSelection } from './trace.js'
import type { ExperienceSession, ExperienceSignalEvent } from './types.js'

it('projects exact selection attempts without exporting raw event details', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const otherSelection = 'f188e109-e809-4e77-b899-7b5dfad033cd'
  const task = 'ae3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  const retry = 'be3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  function signal(ts: number, name: string, taskId: string, selection: string, status?: string, failure?: string): ExperienceSignalEvent {
    return {
      type: 'signal', ts, seq: ts, name,
      detail: {
        operation: 'queue-admission', taskId, selectionId: selection,
        ...(status === undefined ? {} : { status }),
        ...(failure === undefined ? {} : { failure }),
        text: 'private',
      },
    }
  }
  const sessions = [{
    id: 'session-private', scenario: 'git-control-tower', build: 'fixture', automation: true,
    startedAt: 1, endedAt: 6,
    events: [
      signal(1, 'task.finish', task, selectionId, 'succeeded'),
      signal(2, 'task.start', task, selectionId),
      signal(3, 'task.finish', task, otherSelection, 'succeeded'),
      signal(4, 'task.finish', task, selectionId, 'failed', 'outcome_unknown'),
      signal(5, 'task.finish', task, selectionId, 'succeeded'),
      signal(6, 'task.start', retry, selectionId),
    ],
  }]
  expect(traceSelection(sessions, selectionId, 'queue-admission')).toEqual([
    { startedAt: 2, durationMs: 2, source: 'automated', status: 'failed', failure: 'outcome_unknown', build: 'fixture' },
    { startedAt: 6, durationMs: null, source: 'automated', status: 'incomplete', build: 'fixture' },
  ])
})

it('attributes server time only within the matching successful browser attempt', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const attempts = [
    { taskId: 'ae3f7f9a-2554-4f8a-a869-c84a65fde2fe', ts: 100, duration: 257, backend: 145, actionToRequestMs: 12 },
    { taskId: 'be3f7f9a-2554-4f8a-a869-c84a65fde2fe', ts: 500, duration: 254, backend: 300, actionToRequestMs: -5 },
  ]
  const events: ExperienceSignalEvent[] = attempts.flatMap(({ taskId, ts, duration, backend, actionToRequestMs }) => {
    const start: ExperienceSignalEvent = {
      type: 'signal', name: 'task.start', ts, seq: ts,
      detail: { taskId, selectionId, operation: 'queue-admission', actionToRequestMs },
    }
    const finish: ExperienceSignalEvent = {
      type: 'signal', name: 'task.finish', ts: ts + duration, seq: ts + 1,
      detail: { taskId, selectionId, operation: 'queue-admission', status: 'succeeded', failure: 'private/path.txt', backendDurationMs: backend },
    }
    return [start, finish]
  })
  const projected = traceSelection([{
    id: 'fixture-session', scenario: 'git-control-tower', startedAt: 100, endedAt: 754, events,
  }], selectionId, 'queue-admission')
  expect(projected[0]).toMatchObject({ durationMs: 257, backendDurationMs: 145, outsideBackendMs: 112, actionToRequestMs: 12 })
  expect(projected[1]).not.toHaveProperty('failure')
  expect(projected[1]).not.toHaveProperty('outsideBackendMs')
  expect(projected[1]).not.toHaveProperty('actionToRequestMs')
})

it('pairs receipt lookup start and finish without exposing foreign metadata', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const taskId = 'be3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  const event = (ts: number, name: string, detail: ExperienceSignalEvent['detail']): ExperienceSignalEvent => ({
    type: 'signal', ts, seq: ts, name, detail: { taskId, selectionId, operation: 'queue-admission', ...detail },
  })
  const attempts = traceSelection([{
    id: 'fixture-session', scenario: 'git-control-tower', startedAt: 100, endedAt: 140, events: [
      event(100, 'task.start', { step: 'receipt_lookup' }),
      event(110, 'task.finish', { status: 'succeeded', step: 'submitted_elsewhere' }),
      event(140, 'task.finish', { status: 'succeeded', step: 'receipt_lookup', backendDurationMs: 20, text: 'private' }),
    ],
  }], selectionId, 'queue-admission')
  expect(attempts).toEqual([{
    startedAt: 100, durationMs: 40, status: 'succeeded', step: 'receipt_lookup', source: 'unknown', build: null,
  }])
})

it('uses shared terminal statuses and keeps task steps as separate attempts', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const taskId = 'ae3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  const event = (ts: number, name: string, detail: ExperienceSignalEvent['detail']): ExperienceSignalEvent => ({
    type: 'signal', ts, seq: ts, name, detail: { taskId, selectionId, operation: 'queue-admission', ...detail },
  })
  const attempts = traceSelection([{
    id: 'fixture-session', scenario: 'git-control-tower', startedAt: 100, endedAt: 150, events: [
      event(100, 'task.start', {}),
      event(110, 'task.start', {}),
      event(120, 'task.finish', { status: 'partial' }),
      event(130, 'task.finish', { status: 'succeeded' }),
      event(140, 'task.start', { step: 'receipt_lookup' }),
      event(150, 'task.finish', { status: 'succeeded', step: 'receipt_lookup' }),
    ],
  }], selectionId, 'queue-admission')

  expect(attempts.map(({ startedAt, durationMs, status, step }) => ({ startedAt, durationMs, status, step }))).toEqual([
    { startedAt: 100, durationMs: 20, status: 'partial', step: undefined },
    { startedAt: 140, durationMs: 10, status: 'succeeded', step: 'receipt_lookup' },
  ])
})

it('labels an automation-negative session as non-automated, not as a confirmed human', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const taskId = 'ae3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  const sessions: ExperienceSession[] = [{
    id: 'fixture-session', scenario: 'test-scenario', automation: false, startedAt: 1, endedAt: 2,
    events: [
      { type: 'signal' as const, name: 'task.start', ts: 1, seq: 1, detail: { operation: 'save', taskId, selectionId } },
      { type: 'signal' as const, name: 'task.finish', ts: 2, seq: 2, detail: { operation: 'save', taskId, selectionId, status: 'succeeded' } },
    ],
  }]

  expect(traceSelection(sessions, selectionId, 'save')[0]?.source).toBe('non-automated')
})

it('does not pair task signals across session boundaries', () => {
  const selectionId = 'f088e109-e809-4e77-b899-7b5dfad033cd'
  const taskId = 'ae3f7f9a-2554-4f8a-a869-c84a65fde2fe'
  const event = (ts: number, name: string, status?: string): ExperienceSignalEvent => ({
    type: 'signal', name, ts, seq: ts,
    detail: { operation: 'save', taskId, selectionId, ...(status ? { status } : {}) },
  })
  const sessions = [
    { id: 'session-one', scenario: 'test-scenario', startedAt: 1, endedAt: 2, events: [event(1, 'task.start')] },
    { id: 'session-two', scenario: 'test-scenario', startedAt: 3, endedAt: 4, events: [event(4, 'task.finish', 'succeeded')] },
  ]

  expect(traceSelection(sessions, selectionId, 'save').map(({ status, durationMs }) => ({ status, durationMs }))).toEqual([
    { status: 'incomplete', durationMs: null },
  ])
})
