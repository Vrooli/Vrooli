import type { RunDetails } from '@/services/heartbeatService'

export function formatRunDuration(
  run: Pick<RunDetails, 'startedAt' | 'endedAt' | 'status'>,
  now = Date.now(),
): string | null {
  if (!run.startedAt || (!run.endedAt && run.status !== 'running')) return null
  const end = run.endedAt ? Date.parse(run.endedAt) : now
  const elapsed = end - Date.parse(run.startedAt)
  if (!Number.isFinite(elapsed) || elapsed < 0) return null
  const seconds = Math.floor(elapsed / 1000)
  const minutes = Math.floor(seconds / 60)
  const hours = Math.floor(minutes / 60)
  if (hours) return `${hours}h ${minutes % 60}m ${seconds % 60}s`
  if (minutes) return `${minutes}m ${seconds % 60}s`
  return `${seconds}s`
}
