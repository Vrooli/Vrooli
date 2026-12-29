import { useEffect, useReducer } from 'react'
import { formatRunDuration } from '@/lib/runDuration'
import type { RunDetails } from '@/services/heartbeatService'

export function useRunDuration(run?: RunDetails) {
  const [, tick] = useReducer((value: number) => value + 1, 0)
  const live = run?.status === 'running' && !run.endedAt && Number.isFinite(Date.parse(run.startedAt ?? ''))
  useEffect(() => {
    if (!live) return
    const timer = setInterval(tick, 1000)
    return () => clearInterval(timer)
  }, [live])
  return run ? formatRunDuration(run) : null
}
