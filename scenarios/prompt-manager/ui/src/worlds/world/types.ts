import type { ActorState } from '@/world/data/types'

export interface WorldActor {
  id: string
  name: string
  teamId?: string
  teamName?: string
  colors?: { body?: string; head?: string; accent?: string }
  skillCount?: number
  memberType?: 'employee' | 'contractor'
  state: ActorState
  ownerState?: string
  runId?: string
  stateSince?: number
  lastRun?: { runId: string; status: string; startedAt?: number; endedAt?: number; error?: string }
  message?: { text: string; at: number }
  failedError?: string
}
