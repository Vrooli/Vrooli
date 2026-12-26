import type { ExperienceSession } from './types.js'
import { reduceTaskLifecycles } from './taskLifecycle.js'

export const selectionIdPattern = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i

export function traceSelection(sessions: ExperienceSession[], selectionId: string, operation: string) {
  return reduceTaskLifecycles(sessions, {
    taskIdPattern: selectionIdPattern,
    acceptEvent: (_session, event) => event.detail?.selectionId === selectionId && event.detail.operation === operation,
  }).map((attempt) => {
    const durationMs = attempt.finishedAt === undefined ? null : attempt.finishedAt - attempt.startedAt
    const actionToRequestMs = attempt.startDetail.actionToRequestMs
    const backendValue = attempt.finishDetail?.backendDurationMs
    const backendDurationMs = typeof backendValue === 'number' ? backendValue : null
    const failure = attempt.finishDetail?.failure
    const status = attempt.status

    return {
      startedAt: attempt.startedAt,
      durationMs,
      status: status ?? 'incomplete',
      ...(attempt.step === undefined ? {} : { step: attempt.step }),
      ...(operation === 'queue-admission' && status === 'failed' &&
        (failure === 'outcome_unknown' || failure === 'overlap') ? { failure } : {}),
      source: attempt.session.automation === true ? 'automated' : attempt.session.automation === false ? 'non-automated' : 'unknown',
      build: attempt.session.build ?? null,
      ...(typeof actionToRequestMs === 'number' && Number.isSafeInteger(actionToRequestMs) && actionToRequestMs >= 0 && actionToRequestMs <= 300_000
        ? { actionToRequestMs } : {}),
      ...(!attempt.step && status === 'succeeded' && backendDurationMs !== null && Number.isSafeInteger(backendDurationMs) &&
        backendDurationMs >= 0 && durationMs !== null && backendDurationMs <= durationMs ? {
        backendDurationMs,
        outsideBackendMs: durationMs - backendDurationMs,
      } : {}),
    }
  }).sort((a, b) => a.startedAt - b.startedAt)
}
