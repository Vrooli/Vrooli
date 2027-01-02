import { beforeEach, expect, it, vi } from 'vitest'
import { createConversationSession, writeConversationSession, writePendingStart } from '../chat/conversationSession'
import { indexKey } from '@/world/data/conversationStorage'
import { verifySavedTarget } from '@/services/heartbeatService'
import { scopedStorage } from './localProfile'
import { checkOldChats } from './checkOldChats'

vi.mock('@/services/heartbeatService', () => ({ verifySavedTarget: vi.fn() }))
const member = { agentId: 'member', teamId: 'team' }
const current = scopedStorage('operator')
const session = createConversationSession(member, 'run', 'first')
const signal = new AbortController().signal
const check = () => checkOldChats(localStorage, current, signal)
beforeEach(() => {
  localStorage.clear()
  vi.mocked(verifySavedTarget).mockReset()
  writeConversationSession({ ...session, firstMessage: 'private', pendingTurn: { requestId: 'next', message: 'draft' } })
})
it('deduplicates world and detail across two passes without writing or transmitting text', async () => {
  localStorage.setItem(indexKey, JSON.stringify([{ member: { id: 'member', teamId: 'team', name: 'Name' },
    requestId: 'first', runId: 'run', firstMessage: 'private', lastRead: -1 }]))
  const before = JSON.stringify(localStorage)
  for (let i = 0; i < 2; i++) {
    expect(await check()).toEqual({ matched: 1, pending: 1, conflicts: 0, unresolved: 0 })
    expect(JSON.stringify(localStorage)).toBe(before)
  }
  expect(verifySavedTarget).toHaveBeenCalledTimes(2)
  expect(verifySavedTarget).toHaveBeenCalledWith('run', { ...member, runId: 'run', firstRequestId: 'first' }, signal)
})
it('keeps divergent old records and unconfirmed starts out of network checks', async () => {
  localStorage.setItem('prompt-manager.conversation.member::team', JSON.stringify({ ...session, runId: 'other' }))
  writePendingStart({ agentId: 'second' }, { requestId: 'pending', message: 'private' })
  expect(await check()).toEqual({ matched: 0, pending: 2, conflicts: 1, unresolved: 0 })
  expect(verifySavedTarget).not.toHaveBeenCalled()
})
it('protects a current pending start and reports damaged records', async () => {
  writePendingStart(member, { requestId: 'current', message: 'private' }, current)
  localStorage.setItem(indexKey, '{')
  expect(await check()).toMatchObject({ conflicts: 1, unresolved: 1 })
  expect(verifySavedTarget).not.toHaveBeenCalled()
})
it('reports rejected destinations without claiming a match', async () => {
  vi.mocked(verifySavedTarget).mockRejectedValue(new Error('missing'))
  expect(await check()).toMatchObject({ matched: 0, unresolved: 1 })
})
