import { matchingMessage } from './chatDestinations'
import { clearConversationSession, createConversationSession, readConversationSession, writeConversationSession } from '@/components/chat/conversationSession'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, expect, it, vi } from 'vitest'
import { conversationKey, createWorldConversations, hasUnread } from './conversations'
import type { RunDetails, RunEvent } from '@/services/heartbeatService'

const member = { id: 'ada', teamId: 'garden', name: 'Ada' }
const run: RunDetails = { id: 'run-1', taskId: 'task-1', status: 'completed', actions: { canContinue: true, canStop: false, canDelete: false, canRetry: false, canInvestigate: false, canApplyInvestigation: false } }
const reply: RunEvent = { id: 'reply-1', runId: run.id, sequence: 3, timestamp: '', eventType: 'message', data: { role: 'assistant', content: 'The garden is doing well.' } }
function fixture() {
  const values = new Map<string, string>()
  const storage = { removeItem: (key: string) => { values.delete(key) }, getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) } } as Storage
  const api = { start: vi.fn().mockResolvedValue(run), continue: vi.fn().mockResolvedValue(undefined), details: vi.fn().mockResolvedValue(run), events: vi.fn().mockResolvedValue({events:[reply], hasMore:false}) }
  return { api, storage: () => storage, store: createWorldConversations(api, () => storage) }
}

describe('world conversations', () => {
  it('starts only on send and binds to the selected member, preserving retry identity', async () => {
    const { api, store, storage } = fixture()
    await store.tick()
    expect(api.start).not.toHaveBeenCalled()
    api.start.mockRejectedValueOnce(new Error('connection lost'))
    await expect(store.send(member, 'Hello', 'review-a')).rejects.toThrow('connection lost')
    const restored = createWorldConversations(api, storage)
    await expect(restored.send(member, 'Hello', 'review-b')).rejects.toThrow('reviewed profile changed')
    expect(api.start).toHaveBeenCalledTimes(1)
    await restored.send(member, 'Hello')
    expect(api.start.mock.calls[1]?.[0]).toEqual(api.start.mock.calls[0]?.[0])
    expect(api.start.mock.calls[0]?.[0]).toMatchObject({ teamId: 'garden', agentId: 'ada', message: 'Hello', reviewedProfileSnapshot: 'review-a' })
    expect(api.start.mock.calls[0]?.[0].requestId).toMatch(/^[a-f0-9-]{36}$/)
  })
  it('marks unseen replies unread, retains receipts across reloads, and continues the same run', async () => {
    const { api, store, storage } = fixture()
    const key = conversationKey(member)
    await store.send(member, 'Hello')
    await store.refresh(key)
    expect(hasUnread(store.getSnapshot()[key])).toBe(true)
    store.read(key)
    expect(hasUnread(store.getSnapshot()[key])).toBe(false)
    const restored = createWorldConversations(api, storage)
    await restored.refresh(key)
    expect(hasUnread(restored.getSnapshot()[key])).toBe(false)
    await restored.send(member, 'Tell me more', 'ignored-on-followup')
    const conversation = { agentId: member.id, teamId: member.teamId, firstRequestId: api.start.mock.calls[0]?.[0].requestId }
    expect(api.events).toHaveBeenLastCalledWith('run-1', expect.objectContaining({ conversation }))
    expect(api.continue).toHaveBeenCalledWith('run-1', 'Tell me more', { conversation, requestId: expect.stringMatching(/^[a-f0-9-]{36}$/) })
    expect(api.start).toHaveBeenCalledTimes(1)
    expect(restored.getSnapshot()[key]?.run?.status).toBe('pending')
  })
  it('does not let a late poll overwrite a sent continuation', async () => {
    const { api, store } = fixture()
    const key = conversationKey(member)
    await store.send(member, 'Hello')
    let resolve!: (events: RunEvent[]) => void
    api.events.mockReturnValueOnce(new Promise<RunEvent[]>(done => { resolve = done }).then(events => ({events, hasMore:false})))
    const poll = store.refresh(key)
    await store.send(member, 'Tell me more')
    resolve([reply]); await poll
    expect(store.getSnapshot()[key]?.run?.status).toBe('pending')
    expect(store.getSnapshot()[key]?.after).toBe(-1)
  })
  it('isolates member identities and hides assembled context from chat', async () => {
    const { api, store } = fixture()
    expect(conversationKey(member)).not.toBe(conversationKey({ ...member, teamId: 'other' }))
    api.events.mockResolvedValue({events:[ { ...reply, id: 'prompt', sequence: 1, data: { role: 'user', content: '<context>Private reference files</context>\nOperator message:\nHello' } }, reply ], hasMore:false})
    await store.send(member, 'Hello')
    await store.refresh(conversationKey(member))
    const messages = store.getSnapshot()[conversationKey(member)]?.messages
    expect(messages?.map(event => event.data.content)).toEqual(['Hello', 'The garden is doing well.'])
    expect(JSON.stringify(messages)).not.toContain('Private reference files')
  })
  it('handles unavailable storage and prevents simultaneous duplicate sends', async () => {
    const { api } = fixture()
    const store = createWorldConversations(api, () => { throw new Error('disabled') })
    await Promise.all([store.send(member, 'Hello'), store.send(member, 'Hello')])
    expect(api.start).toHaveBeenCalledTimes(1)
  })

  it('retains the exact follow-up and request across a lost reply and reload', async () => {
    const { api, store, storage } = fixture()
    await store.send(member, 'Hello')
    api.continue.mockRejectedValueOnce(new Error('offline'))
    await expect(store.send(member, 'Tell me more')).rejects.toThrow('offline')
    const restored = createWorldConversations(api, storage)
    await restored.refresh(conversationKey(member))
    await expect(restored.send(member, 'Different')).rejects.toThrow('Retry the original')
    await restored.send(member, 'Tell me more')
    expect(api.continue).toHaveBeenCalledTimes(2)
    expect(api.continue.mock.calls[0]).toEqual(api.continue.mock.calls[1])
    expect(api.continue.mock.calls[0]?.[2].requestId).not.toEqual(api.start.mock.calls[0]?.[0].requestId)
    expect(restored.getSnapshot()[conversationKey(member)]?.pendingTurn).toBeUndefined()
  })
})

it('stops polling a refused run even when selected and only rechecks on demand', async () => {
  const { api, store, storage } = fixture()
  const key = conversationKey(member)
  await store.send(member, 'Hello')
  const restored = createWorldConversations(api, storage)
  api.events.mockRejectedValueOnce(new ConnectError('target mismatch', Code.AlreadyExists))
  await restored.tick(key)
  await restored.tick(key)
  await restored.tick()
  expect(restored.getSnapshot()[key]?.unavailable).toBe(true)
  expect(api.events).toHaveBeenCalledTimes(1)
  await restored.recheck(key)
  expect(api.events).toHaveBeenCalledTimes(2)
  expect(restored.getSnapshot()[key]?.messages).toHaveLength(1)
  expect(api.continue).not.toHaveBeenCalled()
})

it('forgets only the explicitly rejected local shortcut and preserves a second saved membership', async () => {
  const { api, store, storage } = fixture()
  const key = conversationKey(member)
  const other = { ...member, teamId: 'second' }
  await store.send(member, 'Hello')
  await store.send(other, 'Other')
  const restored = createWorldConversations(api, storage)
  api.events.mockRejectedValueOnce(Object.assign(new Error('unavailable'), { status: 404 }))
  await restored.refresh(key)
  restored.forget(key)
  expect(Object.keys(createWorldConversations(api, storage).getSnapshot())).toEqual([conversationKey(other)])
  expect(api.continue).not.toHaveBeenCalled()
})

it('does not resurrect a forgotten run from another tab during polling, read receipts or a follow-up', async () => {
  const { api, store, storage } = fixture()
  const key = conversationKey(member)
  await store.send(member, 'Original')
  const second = createWorldConversations(api, storage)
  api.events.mockRejectedValueOnce(new ConnectError('mismatch', Code.AlreadyExists))
  await second.refresh(key)
  second.forget(key)
  await store.refresh(key)
  store.read(key)
  await expect(store.send(member, 'Wrong destination')).rejects.toThrow(/Reload/)
  expect(createWorldConversations(api, storage).getSnapshot()[key]).toBeUndefined()
  expect(api.continue).not.toHaveBeenCalled()
})

it('keeps local pointers saved in different tabs and never persists every poll', async () => {
  const { api, store, storage } = fixture()
  const second = createWorldConversations(api, storage)
  const other = { ...member, teamId: 'new-team' }
  await store.send(member, 'Original')
  await second.send(other, 'Other')
  const writes = vi.spyOn(storage(), 'setItem')
  await store.refresh(conversationKey(member))
  await second.refresh(conversationKey(other))
  expect(writes).not.toHaveBeenCalled()
  expect(Object.keys(createWorldConversations(api, storage).getSnapshot())).toHaveLength(2)
})

it('limits background watches without losing the oldest conversation or blocking a new one', async () => {
  const { api, store, storage } = fixture()
  for (let n = 0; n < 26; n++) await store.send({ ...member, id: String(n) }, 'Hello')
  expect(api.start).toHaveBeenCalledTimes(26)
  const restored = createWorldConversations(api, storage)
  expect(Object.keys(restored.getSnapshot())).toHaveLength(24)
  const oldest = { ...member, id: '0' }
  restored.open(oldest)
  expect(restored.getSnapshot()[conversationKey(oldest)]?.runId).toBe(run.id)
  expect(api.start).toHaveBeenCalledTimes(26)
})

describe('shared session migration', () => {
  const index = 'prompt-manager.world.conversations.v1'
  const identity = { agentId: member.id, teamId: member.teamId }
  const requestId = '7acf8d90-023b-4b1f-b39d-4c4b27756b7d'
  const legacy = JSON.stringify([{ member, requestId, firstMessage: 'Original', runId: run.id, lastRead: 2 }])

  it('only promotes the world pointer after a confirmed read and keeps one copy afterward', async () => {
    const { storage, api } = fixture()
    storage().setItem(index, legacy)
    const store = createWorldConversations(api, storage)
    const key = conversationKey(member)
    api.events.mockRejectedValueOnce(new ConnectError('unverified', Code.AlreadyExists))
    await store.refresh(key)
    expect(readConversationSession(identity, storage())).toBeNull()
    expect(storage().getItem(index)).toBe(legacy)
    await store.recheck(key)
    expect(readConversationSession(identity, storage())).toMatchObject({ runId: run.id, firstRequestId: requestId, firstMessage: 'Original' })
    expect(JSON.parse(storage().getItem(index) ?? '[]')).toEqual([{ member, requestId, lastRead: 2 }])
    clearConversationSession(identity, storage())
    store.open(member)
    expect(store.getSnapshot()[key]).toBeUndefined()
    expect(createWorldConversations(api, storage).getSnapshot()[key]).toBeUndefined()
  })

  it('does not overwrite an independent detail history when a legacy world run is verified or continued', async () => {
    const { storage, api } = fixture()
    storage().setItem(index, legacy)
    const detail = createConversationSession(identity, 'other-run', 'other-first')
    writeConversationSession(detail, storage())
    const store = createWorldConversations(api, storage)
    await store.refresh(conversationKey(member))
    await store.send(member, 'Continue original')
    expect(api.continue).toHaveBeenCalledWith(run.id, 'Continue original', expect.anything())
    expect(readConversationSession(identity, storage())).toEqual(detail)
    expect(createWorldConversations(api, storage).getSnapshot()[conversationKey(member)]?.runId).toBe(run.id)
  })

  it('opens an existing detail conversation on demand even without a world receipt', async () => {
    const { storage, api, store } = fixture()
    writeConversationSession(createConversationSession(identity, run.id, requestId), storage())
    store.open(member)
    expect(api.events).toHaveBeenCalledWith(run.id, expect.objectContaining({ conversation: { ...identity, firstRequestId: requestId } }))
    await vi.waitFor(() => expect(store.getSnapshot()[conversationKey(member)]?.run).toEqual(run))
    expect(api.start).not.toHaveBeenCalled()
  })
})

describe('chat directory', () => {
  const key = conversationKey(member)
  const identity = { agentId: member.id, teamId: member.teamId }
  it('searches only verified messages and keeps organization separate from sending and read receipts', async () => {
    const { api, store, storage } = fixture()
    await store.send(member, 'private launch text')
    await store.refresh(key)
    expect(matchingMessage(store.getSnapshot()[key], 'garden')).toBe(reply.data.content)
    expect(matchingMessage(store.getSnapshot()[key], 'private')).toBeUndefined()
    expect(store.organize(key, { shelf: 'pinned' })).toBe(true)
    const restored = createWorldConversations(api, storage)
    expect(restored.getSnapshot()[key]?.shelf).toBe('pinned')
    expect(restored.organize(key, { shelf: 'archived' })).toBe(false)
    expect(matchingMessage(restored.getSnapshot()[key], '')).toBeUndefined()
    await restored.refresh(key)
    expect(restored.organize(key, { shelf: 'archived' })).toBe(true)
    expect(hasUnread(restored.getSnapshot()[key])).toBe(true)
    expect(readConversationSession(identity, storage())?.shelf).toBe('archived')
    expect(restored.organize(key, { shelf: undefined })).toBe(true)
    expect(readConversationSession(identity, storage())?.shelf).toBeUndefined()
    expect(api.start).toHaveBeenCalledOnce()
    expect(api.continue).not.toHaveBeenCalled()
  })

  it('never marks a replacement session from a stale tab', async () => {
    const { store, storage } = fixture()
    await store.send(member, 'Hello')
    const replacement = createConversationSession(identity, 'replacement', 'request-b')
    writeConversationSession(replacement, storage())
    expect(store.organize(key, { shelf: 'archived' })).toBe(false)
    expect(readConversationSession(identity, storage())).toEqual(replacement)
  })

  it('finds pinned chats beyond the watch list without polling or exposing stored text', async () => {
    const { api, store, storage } = fixture()
    writeConversationSession({ ...createConversationSession(identity, run.id, 'first'), shelf: 'pinned', firstMessage: 'secret' }, storage())
    store.discover([member])
    await store.tick()
    expect(store.getSnapshot()[key]?.shelf).toBe('pinned')
    expect(matchingMessage(store.getSnapshot()[key], 'secret')).toBeUndefined()
    expect(api.details).not.toHaveBeenCalled()
    expect(api.events).not.toHaveBeenCalled()
  })
})

describe('multiple conversations for the same member', () => {
  const key = conversationKey(member)
  it('retains both destinations across reload and verifies the selected one before showing it', async () => {
    const { api, store, storage } = fixture()
    await store.send(member, 'First')
    const first = store.getSnapshot()[key]
    if (!first) throw new Error("Missing first conversation")
    expect(store.organize(key, { title: 'x'.repeat(81) })).toBe(false)
    expect(store.organize(key, { title: '  Garden plan  ' })).toBe(true)
    expect(store.organize(key, { shelf: 'pinned' })).toBe(true)
    expect(store.selectThread(member, first.requestId)).toBe(true)
    expect(store.getSnapshot()[key]).toBeUndefined()
    api.start.mockResolvedValueOnce({ ...run, id: 'run-2' })
    await store.send(member, 'Second')
    const restored = createWorldConversations(api, storage)
    const second = restored.getSnapshot()[key]
    if (!second) throw new Error("Missing second conversation")
    expect(second.requestId).not.toEqual(first.requestId)
    expect(second.runId).toBe('run-2')
    const previous = restored.history(member)[0]
    if (!previous) throw new Error("Missing saved conversation")
    expect(previous).toMatchObject({ runId: run.id, title: 'Garden plan', shelf: 'pinned', firstRequestId: first.requestId })
    expect(restored.selectThread(member, second.requestId, previous)).toBe(true)
    expect(restored.getSnapshot()[key]?.run).toBeUndefined()
    await vi.waitFor(() => expect(restored.getSnapshot()[key]?.run?.id).toBe(run.id))
    expect(api.events).toHaveBeenCalledWith(run.id, expect.objectContaining({conversation: {
      agentId: member.id, teamId: member.teamId, firstRequestId: first.requestId,
    }}))
    expect(restored.getSnapshot()[key]?.title).toBe('Garden plan')
    expect(restored.organize(key, { title: ' ' })).toBe(true)
    expect(restored.getSnapshot()[key]?.title).toBeUndefined()
    expect(restored.history(member).map(item => item.runId)).toEqual(['run-2'])
    expect(api.start).toHaveBeenCalledTimes(2)
    expect(api.continue).not.toHaveBeenCalled()
  })

  it('removes one saved local thread without changing the current conversation', async () => {
    const { api, store, storage } = fixture()
    await store.send(member, 'First')
    const first = store.getSnapshot()[key]
    if (!first) throw new Error('Missing first conversation')
    expect(store.selectThread(member, first.requestId)).toBe(true)
    api.start.mockResolvedValueOnce({ ...run, id: 'run-2' })
    await store.send(member, 'Second')
    const second = store.getSnapshot()[key]
    if (!second) throw new Error('Missing second conversation')
    expect(store.history(member).map(item => item.runId)).toEqual(['run-1'])
    expect(store.removeLocalThread(member, first.requestId)).toBe(true)
    expect(store.history(member)).toEqual([])
    expect(store.getSnapshot()[key]?.runId).toBe('run-2')
    expect(api.continue).not.toHaveBeenCalled()
    const restored = createWorldConversations(api, storage)
    expect(restored.getSnapshot()[key]?.runId).toBe('run-2')
  })

  it('refuses to switch away from an unresolved start or turn', async () => {
    const { api, store } = fixture()
    api.start.mockRejectedValueOnce(new Error('lost'))
    await expect(store.send(member, 'First')).rejects.toThrow()
    const first = store.getSnapshot()[key]
    if (!first) throw new Error("Missing first conversation")
    expect(store.organize(key, { title: '  Garden plan  ' })).toBe(false)
    expect(store.selectThread(member, first.requestId)).toBe(false)
    await store.send(member, 'First')
    api.continue.mockRejectedValueOnce(new Error('lost'))
    await expect(store.send(member, 'Second')).rejects.toThrow()
    expect(store.selectThread(member, first.requestId)).toBe(false)
    expect(store.getSnapshot()[key]?.pendingTurn?.message).toBe('Second')
    expect(store.history(member)).toEqual([])
  })
})
