import { Code, ConnectError } from '@connectrpc/connect'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@/test-utils/renderWithProviders'
import { renderWithProviders } from '@/test-utils/renderWithProviders'
import { MemberConversationPanel } from './MemberConversationPanel'
import {
  createConversationSession,
  writeConversationSession,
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

vi.mock('@/lib/api/heartbeat', () => ({
  previewConversation: vi.fn().mockResolvedValue({ profileKey:'member.test',roleRef:'coding',maxTurns:12,profileRevision:'rev-1' }),
}))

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
  return {
    id: 'run-1',
    taskId: 'task-1',
    status: 'completed',
    actions: {
      canInvestigate: false,
      canApplyInvestigation: false,
      canDelete: false,
      canStop: false,
      canRetry: false,
      canContinue: true,
    },
    ...overrides,
  }
}

const agents = [{ id: 'ada', name: 'Ada' }]
const memberships = [{ teamId: 'team-a', teamName: 'Marketing', agentId: 'ada' }]
const identity = { agentId: 'ada', teamId: 'team-a' }

beforeEach(() => {
  sessionStorage.clear()
  vi.clearAllMocks()
  vi.mocked(getRunDetails).mockResolvedValue(makeRun())
  vi.mocked(getRunEventPage).mockResolvedValue({ events: [], hasMore: false })
})

describe('MemberConversationPanel', () => {
  it('shows the selected context and starts the first turn', async () => {
    vi.mocked(newConversationRequestId).mockReturnValue('req-start')
    vi.mocked(createMemberConversation).mockResolvedValue(makeRun({ id: 'run-9', status: 'running' }))
    const storage = memoryStorage()

    renderWithProviders(
      <MemberConversationPanel
        agents={agents}
        memberships={memberships}
        identity={identity}
        onIdentityChange={vi.fn()}
        storage={storage}
      />,
    )

    expect(screen.getByTestId('conversation-context')).toHaveTextContent('Marketing')
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Review message' }))
    fireEvent.click(await screen.findByText('Start and send'))

    await waitFor(() =>
      expect(createMemberConversation).toHaveBeenCalledWith({
        teamId: 'team-a',
        agentId: 'ada',
        message: 'hello',
        reviewedProfileSnapshot: JSON.stringify({ profileKey: 'member.test', roleRef: 'coding', maxTurns: 12, profileRevision: 'rev-1' }),
        requestId: 'req-start',
      }),
    )
  })

  it('labels a failed start as a start recovery', async () => {
    vi.mocked(newConversationRequestId).mockReturnValue('req-start')
    vi.mocked(createMemberConversation).mockRejectedValue(new Error('response lost'))

    renderWithProviders(
      <MemberConversationPanel
        agents={agents}
        memberships={memberships}
        identity={identity}
        onIdentityChange={vi.fn()}
        storage={memoryStorage()}
      />,
    )

    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Review message' }))
    fireEvent.click(await screen.findByText('Start and send'))

    const recovery = await screen.findByTestId('conversation-recovery')
    expect(recovery).toHaveAttribute('data-operation', 'start')
    expect(screen.getByRole('textbox')).toHaveValue('hello')
    expect(screen.getAllByText(/response lost/)).toHaveLength(1)
  })

  it('labels a failed turn as a continue recovery', async () => {
    const storage = memoryStorage()
    writeConversationSession(createConversationSession(identity, 'run-1', 'req-first'), storage)
    vi.mocked(newConversationRequestId).mockReturnValue('turn-1')
    vi.mocked(continueRun).mockRejectedValue(new Error('network'))

    renderWithProviders(
      <MemberConversationPanel
        agents={agents}
        memberships={memberships}
        identity={identity}
        onIdentityChange={vi.fn()}
        storage={storage}
      />,
    )

    await waitFor(() => expect(getRunDetails).toHaveBeenCalledWith('run-1'))
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'second' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }))

    const recovery = await screen.findByTestId('conversation-recovery')
    expect(recovery).toHaveAttribute('data-operation', 'continue')
    expect(screen.getByRole('textbox')).toHaveValue('second')
    expect(continueRun).toHaveBeenCalledWith('run-1', 'second', { requestId: 'turn-1', conversation: { ...identity, firstRequestId: 'req-first' } })
  })

  it.each(['start', 'continue'])('restores a lost %s only for its membership and retries once', async (operation) => {
    const storage = memoryStorage()
    if (operation === 'continue') {
      writeConversationSession(createConversationSession(identity, 'run-1', 'first'), storage)
    }
    const dispatch = operation === 'start' ? createMemberConversation : continueRun
    vi.mocked(newConversationRequestId).mockReturnValue('original')
    vi.mocked(createMemberConversation).mockResolvedValue(makeRun())
    vi.mocked(continueRun).mockResolvedValue(undefined)
    vi.mocked(dispatch).mockRejectedValueOnce(new Error('offline'))
    const panel = (target: { agentId: string; teamId?: string }) => (
      <MemberConversationPanel agents={agents} memberships={memberships} identity={target}
        onIdentityChange={vi.fn()} storage={storage} />
    )
    const view = renderWithProviders(panel(identity))
    fireEvent.change(await screen.findByRole('textbox'), { target: { value: 'private turn' } })
    fireEvent.click(screen.getByRole('button', { name: operation === 'start' ? 'Review message' : 'Send message' }))
    if (operation === 'start') fireEvent.click(await screen.findByText('Start and send'))
    await screen.findByRole('alert')
    view.rerender(panel({ agentId: 'ada' }))
    expect(screen.getByRole('textbox')).toHaveValue('')
    expect(screen.queryByRole('alert')).toBeNull()
    view.unmount()

    renderWithProviders(panel(identity))
    expect(await screen.findByRole('textbox')).toHaveValue('private turn')
    expect(dispatch).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('textbox')).toHaveAttribute('readonly')
    expect(screen.getByText(/Delivery unconfirmed/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Retry message' }))
    await waitFor(() => expect(screen.getByRole('textbox')).toHaveValue(''))
    expect(dispatch).toHaveBeenCalledTimes(2)
    expect(vi.mocked(dispatch).mock.calls[1]).toEqual(vi.mocked(dispatch).mock.calls[0])
    expect(newConversationRequestId).toHaveBeenCalledTimes(1)
  })
})

it('pauses on a rejected saved target and rechecks without dispatching', async () => {
  const storage = memoryStorage()
  writeConversationSession(createConversationSession(identity, 'run-1', 'first'), storage)
  vi.mocked(getRunEventPage).mockRejectedValueOnce(new ConnectError('wrong team', Code.AlreadyExists))
  renderWithProviders(<MemberConversationPanel agents={agents} memberships={memberships} identity={identity}
    onIdentityChange={vi.fn()} storage={storage} pollIntervalMs={5} />)
  const retry = await screen.findByRole('button', { name: 'Check again' })
  expect(screen.queryByRole('textbox')).toBeNull()
  expect(getRunEventPage).toHaveBeenCalledTimes(1)
  fireEvent.click(retry)
  await screen.findByRole('textbox')
  expect(getRunEventPage).toHaveBeenCalledTimes(2)
  expect(getRunEventPage).toHaveBeenLastCalledWith('run-1', { conversation: { ...identity, firstRequestId: 'first' } })
  expect(continueRun).not.toHaveBeenCalled()
  expect(createMemberConversation).not.toHaveBeenCalled()
})

it('keeps an unconfirmed message private and prevents forgetting it after denial', async () => {
  const storage = memoryStorage()
  writeConversationSession({ ...createConversationSession(identity, 'run-1', 'first'),
    pendingTurn: { requestId: 'turn-2', message: 'private draft' } }, storage)
  vi.mocked(getRunEventPage).mockRejectedValueOnce(new ConnectError('denied', Code.PermissionDenied))
  renderWithProviders(<MemberConversationPanel agents={agents} memberships={memberships} identity={identity}
    onIdentityChange={vi.fn()} storage={storage} />)
  await screen.findByRole('button', { name: 'Check again' })
  expect(screen.queryByRole('button', { name: /Forget/ })).toBeNull()
  expect(screen.queryByDisplayValue('private draft')).toBeNull()
  expect(screen.getByText(/awaiting confirmation/)).toBeVisible()
})
