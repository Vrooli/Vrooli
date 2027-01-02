import { conversationIdentityKey, inspectOldSession, readPointer, type SessionStorage } from '../chat/conversationSession'
import { conversationIndex, indexKey } from '@/world/data/conversationStorage'
import { verifySavedTarget } from '@/services/heartbeatService'

type Target = { agentId: string; teamId?: string; runId: string; firstRequestId: string }

// Never copy old text, dispatch a turn or read events. A destination check
// cannot establish the operator who owned an unscoped browser record.
export async function checkOldChats(source: Storage, current: SessionStorage, signal: AbortSignal) {
  const result = { matched: 0, conflicts: 0, pending: 0, unresolved: 0 }
  const members = new Map<string, Map<string, Target>>()
  const add = (target: Target) => {
    const key = conversationIdentityKey(target)
    const runs = members.get(key) ?? new Map<string, Target>()
    runs.set(JSON.stringify([target.runId, target.firstRequestId]), target)
    members.set(key, runs)
  }
  for (let i = 0; i < source.length; i++) {
    const key = source.key(i)
    if (!key?.startsWith('prompt-manager.conversation')) continue
    const value = inspectOldSession(key, source.getItem(key))
    if (value === 'pending') result.pending++
    else if (value === 'invalid') result.unresolved++
    else if (value) {
      if (value.pendingTurn) result.pending++
      add({ agentId: value.agentId, teamId: value.teamId, runId: value.runId, firstRequestId: value.firstRequestId })
    }
  }
  try {
    for (const entry of conversationIndex.parse(JSON.parse(source.getItem(indexKey) ?? '[]'))) {
      if (entry.firstMessage === undefined) continue // watch receipt only
      if (entry.pendingTurn || !entry.runId) result.pending++
      if (entry.runId) add({ agentId: entry.member.id, teamId: entry.member.teamId, runId: entry.runId, firstRequestId: entry.requestId })
    }
  } catch {
    result.unresolved++
  }
  for (const runs of members.values()) {
    signal.throwIfAborted()
    const [target] = runs.values()
    if (!target) continue
    const active = readPointer(target, current)
    if (runs.size > 1 || (active.session ? active.session.runId !== target.runId ||
        active.session.firstRequestId !== target.firstRequestId : active.pending)) {
      result.conflicts++
      continue
    }
    try {
      await verifySavedTarget(target.runId, target, signal)
      result.matched++
    } catch {
      signal.throwIfAborted()
      result.unresolved++
    }
  }
  return result
}
