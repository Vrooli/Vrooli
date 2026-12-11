import { expect, it } from 'vitest'
import { summarizeTasks } from './report.js'
import type { ExperienceSession } from './types.js'

it('counts partial outcomes and ignores invalid or orphan finishes', () => {
  const session: ExperienceSession = {
    id: 'session-12345678',
    scenario: 'test-scenario',
    startedAt: 100,
    endedAt: 220,
    events: [
      {
        type: 'signal', name: 'task.start', ts: 100, seq: 1,
        detail: { operation: 'staged-message', taskId: 'task-12345678' },
      },
      {
        type: 'signal', name: 'task.finish', ts: 220, seq: 2,
        detail: {
          operation: 'staged-message', taskId: 'task-12345678', jobId: 'job-12345678',
          status: 'partial', backendDurationMs: 80,
        },
      },
      {
        type: 'signal', name: 'task.start', ts: 110, seq: 3,
        detail: { operation: 'staged-message', taskId: 'task-87654321' },
      },
      {
        type: 'signal', name: 'task.finish', ts: 150, seq: 4,
        detail: { operation: 'staged-message', taskId: 'task-87654321', status: 'completed' },
      },
      {
        type: 'signal', name: 'task.finish', ts: 180, seq: 5,
        detail: { operation: 'staged-message', taskId: 'task-11112222', status: 'partial' },
      },
    ],
  }

  expect(summarizeTasks([session], ['staged-message'])).toEqual([{
    operation: 'staged-message',
    starts: 2,
    linkedJobs: 1,
    finished: 1,
    medianDurationMs: 120,
    totalDurationMs: 120,
    backendMeasured: 1,
    medianBackendDurationMs: 80,
    medianUiOverheadMs: 40,
    outcomes: [{ status: 'partial', count: 1 }],
  }])
})
