import type { ActorState, RunningAgent } from '@/world/data/types'
import { STATE_LABEL } from './format'

const labels: Record<string,string> = {
  paused:'Paused', needs_review:'Needs review', approval_pending:'Awaiting approval',
  owner_unreachable:'Status unknown', watcher_unavailable:'Updates unavailable',
  dispatch_uncertain:'Launch unconfirmed', dispatch_canceled_before_send:'Launch canceled',
  admission_deferred:'Deferred', preparation_interrupted:'Preparation interrupted',
}

export interface ObservedActor {
  id: string
  name: string
  teamId?: string
  state: ActorState
  ownerState?: string
  runId?: string
  stateSince?: number
  message?: { text: string; at: number }
  lastRun?: { runId: string; status: string; startedAt?: number; endedAt?: number; error?: string }
  failedError?: string
}

export interface ObservedFeed {
  runs?: readonly RunningAgent[]
  mode: string
  lastError?: string | null
}

export function workLabel(state?: string) {
  return state ? labels[state] ?? 'Status unknown' : 'Running'
}

export function actorLabel(actor: Pick<ObservedActor, 'ownerState' | 'state'>) {
  return actor.ownerState ? workLabel(actor.ownerState) : STATE_LABEL[actor.state]
}

export function observedActors<T extends ObservedActor>(actors: T[], feed: ObservedFeed, team: string | null): T[] {
  if (!feed.runs) return actors
  const owners = new Map<string, RunningAgent>()
  for (const run of feed.runs) {
    if (team && team !== run.teamId) continue
    const previous = owners.get(run.agentId)
    if (!previous || (previous.state && !run.state) ||
      (Boolean(previous.state) === Boolean(run.state) && run.runId < previous.runId)) owners.set(run.agentId, run)
  }
  return actors.map(actor => {
    const owner = owners.get(actor.id)
    if (!owner) {
      if (actor.runId) return { ...actor, runId: undefined, state: 'idle' as const }
      return actor
    }
    const state = feed.lastError || feed.mode === 'stopped' ? 'owner_unreachable' : owner.state
    return { ...actor, teamId: owner.teamId, ownerState: state, stateSince: owner.startedAt, runId: state ? undefined : owner.runId,
      state: state ? 'idle' as const : 'working' as const }
  })
}
