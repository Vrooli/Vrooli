import { describe, expect, it } from 'vitest'
import {
  clearConversationSession,
  clearPendingStart,
  conversationIdentityKey,
  createConversationSession,
  isSessionCompatible,
  readConversationSession,
  readPendingStart,
  readPointer,
  removePreviousSession,
  selectSession,
  updateConversationSession,
  writeConversationSession,
  writePendingStart,
  type SessionStorage,
} from './conversationSession'

function memoryStorage(): SessionStorage {
  const map = new Map<string, string>()
  return {
    getItem: (key) => (map.has(key) ? (map.get(key) as string) : null),
    setItem: (key, value) => {
      map.set(key, value)
    },
    removeItem: (key) => {
      map.delete(key)
    },
  }
}

describe('conversationIdentityKey', () => {
  it('separates the base context from each team membership', () => {
    const base = conversationIdentityKey({ agentId: 'ada' })
    const teamA = conversationIdentityKey({ agentId: 'ada', teamId: 'team-a' })
    const teamB = conversationIdentityKey({ agentId: 'ada', teamId: 'team-b' })
    expect(new Set([base, teamA, teamB]).size).toBe(3)
  })

  it('treats a blank team as the base context and trims', () => {
    expect(conversationIdentityKey({ agentId: ' ada ', teamId: '  ' })).toBe(
      conversationIdentityKey({ agentId: 'ada' }),
    )
  })
})

describe('conversation sessions', () => {
  it('restores only the first turn fields and ignores a malformed profile key', () => {
    const identity = { agentId: 'ada' }
    const storage = memoryStorage()
    const turn = { requestId: 'request', message: 'Hello' }
    writePendingStart(identity, turn, storage)
    storage.getItem = () => JSON.stringify({ ...turn, agentId: 'another', reviewedProfileSnapshot: 42 })
    expect(readPendingStart(identity, storage)).toStrictEqual(turn)
  })

  it('round-trips an accepted session', () => {
    const storage = memoryStorage()
    const identity = { agentId: 'ada', teamId: 'team-a' }
    writeConversationSession(createConversationSession(identity, 'run-1', 'req-1'), storage)
    const session = readConversationSession(identity, storage)
    expect(session).toMatchObject({ runId: 'run-1', firstRequestId: 'req-1', teamId: 'team-a' })
  })

  it('never returns another identity session', () => {
    const storage = memoryStorage()
    writeConversationSession(
      createConversationSession({ agentId: 'ada', teamId: 'team-a' }, 'run-1', 'req-1'),
      storage,
    )
    expect(readConversationSession({ agentId: 'ada', teamId: 'team-b' }, storage)).toBeNull()
    expect(readConversationSession({ agentId: 'ada' }, storage)).toBeNull()
  })

  it('treats malformed records as absent', () => {
    const storage = memoryStorage()
    storage.setItem('prompt-manager.conversation.ada::base', '{not json')
    expect(readConversationSession({ agentId: 'ada' }, storage)).toBeNull()
  })

  it('records a pending turn durably and preserves the session key', () => {
    const storage = memoryStorage()
    const identity = { agentId: 'ada', teamId: 'team-a' }
    const session = createConversationSession(identity, 'run-1', 'req-1')
    writeConversationSession(session, storage)
    const updated = updateConversationSession(
      identity,
      { pendingTurn: { requestId: 'turn-2', message: 'second turn' } },
      storage,
    )
    expect(updated?.key).toBe(session.key)
    expect(readConversationSession(identity, storage)?.pendingTurn).toEqual({
      requestId: 'turn-2',
      message: 'second turn',
    })
  })

  it('keeps a dispatched first-turn identity until it is confirmed', () => {
    const storage = memoryStorage()
    const identity = { agentId: 'ada', teamId: 'team-a' }
    writePendingStart(identity, { requestId: 'req-1', message: 'hello' }, storage)
    expect(readPendingStart(identity, storage)).toEqual({ requestId: 'req-1', message: 'hello' })
    expect(readPendingStart({ agentId: 'ada' }, storage)).toBeNull()
    clearPendingStart(identity, storage)
    expect(readPendingStart(identity, storage)).toBeNull()
  })

  it('treats a malformed pending start as absent', () => {
    const storage = memoryStorage()
    storage.setItem('prompt-manager.conversation.ada::base.pending-start', '{"requestId":1}')
    expect(readPendingStart({ agentId: 'ada' }, storage)).toBeNull()
  })

  it('reports incompatibility and clears a session', () => {
    const storage = memoryStorage()
    const identity = { agentId: 'ada' }
    const session = createConversationSession(identity, 'run-1', 'req-1')
    expect(isSessionCompatible(session, identity)).toBe(true)
    expect(isSessionCompatible(session, { agentId: 'ada', teamId: 'team-a' })).toBe(false)
    writeConversationSession(session, storage)
    clearConversationSession(identity, storage)
    expect(readConversationSession(identity, storage)).toBeNull()
  })
})

it('keeps literal base, separator and pending suffix memberships independent', () => {
  const storage = memoryStorage()
  const contexts = [
    { agentId: 'ada' }, { agentId: 'ada', teamId: 'base' },
    { agentId: 'ada', teamId: 'garden' }, { agentId: 'ada', teamId: 'garden.pending-start' },
    { agentId: 'ada::lab', teamId: 'one' }, { agentId: 'ada', teamId: 'lab::one' },
  ]
  contexts.forEach((identity, index) => {
    writeConversationSession(createConversationSession(identity, String(index), 'first'), storage)
    writePendingStart(identity, { message: String(index), requestId: 'req' }, storage)
  })
  contexts.forEach((identity, index) => {
    expect(readConversationSession(identity, storage)?.runId).toBe(String(index))
    expect(readPendingStart(identity, storage)?.message).toBe(String(index))
  })
})

it('restores legacy records only when their membership agrees with the address', () => {
  const storage = memoryStorage()
  const identity = { agentId: 'ada' }
  const legacy = { ...createConversationSession(identity, 'run', 'req'), key: 'ada::base' }
  storage.setItem('prompt-manager.conversation.ada::base', JSON.stringify(legacy))
  expect(readConversationSession(identity, storage)?.key).toBe(conversationIdentityKey(identity))
  storage.setItem('prompt-manager.conversation.ada::base', JSON.stringify({ ...legacy, teamId: 'base' }))
  expect(readConversationSession(identity, storage)).toBeNull()
})

it('moves a confirmed legacy team session on write without resurrecting it after end', () => {
  const storage = memoryStorage()
  const identity = { agentId: 'ada', teamId: 'base' }
  const legacy = { ...createConversationSession(identity, 'original', 'req'), key: 'ada::base' }
  const old = 'prompt-manager.conversation.ada::base'
  storage.setItem(old, JSON.stringify(legacy))
  expect(readConversationSession(identity, storage)?.runId).toBe('original')
  writeConversationSession(createConversationSession(identity, 'new', 'req2'), storage)
  expect(storage.getItem(old)).toBeNull()
  clearConversationSession(identity, storage)
  expect(readConversationSession(identity, storage)).toBeNull()
})

it('does not replay or remove an unattributed legacy start in either base context', () => {
  const storage = memoryStorage()
  const old = 'prompt-manager.conversation.ada::base.pending-start'
  const raw = JSON.stringify({ requestId: 'req', message: 'private' })
  storage.setItem(old, raw)
  for (const teamId of [undefined, 'base']) {
    const identity = { agentId: 'ada', teamId }
    expect(readPendingStart(identity, storage)).toBeNull()
    clearPendingStart(identity, storage)
  }
  expect(storage.getItem(old)).toBe(raw)
})

describe('local thread removal', () => {
  it('removes only the selected previous thread and keeps the current pointer intact', () => {
    const storage = memoryStorage()
    const identity = { agentId: 'ada', teamId: 'team-a' }
    const first = createConversationSession(identity, 'run-1', 'req-1')
    const second = createConversationSession(identity, 'run-2', 'req-2')
    writeConversationSession(first, storage)
    expect(selectSession(identity, readPointer(identity, storage), second, storage)).toBe(true)
    expect(removePreviousSession(identity, 'req-1', storage)).toBe(true)
    expect(readConversationSession(identity, storage)?.runId).toBe('run-2')
    expect(readConversationSession(identity, storage)?.firstRequestId).toBe('req-2')
    expect(removePreviousSession(identity, 'req-1', storage)).toBe(false)
  })
})
