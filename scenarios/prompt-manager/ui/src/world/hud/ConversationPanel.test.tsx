import { act, fireEvent, render, screen, waitFor } from '@/test-utils/renderWithProviders'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MemberConversationPanel } from '@/components/chat/MemberConversationPanel'
import { readConversationSession } from '@/components/chat/conversationSession'
import { continueRun, createMemberConversation, getRunDetails, getRunEventPage } from '@/services/heartbeatService'
import { ConversationPanel } from './ConversationPanel'
import { conversationKey, createWorldConversations, hasUnread } from '../data/conversations'

vi.mock('@/lib/api/heartbeat', () => ({
  previewConversation: vi.fn().mockResolvedValue({ profileKey:'member.test',roleRef:'coding',maxTurns:12 }),
}))

vi.mock('@/services/heartbeatService', () => ({
  continueRun: vi.fn(), createMemberConversation: vi.fn(), getRunDetails: vi.fn(), getRunEventPage: vi.fn(),
  newConversationRequestId: () => crypto.randomUUID(),
}))

beforeEach(() => { vi.clearAllMocks(); sessionStorage.clear(); localStorage.clear(); Element.prototype.scrollIntoView = vi.fn(); document.exitPointerLock = vi.fn() })
describe('member conversation panel', () => {
  it('greets, sends to the member, displays a reply, and contains keyboard input', async () => {
    const member = { id: 'ada', name: 'Ada', teamId: 'garden' }
    const run = { id: 'run-1', taskId: 'task-1', status: 'running' }
    const api = { start: vi.fn().mockResolvedValue(run), continue: vi.fn(), details: vi.fn().mockResolvedValue(run), events: vi.fn().mockResolvedValue({events:[{ runId: run.id, id: 'reply', sequence: 2, eventType: 'message', data: { role: 'assistant', content: 'Hello from the garden.' } }, { runId: run.id, id: 'tool', sequence: 3, eventType: 'tool_call', timestamp: '2026-12-14T14:26:00Z', data: { secret: 'private tool arguments' } }],hasMore:false}) }
    const conversations = createWorldConversations(api)
    const close = vi.fn(), movement = vi.fn()
    render(<div onKeyDown={movement}><ConversationPanel member={member} conversations={conversations} preview={false} onClose={close} /></div>)
    expect(screen.getByText('Hi, I’m Ada. What would you like to work on?')).toBeVisible()
    const input = screen.getByRole('textbox', { name: 'Message Ada' })
    Object.defineProperty(document, 'pointerLockElement', { configurable: true, value: document.body })
    fireEvent.focus(input)
    expect(document.exitPointerLock).toHaveBeenCalled()
    Reflect.deleteProperty(document, 'pointerLockElement')
    fireEvent.change(input, { target: { value: 'How are you?' } })
    fireEvent.keyDown(input, { key: 'w' }); expect(movement).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(api.start).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByText('Start and send'))
    await waitFor(() => expect(api.start).toHaveBeenCalledWith(expect.objectContaining({ agentId: 'ada', teamId: 'garden', message: 'How are you?' })))
    await act(() => conversations.refresh(conversationKey(member)))
    expect(screen.getByText('Hello from the garden.')).toBeVisible()
    fireEvent.click(screen.getByText('Activity · 1 observed'))
    expect(screen.getByText(/Tool requested/)).toBeVisible()
    expect(screen.queryByText(/private tool arguments/)).not.toBeInTheDocument()
    expect(hasUnread(conversations.getSnapshot()[conversationKey(member)])).toBe(false)
    expect(screen.getByRole('link', { name: 'Open full conversation' })).toHaveAttribute('href', '/runs/run-1')
    expect(screen.getByText('How are you?')).toBeVisible()
    const followUp = screen.getByRole('textbox', { name: 'Message Ada' })
    fireEvent.change(followUp, { target: { value: 'While working' } })
    fireEvent.keyDown(followUp, { key: 'Enter' })
    expect(api.continue).not.toHaveBeenCalled()
    expect(followUp).toHaveValue('While working')
    fireEvent.keyDown(followUp, { key: 'Escape' })
    expect(close).toHaveBeenCalled()
  })
  it('never offers a real send for synthetic preview agents', () => {
    render(<ConversationPanel member={{ id: 'preview', name: 'Preview' }} conversations={createWorldConversations()} preview onClose={vi.fn()} />)
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    expect(screen.getByText(/Preview agent/)).toBeVisible()
  })
})

it('shares the same run, draft and unconfirmed turn across world and detail', async () => {
  const member = { id: 'ada', name: 'Ada', teamId: 'garden' }
  const identity = { agentId: 'ada', teamId: 'garden' }
  const run = { id: 'shared-run', taskId: 'task', status: 'completed',
    actions: { canContinue: true, canStop: false, canRetry: false, canDelete: false, canInvestigate: false, canApplyInvestigation: false } }
  vi.mocked(createMemberConversation).mockResolvedValue(run)
  vi.mocked(getRunDetails).mockResolvedValue(run)
  vi.mocked(getRunEventPage).mockResolvedValue({ events: [], hasMore: false })
  vi.mocked(continueRun).mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined)
  const world = () => render(<ConversationPanel member={member} conversations={createWorldConversations()} preview={false} onClose={vi.fn()} />)
  const detail = () => render(<MemberConversationPanel storage={localStorage} agents={[member]} memberships={[]} identity={identity} onIdentityChange={vi.fn()} />)
  const first = world()
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'First turn' } })
  fireEvent.click(screen.getByRole('button', { name: 'Review message' }))
  fireEvent.click(await screen.findByText('Start and send'))
  await screen.findByText('First turn')
  const session = readConversationSession(identity)
  expect(session?.runId).toBe(run.id)
  expect(localStorage.getItem('prompt-manager.world.conversations.v1')).not.toContain('First turn')
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Draft across views' } })
  first.unmount()
  const second = detail()
  await screen.findByText('First turn')
  expect(await screen.findByRole('textbox')).toHaveValue('Draft across views')
  fireEvent.click(screen.getByRole('button', { name: 'Send message' }))
  await screen.findByRole('alert')
  const pending = readConversationSession(identity)?.pendingTurn
  expect(pending?.message).toBe('Draft across views')
  second.unmount()
  const third = world()
  fireEvent.click(await screen.findByRole('button', { name: 'Retry message' }))
  await waitFor(() => expect(readConversationSession(identity)?.pendingTurn).toBeUndefined())
  expect(continueRun).toHaveBeenCalledTimes(2)
  expect(vi.mocked(continueRun).mock.calls[1]).toEqual(vi.mocked(continueRun).mock.calls[0])
  expect(createMemberConversation).toHaveBeenCalledTimes(1)
  third.unmount()
  detail()
  expect(await screen.findByRole('textbox')).toHaveValue('')
})
