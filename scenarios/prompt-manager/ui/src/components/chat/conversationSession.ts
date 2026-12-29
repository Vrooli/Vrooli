/**
 * Durable conversation session identity.
 *
 * A conversation belongs to one immutable identity: a base agent, or an agent
 * acting as a member of one specific team. The same agent may hold several
 * memberships, so the identity key includes the team. Switching identity selects
 * or starts a different session; it never mutates a live conversation's identity
 * or replays another context's history.
 *
 * The module is storage-injected so it can be exercised without a browser, and
 * the default storage is localStorage. World and detail share one pointer per membership.
 */

export interface ConversationIdentity {
  agentId: string
  teamId?: string
}

export interface PendingTurn {
  reviewedProfileSnapshot?: string
  requestId: string
  message: string
}

/**
 * A first turn that has been dispatched but whose accepted run is not yet
 * recorded. The server derives the conversation task id from `requestId`, so
 * persisting it before the request lets a reload/retry reuse the same identity
 * instead of starting a second conversation when the first response was lost.
 */
export type PendingStart = PendingTurn

export type ChatShelf = 'pinned' | 'archived'

export const threadNameLimit = 80
export interface ThreadMetadata {
  title?: string
  shelf?: ChatShelf
}

export interface ConversationSession extends ThreadMetadata {
  key: string
  agentId: string
  teamId?: string
  runId: string
  firstRequestId: string
  firstMessage?: string
  pendingTurn?: PendingTurn
  updatedAt: string
}

export interface SessionStorage {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem(key: string): void
}

const STORAGE_PREFIX = 'prompt-manager.conversation.'

/** Stable key for an identity. A missing/blank team is the base-agent context. */
export function conversationIdentityKey(identity: ConversationIdentity): string {
  return JSON.stringify([identity.teamId?.trim() ?? '', identity.agentId.trim()])
}

// Legacy addresses can collide. Only recover records with matching ownership.
function legacyKey(identity: ConversationIdentity) {
  return `${identity.agentId.trim()}::${identity.teamId?.trim() || 'base'}`
}

function address(identity: ConversationIdentity) {
  return 'prompt-manager.conversation-v2.' + conversationIdentityKey(identity)
}

export function isSessionCompatible(
  session: Pick<ConversationSession, 'key' | 'agentId' | 'teamId'>,
  identity: ConversationIdentity,
): boolean {
  return conversationIdentityKey(session) === conversationIdentityKey(identity) &&
    (session.key === conversationIdentityKey(identity) || session.key === legacyKey(identity))
}

function resolveStorage(storage?: SessionStorage): SessionStorage | null {
  if (storage) return storage
  if (typeof window !== 'undefined') return window.localStorage
  return null
}

/**
 * Read the durable session for an identity. A malformed or mismatched record is
 * treated as absent so a corrupt or stale entry cannot leak another context.
 */
export function readConversationSession(
  identity: ConversationIdentity,
  storage?: SessionStorage,
): ConversationSession | null {
  const store = resolveStorage(storage)
  if (!store) return null
  return decodeSession(store.getItem(address(identity)) ?? store.getItem(STORAGE_PREFIX + legacyKey(identity)), identity)
}

function decodeSession(raw: string | null, identity: ConversationIdentity): ConversationSession | null {
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as ConversationSession
    if (typeof parsed.runId !== 'string' || !parsed.runId || typeof parsed.firstRequestId !== 'string' ||
        !parsed.firstRequestId || (parsed.firstMessage !== undefined && typeof parsed.firstMessage !== 'string') ||
        (parsed.pendingTurn && (typeof parsed.pendingTurn.requestId !== 'string' || typeof parsed.pendingTurn.message !== 'string')) ||
        !isSessionCompatible(parsed, identity)) {
      return null
    }
    return { agentId: parsed.agentId, teamId: parsed.teamId, runId: parsed.runId, firstRequestId: parsed.firstRequestId,
      updatedAt: parsed.updatedAt, firstMessage: parsed.firstMessage, pendingTurn: parsed.pendingTurn ? { requestId: parsed.pendingTurn.requestId, message: parsed.pendingTurn.message } : undefined,
      key: conversationIdentityKey(identity),
      title: typeof parsed.title === "string" ? parsed.title.trim().slice(0, threadNameLimit) || undefined : undefined,
      shelf: parsed.shelf === 'archived' || parsed.shelf === 'pinned' ? parsed.shelf : undefined }
  } catch {
    return null
  }
}

/** Persist a session under its own identity key. */
export function writeConversationSession(
  session: ConversationSession,
  storage?: SessionStorage,
): void {
  const store = resolveStorage(storage)
  if (!store) return
  saveSelection(store, session, session, previousSessions(session, store))
  removeLegacySession(store, session)
}

function removeLegacySession(store: SessionStorage, identity: ConversationIdentity) {
  const key = STORAGE_PREFIX + legacyKey(identity)
  if (decodeSession(store.getItem(key), identity)) store.removeItem(key)
}

/** Forget the session for an identity (for example after an explicit end). */
export function clearConversationSession(
  identity: ConversationIdentity,
  storage?: SessionStorage,
): void {
  const store = resolveStorage(storage)
  if (!store) return
  saveSelection(store, identity, null, previousSessions(identity, store))
  removeLegacySession(store, identity)
}

const PENDING_START_SUFFIX = '.pending-start'

// Legacy pending starts carry no identity fields. Never infer an owner for
// an ambiguous address. Leave those records intact for explicit recovery.
function legacyPendingAddress(identity: ConversationIdentity) {
  const team = identity.teamId?.trim()
  if (!team || team === 'base' || team.includes(':') || identity.agentId.includes(':')) return null
  return STORAGE_PREFIX + legacyKey(identity) + PENDING_START_SUFFIX
}

/** Read a dispatched-but-unconfirmed first turn for an identity. */
export function readPendingStart(
  identity: ConversationIdentity,
  storage?: SessionStorage,
): PendingStart | null {
  const store = resolveStorage(storage)
  if (!store) return null
  const legacy = legacyPendingAddress(identity)
  const raw = store.getItem(address(identity) + PENDING_START_SUFFIX) ?? (legacy ? store.getItem(legacy) : null)
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as PendingStart & { reviewedProfileKey?: unknown }
    if (typeof parsed.requestId !== 'string' || typeof parsed.message !== 'string') return null
    return {
      requestId: parsed.requestId, message: parsed.message,
      ...(typeof parsed.reviewedProfileSnapshot === 'string' ? { reviewedProfileSnapshot: parsed.reviewedProfileSnapshot } :
        typeof parsed.reviewedProfileKey === 'string' ? { reviewedProfileSnapshot: parsed.reviewedProfileKey } : {}),
    }
  } catch {
    return null
  }
}

/** Persist the first-turn identity before dispatching it. */
export function writePendingStart(
  identity: ConversationIdentity,
  pending: PendingStart,
  storage?: SessionStorage,
): void {
  const store = resolveStorage(storage)
  if (!store) return
  store.setItem(address(identity) + PENDING_START_SUFFIX, JSON.stringify(pending))
}

/** Forget the first-turn identity once the accepted run is recorded. */
export function clearPendingStart(
  identity: ConversationIdentity,
  storage?: SessionStorage,
): void {
  const store = resolveStorage(storage)
  if (!store) return
  const legacy = legacyPendingAddress(identity)
  if (legacy) {
    const raw = store.getItem(legacy)
    if (raw) {
      try {
        const record = JSON.parse(raw) as Partial<PendingStart>
        if (typeof record.message === 'string' && typeof record.requestId === 'string') store.removeItem(legacy)
      } catch { /* Preserve unrecognized legacy data. */ }
    }
  }
  store.removeItem(address(identity) + PENDING_START_SUFFIX)
}

/** Build a fresh session record for an accepted first turn. */
export function createConversationSession(
  identity: ConversationIdentity,
  runId: string,
  firstRequestId: string,
): ConversationSession {
  return {
    key: conversationIdentityKey(identity),
    agentId: identity.agentId,
    teamId: identity.teamId?.trim() || undefined,
    runId,
    firstRequestId,
    updatedAt: new Date().toISOString(),
  }
}

/**
 * Merge a patch into an existing session. Returns the updated record, or null
 * when no compatible session exists. This is how a pending turn is recorded so a
 * reload can resume the same accepted conversation instead of sending again.
 */
export function updateConversationSession(
  identity: ConversationIdentity,
  patch: Pick<ConversationSession, 'pendingTurn'>,
  storage?: SessionStorage,
): ConversationSession | null {
  const current = readConversationSession(identity, storage)
  if (!current) return null
  const next: ConversationSession = { ...current, ...patch, key: current.key, updatedAt: new Date().toISOString() }
  writeConversationSession(next, storage)
  return next
}

export function readPointer(identity: ConversationIdentity, storage?: SessionStorage) {
  const session = readConversationSession(identity, storage)
  const pending = session ? session.pendingTurn : readPendingStart(identity, storage)
  return { session, pending }
}

export type Pointer = ReturnType<typeof readPointer>

export function samePointer(a: Pointer, b: Pointer) {
  return a.session?.runId === b.session?.runId &&
    a.session?.firstRequestId === b.session?.firstRequestId &&
    a.pending?.requestId === b.pending?.requestId && a.pending?.message === b.pending?.message &&
    a.pending?.reviewedProfileSnapshot === b.pending?.reviewedProfileSnapshot
}

// Inspect the original address directly. Reading through the normal fallback
// would hide conflicts when both generations contain a different run.
export function inspectOldSession(key: string, raw: string | null) {
  if (!key.startsWith(STORAGE_PREFIX) && !key.startsWith('prompt-manager.conversation-v2.')) return
  if (key.endsWith(PENDING_START_SUFFIX)) return 'pending'
  try {
    const identity = JSON.parse(raw ?? 'null') as ConversationIdentity
    if (key !== address(identity) && key !== STORAGE_PREFIX + legacyKey(identity)) return 'invalid'
    return decodeSession(raw, identity) ?? 'invalid'
  } catch {
    return 'invalid'
  }
}


// One atomic browser record owns the current pointer and its siblings. Existing
// single-session records have no previous array and need no eager migration.
export function previousSessions(identity: ConversationIdentity, store: SessionStorage): ConversationSession[] {
  const raw = store.getItem(address(identity))
  if (!raw) return []
  const record = JSON.parse(raw) as { previous?: unknown }
  if (record.previous === undefined) return []
  if (!Array.isArray(record.previous)) throw new Error('Invalid thread history')
  return (record.previous as unknown[]).map(item => {
    const session = decodeSession(JSON.stringify(item), identity)
    if (!session || session.pendingTurn) throw new Error('Invalid thread history')
    return session
  })
}

function saveSelection(store: SessionStorage, identity: ConversationIdentity, current: ConversationSession | null, previous: ConversationSession[]) {
  if (!current && !previous.length) store.removeItem(address(identity))
  else store.setItem(address(identity), JSON.stringify(previous.length ? { ...current, previous } : current))
}

// A caller must verify a destination before selecting it. Never replace a
// pending first turn or an unresolved follow-up, even from another tab.
/** Remove one saved previous thread from this browser only. The current thread and pending turns stay intact. */
export function removePreviousSession(
  identity: ConversationIdentity,
  firstRequestId: string,
  storage?: SessionStorage,
): boolean {
  const store = resolveStorage(storage)
  if (!store) return false
  const key = address(identity)
  const raw = store.getItem(key)
  if (!raw) return false
  const record = JSON.parse(raw) as Record<string, unknown>
  if (!Array.isArray(record.previous)) return false
  const decoded = record.previous.map(item => decodeSession(JSON.stringify(item), identity))
  if (decoded.some(session => !session)) throw new Error('Invalid thread history')
  const previous = decoded as ConversationSession[]
  const next = previous.filter(session => session.firstRequestId !== firstRequestId)
  if (next.length === previous.length) return false
  const { previous: _previous, ...currentRaw } = record
  const current = Object.keys(currentRaw).length > 0
    ? decodeSession(JSON.stringify(currentRaw), identity)
    : null
  if (Object.keys(currentRaw).length > 0 && !current) throw new Error('Invalid thread history')
  saveSelection(store, identity, current, next)
  return true
}

export function selectSession(identity: ConversationIdentity, expected: Pointer, next: ConversationSession | null, store: SessionStorage) {
  const current = readPointer(identity, store)
  if (!samePointer(current, expected) || current.pending || readPendingStart(identity, store)) return false
  if (next && (!isSessionCompatible(next, identity) || next.pendingTurn)) return false
  const previous = previousSessions(identity, store)
  if (current.session) previous.unshift(current.session)
  const match = previous.find(item => item.firstRequestId === next?.firstRequestId)
  if (match && match.runId !== next?.runId) return false
  saveSelection(store, identity, match ?? next, previous.filter(item => item.firstRequestId !== next?.firstRequestId))
  removeLegacySession(store, identity)
  return true
}
