import { needsConversationCheck, UnverifiedConversation } from '@/services/conversationAccess'
import { dispatchMemberTurn, prepareMemberTurn } from '@/components/chat/memberTurn'
import { memberMessage } from '@/components/chat/memberMessage'
import { memberActivity, type MemberActivity } from '@/components/chat/memberActivity'
import { conversationIdentityKey, type PendingTurn, type ThreadMetadata, threadNameLimit, type SessionStorage } from '@/components/chat/conversationSession'
import { maxWorldConversations, worldStorage } from './conversationStorage'
import { continueRun, createMemberConversation, getRunDetails, getRunEventPage, type RunDetails, type RunEvent } from '@/services/heartbeatService'

export interface ConversationMember { id: string; teamId?: string; name: string }
export interface Conversation extends ThreadMetadata {
  member: ConversationMember
  runId?: string
  run?: RunDetails
  firstMessage: string
  requestId: string
  lastRead: number
  after: number
  messages: RunEvent[]
  activity?: MemberActivity[]
  pendingTurn?: PendingTurn
  sending: boolean
  error?: string
  settled?: boolean
  unavailable?: boolean
}
export type ConversationSnapshot = Readonly<Record<string, Conversation>>
export const conversationKey = (member: Pick<ConversationMember, 'id' | 'teamId'>) => conversationIdentityKey({ agentId: member.id, teamId: member.teamId })
export const hasUnread = (conversation: Conversation | undefined) => conversation?.messages.some(
  message => message.data.role === 'assistant' && message.sequence > conversation.lastRead,
) ?? false

export function pendingWorldTurn(conversation?: Conversation): PendingTurn | undefined {
  return conversation?.pendingTurn
}

const api = { start: createMemberConversation, continue: continueRun, details: getRunDetails, events: getRunEventPage }

/** Browser-local pointers/read receipts; Agent Manager remains transcript authority.
 * Only an explicit send starts work. Polling is bounded, non-overlapping, and
 * stops for drained terminal runs. No model invocation on selection or reload. */
export function createWorldConversations(deps = api, storage: () => SessionStorage = () => window.localStorage) {
  const persistence = worldStorage(storage, conversationKey)
  let snapshot: ConversationSnapshot = {}
  try {
    snapshot = Object.fromEntries(persistence.read().flatMap(item => item ? [[conversationKey(item.member), item]] : []))
  } catch { /* Unavailable/invalid storage must not break the world. */ }
  const listeners = new Set<() => void>()
  const polling = new Set<string>()
  const watched = new Set(Object.keys(snapshot))
  function watch(key: string) {
    watched.delete(key)
    watched.add(key)
    const oldest = watched.values().next().value
    if (oldest && watched.size > maxWorldConversations) watched.delete(oldest)
  }
  let cursor = 0
  // Polling only changes in-memory state. Persist just the affected member
  // on a turn or read receipt, preserving other tabs' changes.
  const publish = (key: string, value: Conversation) => {
    const prior = snapshot[key]
    if (value.sending || prior?.sending || value.lastRead !== prior?.lastRead || (value.run && !prior.run)) {
      let changed = false
      try { changed = !persistence.save(prior, value) } catch { /* Storage disabled. Keep in-memory chat available. */ }
      if (changed && value.sending) throw new Error('Saved conversations changed. Reload before sending.')
    }
    if (value.sending) watch(key)
    snapshot = { ...snapshot, [key]: value }
    listeners.forEach(listener => listener())
  }
  function detach(key: string) {
    watched.delete(key)
    snapshot = Object.fromEntries(Object.entries(snapshot).filter(([id]) => id !== key))
    listeners.forEach(listener => listener())
  }
  function rejectTarget(key: string, current: Conversation) {
    publish(key, { ...current, unavailable: true, settled: true, run: undefined, sending: false,
      messages: [], activity: [], after: -1, error: undefined })
  }
  const refresh = async (key: string) => {
    const current = snapshot[key]
    if (!current?.runId || current.unavailable || current.sending || polling.has(key)) return
    polling.add(key)
    try {
      const [run, page] = await Promise.all([
        deps.details(current.runId),
        deps.events(current.runId, {
          afterSequence: current.after < 0 ? undefined : current.after, limit: 100,
          conversation: current.run ? undefined : {
            teamId: current.member.teamId, agentId: current.member.id, firstRequestId: current.requestId,
          },
        }),
      ])
      if (snapshot[key] !== current) return
      if (run.id !== current.runId || page.events.some(event => event.runId !== run.id)) {
        throw new UnverifiedConversation('Unexpected conversation run')
      }
      const messages = new Map(current.messages.map(message => [message.id, message]))
      const activity = new Map((current.activity ?? []).map(item => [item.id, item]))
      let after = current.after
      for (const event of page.events) {
        after = Math.max(after, event.sequence)
        const message = memberMessage(event)
        if (message) messages.set(message.id, message)
        const observation = memberActivity(event)
        if (observation) activity.set(observation.id, observation)
      }
      if (page.hasMore && after <= current.after) throw new Error('Conversation cursor stalled')
      publish(key, { ...current, run, after, messages: Array.from(messages.values()).slice(-200), activity: Array.from(activity.values()).slice(-200),
        error: undefined, settled: !['pending', 'starting', 'running'].includes(run.status) && !page.hasMore })
    } catch (error) {
      const live = snapshot[key]
      if (live === current && needsConversationCheck(error)) return rejectTarget(key, live)
      if (live === current) publish(key, { ...live, error: error instanceof Error ? error.message : 'Could not load replies' })
    } finally { polling.delete(key) }
  }
  return {
    getSnapshot: () => snapshot,
    subscribe: (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } },
    refresh,
    discover(members: ConversationMember[]) {
      let saved: Conversation[]
      try { saved = persistence.discover(members.filter(member => !snapshot[conversationKey(member)])) }
      catch { return }
      if (!saved.length) return
      snapshot = { ...snapshot, ...Object.fromEntries(saved.map(item => [conversationKey(item.member), item])) }
      listeners.forEach(listener => listener())
    },
    organize(key: string, changes: ThreadMetadata) {
      if ('title' in changes) {
        if ((changes.title?.length ?? 0) > threadNameLimit) return false
        changes = { ...changes, title: changes.title?.trim() || undefined }
      }
      const current = snapshot[key]
      if (!current?.run || current.unavailable || current.sending) return false
      try {
        if (!persistence.organize(current, changes)) return false
      } catch { return false }
      publish(key, { ...current, ...changes })
      return true
    },
    history: persistence.history,
    removeLocalThread(member: ConversationMember, firstRequestId: string) {
      const key = conversationKey(member)
      const current = snapshot[key]
      if (current?.sending) return false
      try { return persistence.removeLocalThread(member, firstRequestId) } catch { return false }
    },
    selectThread(member: ConversationMember, expectedRequest: string | undefined, next?: { runId: string; firstRequestId: string }) {
      const key = conversationKey(member)
      const current = snapshot[key]
      if (current?.sending || current?.requestId !== expectedRequest || pendingWorldTurn(current)) return false
      if (!persistence.select(member, current, next)) return false
      detach(key)
      if (next) this.open(member)
      return true
    },
    open(member: ConversationMember) {
      const key = conversationKey(member)
      if (snapshot[key]) watch(key)
      if (snapshot[key]?.sending) return
      try {
        const [saved] = persistence.read(member)
        const current = snapshot[key]
        if (!saved) {
          if (current) detach(key)
          return
        }
        if (current && current.runId === saved.runId && current.requestId === saved.requestId &&
            current.pendingTurn?.requestId === saved.pendingTurn?.requestId &&
            current.pendingTurn?.reviewedProfileSnapshot === saved.pendingTurn?.reviewedProfileSnapshot) {
          if (current.shelf !== saved.shelf || current.title !== saved.title) publish(key, { ...current, shelf: saved.shelf, title: saved.title })
          void refresh(key)
          return
        }
        watch(key)
        snapshot = { ...snapshot, [key]: saved }
        listeners.forEach(listener => listener())
        void refresh(key)
      } catch { /* Storage may be disabled. */ }
    },
    forget(key: string) {
      const current = snapshot[key]
      if (!current?.unavailable || current.pendingTurn) return
      if (!persistence.save(current, null)) throw new Error('The saved conversation changed. Reload to see the latest version.')
      detach(key)
    },
    async recheck(key: string) {
      const current = snapshot[key]
      if (!current?.unavailable) return
      publish(key, { ...current, unavailable: false, settled: false })
      await refresh(key)
    },
    async tick(selected?: string) {
      const keys = Array.from(watched).filter(key => !snapshot[key]?.settled && snapshot[key]?.runId)
      const batch = keys.length ? Array.from({ length: Math.min(3, keys.length) }, (_, index) => keys[(cursor + index) % keys.length]).filter((key): key is string => key !== undefined) : []
      cursor += 3
      if (selected && snapshot[selected]?.runId) batch.push(selected)
      await Promise.all([...new Set(batch)].map(refresh))
    },
    read(key: string) {
      const current = snapshot[key]
      if (current && current.after > current.lastRead) publish(key, { ...current, lastRead: current.after })
    },
    async send(member: ConversationMember, message: string, reviewedProfileSnapshot?: string) {
      const key = conversationKey(member)
      const prior = snapshot[key]
      if (prior?.sending) return
      if (prior?.runId && !prior.run?.actions?.canContinue) throw new Error('Wait for the agent to finish before sending another message.')
      const turn = prepareMemberTurn(message, pendingWorldTurn(prior), prior?.runId ? undefined : reviewedProfileSnapshot)
      const current: Conversation = prior
        ? { ...prior, pendingTurn: turn }
        : { member: { id: member.id, name: member.name, teamId: member.teamId }, requestId: turn.requestId, pendingTurn: turn, firstMessage: message, lastRead: -1, after: -1, messages: [], sending: false }
      publish(key, { ...current, sending: true, error: undefined })
      try {
        const session = current.runId ? { runId: current.runId, firstRequestId: current.requestId } : null
        const started = await dispatchMemberTurn({ agentId: member.id, teamId: member.teamId }, session, turn, deps)
        const run = started ?? (current.run ? { ...current.run, status: 'pending', actions: undefined } : undefined)
        publish(key, { ...(snapshot[key] ?? current), runId: started?.id ?? current.runId, run, pendingTurn: undefined, sending: false, settled: false })
      } catch (error) {
        if (current.runId && needsConversationCheck(error)) {
          rejectTarget(key, snapshot[key] ?? current)
          throw error
        }
        publish(key, { ...(snapshot[key] ?? current), sending: false, error: error instanceof Error ? error.message : 'Could not send message' })
        throw error
      }
    },
  }
}
export type WorldConversations = ReturnType<typeof createWorldConversations>
