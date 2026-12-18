import type { ExperienceSession, ExperienceSignalEvent } from './types.js'

export const experienceTaskIdPattern = /^[A-Za-z0-9_-]{8,80}$/
export const experienceTaskTerminalStatuses = new Set([
  'awaiting_provider', 'partial', 'succeeded', 'failed', 'cancelled', 'interrupted', 'stale',
])

export interface ExperienceTaskAttempt {
  session: ExperienceSession
  operation: string
  taskId: string
  step?: string
  startedAt: number
  startDetail: Record<string, string | number | boolean>
  finishedAt?: number
  status?: string
  finishDetail?: Record<string, string | number | boolean>
}

export interface TaskLifecycleOptions {
  taskIdPattern?: RegExp
  acceptEvent?: (session: ExperienceSession, event: ExperienceSignalEvent) => boolean
}

/** Pair valid task.start/task.finish signals once at their shared owner. */
export function reduceTaskLifecycles(
  sessions: ExperienceSession[],
  options: TaskLifecycleOptions = {},
): ExperienceTaskAttempt[] {
  const taskIdPattern = options.taskIdPattern ?? experienceTaskIdPattern
  const attempts = new Map<string, ExperienceTaskAttempt>()

  for (const session of sessions) {
    for (const event of session.events) {
      if (event.type !== 'signal' || (event.name !== 'task.start' && event.name !== 'task.finish')) continue
      const detail = event.detail ?? {}
      const taskId = typeof detail.taskId === 'string' ? detail.taskId : ''
      const operation = typeof detail.operation === 'string' ? detail.operation : ''
      if (!Number.isFinite(event.ts) || !taskIdPattern.test(taskId) || !operation ||
          (options.acceptEvent && !options.acceptEvent(session, event))) continue

      const step = typeof detail.step === 'string' ? detail.step : undefined
      const key = JSON.stringify([session.id, operation, taskId, step ?? ''])
      const attempt = attempts.get(key)
      if (event.name === 'task.start') {
        if (!attempt) {
          attempts.set(key, { session, operation, taskId, ...(step ? { step } : {}), startedAt: event.ts, startDetail: detail })
        }
        continue
      }

      const status = typeof detail.status === 'string' ? detail.status : ''
      if (!attempt || attempt.finishedAt !== undefined || !experienceTaskTerminalStatuses.has(status) || event.ts < attempt.startedAt) continue
      attempt.finishedAt = event.ts
      attempt.status = status
      attempt.finishDetail = detail
    }
  }

  return Array.from(attempts.values())
}
