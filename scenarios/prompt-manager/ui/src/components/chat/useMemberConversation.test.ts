import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { useMemberConversation } from './useMemberConversation'
import {
  createConversationSession,
  readConversationSession,
  readPendingStart,
  writeConversationSession,
  type ConversationIdentity,
  type SessionStorage,
} from './conversationSession'
import {
  continueRun,
  createMemberConversation,
  getRunDetails,
  getRunEventPage,
  newConversationRequestId,
  type RunDetails,
} from '@/services/heartbeatService'

vi.mock('@/services/heartbeatService', () => ({
  continueRun: vi.fn(),
  createMemberConversation: vi.fn(),
  getRunDetails: vi.fn(),
  getRunEventPage: vi.fn(),
  newConversationRequestId: vi.fn(),
}))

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

function makeRun(overrides: Partial<RunDetails> = {}): RunDetails {
  return { id: 'run-1', taskId: 'task-1', status: 'completed', ...overrides }
}

const teamIdentity: ConversationIdentity = { agentId: 'ada', teamId: 'team-a' }

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(getRunDetails).mockResolvedValue(makeRun())
  vi.mocked(getRunEventPage).mockResolvedValue({ events: [], hasMore: false })
})

describe('useMemberConversation', () => {
  it('loads verified activity without retaining owner payloads', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'first'), storage)
    vi.mocked(getRunEventPage).mockResolvedValue({ events: [
      { id: 'activity', runId: 'run-1', sequence: 1, timestamp: '', eventType: 'tool_call', data: { input: 'private' }, raw: { input: 'private' } },
    ], hasMore: false })
    const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage }))
    await waitFor(() => expect(result.current.activity).toHaveLength(1))
    expect(result.current.activity[0]?.label).toBe('Tool requested')
    expect(JSON.stringify(result.current.activity)).not.toContain('private')
    expect(result.current.events).toEqual([])
  })
  it('starts a conversation with a durable first-turn request id', async () => {
    vi.mocked(newConversationRequestId).mockReturnValue('req-start')
    vi.mocked(createMemberConversation).mockResolvedValue(makeRun({ id: 'run-9', status: 'running' }))
    vi.mocked(getRunDetails).mockResolvedValue(makeRun({ id: 'run-9', status: 'running' }))
    const storage = memoryStorage()

    const { result } = renderHook(() =>
      useMemberConversation({ identity: teamIdentity, storage }),
    )

    expect(result.current.loading).toBe(false)

    await act(async () => {
      await result.current.send('hello there')
    })

    expect(createMemberConversation).toHaveBeenCalledWith({
      teamId: 'team-a',
      agentId: 'ada',
      message: 'hello there',
      requestId: 'req-start',
    })
    expect(readConversationSession(teamIdentity, storage)?.runId).toBe('run-9')
    expect(readPendingStart(teamIdentity, storage)).toBeNull()
    expect(result.current.run?.id).toBe('run-9')
  })

  it('keeps the failed start operation and reuses the same request id on retry', async () => {
    vi.mocked(newConversationRequestId).mockReturnValue('req-start')
    vi.mocked(createMemberConversation)
      .mockRejectedValueOnce(new Error('response lost'))
      .mockResolvedValueOnce(makeRun({ id: 'run-9', status: 'running' }))
    const storage = memoryStorage()

    const { result } = renderHook(() =>
      useMemberConversation({ identity: teamIdentity, storage }),
    )

    await act(async () => {
      await result.current.send('first message', 'review-a')
    })
    expect(result.current.recovery).toEqual({ operation: 'start', message: 'response lost' })
    expect(readPendingStart(teamIdentity, storage)).toEqual({
      requestId: 'req-start',
      message: 'first message',
      reviewedProfileSnapshot: 'review-a',
    })

    // A different message must not silently abandon the unconfirmed first turn.
    await act(async () => {
      await result.current.send('different message')
    })
    expect(createMemberConversation).toHaveBeenCalledTimes(1)

    await act(async () => {
      await result.current.send('first message')
    })
    expect(createMemberConversation).toHaveBeenLastCalledWith({
      teamId: 'team-a',
      agentId: 'ada',
      message: 'first message',
      reviewedProfileSnapshot: 'review-a',
      requestId: 'req-start',
    })
    expect(newConversationRequestId).toHaveBeenCalledTimes(1)
  })

  it('reuses a pending turn request id when a continue response is lost', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'req-first'), storage)
    vi.mocked(newConversationRequestId).mockReturnValue('turn-1')
    vi.mocked(continueRun)
      .mockRejectedValueOnce(new Error('network'))
      .mockResolvedValueOnce(undefined)
    vi.mocked(getRunDetails).mockResolvedValue(makeRun({ status: 'completed' }))

    const { result } = renderHook(() =>
      useMemberConversation({ identity: teamIdentity, storage }),
    )
    await waitFor(() => expect(result.current.run?.id).toBe('run-1'))

    await act(async () => {
      await result.current.send('second turn')
    })
    expect(continueRun).toHaveBeenCalledWith('run-1', 'second turn', { requestId: 'turn-1', conversation: { ...teamIdentity, firstRequestId: 'req-first' } })
    expect(result.current.recovery).toEqual({ operation: 'continue', message: 'network' })
    expect(readConversationSession(teamIdentity, storage)?.pendingTurn).toEqual({
      requestId: 'turn-1',
      message: 'second turn',
    })

    await act(async () => {
      await result.current.send('second turn')
    })
    expect(continueRun).toHaveBeenLastCalledWith('run-1', 'second turn', { requestId: 'turn-1', conversation: { ...teamIdentity, firstRequestId: 'req-first' } })
    expect(newConversationRequestId).toHaveBeenCalledTimes(1)
    expect(readConversationSession(teamIdentity, storage)?.pendingTurn).toBeUndefined()
  })

  it('reloads the recorded run instead of starting a new conversation', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-7', 'req-first'), storage)
    vi.mocked(getRunDetails).mockResolvedValue(makeRun({ id: 'run-7' }))

    const { result } = renderHook(() =>
      useMemberConversation({ identity: teamIdentity, storage }),
    )

    await waitFor(() => expect(result.current.run?.id).toBe('run-7'))
    expect(createMemberConversation).not.toHaveBeenCalled()
    expect(getRunDetails).toHaveBeenCalledWith('run-7')
    expect(getRunEventPage).toHaveBeenCalledWith('run-7', { conversation: { ...teamIdentity, firstRequestId: 'req-first' } })
  })

  it('never reuses another identity session', () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'req-first'), storage)

    const { result } = renderHook(() =>
      useMemberConversation({ identity: { agentId: 'ada', teamId: 'team-b' }, storage }),
    )

    expect(result.current.run).toBeNull()
    expect(createMemberConversation).not.toHaveBeenCalled()
    expect(readConversationSession(teamIdentity, storage)?.runId).toBe('run-1')
  })

  it('reads through the final page of a completed run and deduplicates replayed messages', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'first'), storage)
    const event = { id: 'a', runId: 'run-1', sequence: 0, eventType: 'message', timestamp: '', data: { role: 'assistant', content: 'Hello' } }
    vi.mocked(getRunEventPage)
      .mockResolvedValueOnce({ events: [event, event], hasMore: true })
      .mockResolvedValueOnce({ events: [event, { ...event, id: 'b', sequence: 1 }], hasMore: false })
    const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage }))
    await waitFor(() => expect(result.current.events.map(item => item.id)).toEqual(['a', 'b']))
    expect(getRunEventPage).toHaveBeenLastCalledWith('run-1', { afterSequence: 0 })
  })

  it('reconnects after an accepted continuation without resending the message', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'first'), storage)
    const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage, pollIntervalMs: 25 }))
    await waitFor(() => expect(result.current.loading).toBe(false))
    vi.mocked(continueRun).mockResolvedValueOnce(undefined)
    vi.mocked(getRunDetails).mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(makeRun({ sessionId: 'reconnected' }))
    await act(async () => { await result.current.send('follow up') })
    expect(result.current.reconnecting).toBe(true)
    expect(readConversationSession(teamIdentity, storage)?.pendingTurn).toBeUndefined()
    await waitFor(() => expect(result.current.run?.sessionId).toBe('reconnected'))
    expect(result.current.reconnecting).toBe(false)
    expect(continueRun).toHaveBeenCalledTimes(1)
  })
})

it('never redirects a displayed conversation or clears its replacement after another tab switches runs', async () => {
  const storage = memoryStorage()
  writeConversationSession(createConversationSession(teamIdentity, 'run-1', 'first'), storage)
  const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage }))
  await waitFor(() => expect(result.current.run?.id).toBe('run-1'))
  writeConversationSession(createConversationSession(teamIdentity, 'run-2', 'other'), storage)
  await act(async () => { expect(await result.current.send('private follow-up')).toBe(false) })
  expect(result.current.recovery?.message).toMatch(/another tab/)
  act(() => result.current.end())
  expect(readConversationSession(teamIdentity, storage)?.runId).toBe('run-2')
  expect(continueRun).not.toHaveBeenCalled()
  expect(createMemberConversation).not.toHaveBeenCalled()
})

it('preserves a different pending turn when an earlier response arrives late', async () => {
  const storage = memoryStorage()
  const original = createConversationSession(teamIdentity, 'run-1', 'first')
  writeConversationSession(original, storage)
  const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage }))
  await waitFor(() => expect(result.current.run?.id).toBe('run-1'))
  const pendingTurn = { requestId: 'other-turn', message: 'another message' }
  vi.mocked(newConversationRequestId).mockReturnValue('my-turn')
  vi.mocked(continueRun).mockImplementationOnce(() => {
    writeConversationSession({ ...original, pendingTurn }, storage)
    return Promise.resolve()
  })
  await act(async () => { expect(await result.current.send('my message')).toBe(true) })
  expect(readConversationSession(teamIdentity, storage)?.pendingTurn).toEqual(pendingTurn)
  expect(result.current.recovery?.operation).toBe('changed')
})

it('blocks the transcript and follow-ups when details resolve to a different run', async () => {
  const storage = memoryStorage()
  writeConversationSession(createConversationSession(teamIdentity, 'expected', 'first'), storage)
  const { result } = renderHook(() => useMemberConversation({ identity: teamIdentity, storage }))
  await waitFor(() => expect(result.current.unavailable).toBe(true))
  expect(result.current.run).toBeNull()
  expect(result.current.events).toEqual([])
  await act(async () => { expect(await result.current.send('hello')).toBe(false) })
  expect(continueRun).not.toHaveBeenCalled()
})
