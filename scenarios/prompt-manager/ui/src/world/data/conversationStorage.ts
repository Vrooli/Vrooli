import { z } from 'zod'
import {
  clearConversationSession, clearPendingStart, createConversationSession, readPointer, samePointer,
  previousSessions, removePreviousSession, selectSession, writeConversationSession, writePendingStart, type Pointer, type ThreadMetadata, type SessionStorage,
} from '@/components/chat/conversationSession'
import type { Conversation, ConversationMember } from './conversations'

export const indexKey = 'prompt-manager.world.conversations.v1'
export const maxWorldConversations = 24
export const conversationIndex = z.array(z.object({
  member: z.object({ id: z.string().min(1), teamId: z.string().optional(), name: z.string() }),
  requestId: z.string().min(1), lastRead: z.number().int().min(-1),
  // Only old world entries contain message or run state.
  firstMessage: z.string().max(16000).optional(), runId: z.string().optional(),
  pendingTurn: z.object({ requestId: z.uuid(), message: z.string().min(1).max(16000) }).optional(),
})).max(maxWorldConversations)
type Entry = z.infer<typeof conversationIndex>[number]

const identity = (member: ConversationMember) => ({ agentId: member.id, teamId: member.teamId })
function pointer(item?: Conversation | Entry): Pointer {
  if (!item) return { session: null, pending: null }
  if (!item.runId) return { session: null, pending: 'sending' in item ? item.pendingTurn : { requestId: item.requestId, message: item.firstMessage ?? '' } }
  const session = createConversationSession(identity(item.member), item.runId, item.requestId)
  return { session: { ...session, firstMessage: item.firstMessage, pendingTurn: item.pendingTurn }, pending: item.pendingTurn }
}

function restore(store: SessionStorage, member: ConversationMember, entry?: Entry): Conversation | undefined {
  const saved = entry?.firstMessage !== undefined ? pointer(entry) : readPointer(identity(member), store)
  const { session, pending } = saved
  const requestId = session?.firstRequestId ?? pending?.requestId
  if (!requestId) return
  return {
    member, requestId, title: session?.title, shelf: session?.shelf, runId: session?.runId, pendingTurn: pending ?? undefined,
    firstMessage: session ? session.firstMessage ?? '' : pending?.message ?? '',
    lastRead: entry?.requestId === requestId ? entry.lastRead : -1, after: -1, messages: [], sending: false,
  }
}

export function worldStorage(storage: () => SessionStorage, keyOf: (member: ConversationMember) => string) {
  const entries = (store: SessionStorage) => conversationIndex.parse(JSON.parse(store.getItem(indexKey) ?? '[]'))
  function read(member?: ConversationMember) {
    const store = storage()
    const saved = entries(store)
    if (member) return [restore(store, member, saved.find(item => keyOf(item.member) === keyOf(member)))]
    return saved.map(item => restore(store, item.member, item))
  }

  function save(prior: Conversation | undefined, value: Conversation | null) {
    const member = value?.member ?? prior?.member
    if (!member) return false
    const store = storage()
    const saved = entries(store)
    const key = keyOf(member)
    const entry = saved.find(item => keyOf(item.member) === key)
    const next = saved.filter(item => keyOf(item.member) !== key)
    const target = identity(member)
    const shared = readPointer(target, store)
    const legacy = entry?.firstMessage !== undefined
    if (!samePointer(legacy ? pointer(entry) : shared, pointer(prior))) return false
    // Bound the background watch list, never the user's sessions. A legacy
    // entry still owns its transcript pointer until verification succeeds.
    if (value && next.length >= maxWorldConversations) {
      const oldest = next.findIndex(item => item.firstMessage === undefined)
      if (oldest >= 0) next.splice(oldest, 1)
    }

    const receipt = value && { member, requestId: value.requestId,
      lastRead: Math.max(entry?.requestId === value.requestId ? entry.lastRead : -1, value.lastRead) }
    // Keep divergent historical threads intact. Promote an old accepted run
    // only after the API verifies it. Unconfirmed starts move on acceptance.
    const conflict = legacy && (shared.session || shared.pending) && !samePointer(shared, pointer(entry))
    if (legacy && (conflict || !value?.run)) {
      if (value && receipt) next.push({ ...receipt, runId: value.runId, firstMessage: value.firstMessage, pendingTurn: value.pendingTurn })
    } else if (value && receipt) {
      const desired = pointer(value)
      if (!samePointer(shared, desired)) {
        if (desired.session) {
          // Metadata can change in another tab while this turn is in flight.
          const sameRun = shared.session?.runId === desired.session.runId && shared.session.firstRequestId === desired.session.firstRequestId
          writeConversationSession({ ...desired.session, title: sameRun ? shared.session?.title : undefined, shelf: sameRun ? shared.session?.shelf : undefined }, store)
          if (!shared.session) clearPendingStart(target, store)
        } else if (desired.pending) writePendingStart(target, desired.pending, store)
      }
      if (next.length < maxWorldConversations) next.push(receipt)
    } else {
      clearConversationSession(target, store)
    }
    store.setItem(indexKey, JSON.stringify(next))
    return true
  }
  function organize(value: Conversation, changes: ThreadMetadata) {
    const store = storage()
    const shared = readPointer(identity(value.member), store)
    if (!shared.session || !samePointer(shared, pointer(value))) return false
    writeConversationSession({ ...shared.session, ...changes }, store)
    return true
  }

  // The watch list limits polling, never the directory. Discover pointers
  // only when browsing, without loading transcripts or promoting old entries.
  function discover(members: ConversationMember[]) {
    const store = storage()
    const saved = new Map(entries(store).map(entry => [keyOf(entry.member), entry]))
    return members.flatMap(member => {
      const value = restore(store, member, saved.get(keyOf(member)))
      return value ? [value] : []
    })
  }
  function history(member: ConversationMember) {
    return previousSessions(identity(member), storage())
  }
  function select(member: ConversationMember, prior: Conversation | undefined, next?: { runId: string; firstRequestId: string }) {
    const store = storage()
    if (entries(store).some(entry => keyOf(entry.member) === keyOf(member) && entry.firstMessage !== undefined)) return false
    const target = identity(member)
    return selectSession(target, pointer(prior), next ? createConversationSession(target, next.runId, next.firstRequestId) : null, store)
  }
  function removeLocalThread(member: ConversationMember, firstRequestId: string) {
    const store = storage()
    return removePreviousSession(identity(member), firstRequestId, store)
  }
  return { read, save, discover, organize, history, select, removeLocalThread }
}
