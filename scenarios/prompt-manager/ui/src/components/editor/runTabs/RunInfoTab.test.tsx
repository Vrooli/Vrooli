import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@/test-utils/renderWithProviders'
import { RunEditorPanel } from '../RunEditorPanel'
import { getRunDetails, retryRun } from '@/services/heartbeatService'

const toastMock = vi.fn()

vi.mock('@/services/heartbeatService', () => ({
  getRunDetails: vi.fn(),
  retryRun: vi.fn(),
}))

vi.mock('@/lib/notifications', () => ({
  useNotifications: () => (...args: unknown[]) => toastMock(...args),
}))

vi.mock('@/components/shared/EventsDisplay', () => ({
  CopyButton: () => <button type="button">Copy</button>,
}))

describe('RunInfoTab', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(getRunDetails).mockResolvedValue({
      id: 'run-failed-1',
      taskId: 'task-1',
      status: 'failed',
      error: 'intermittent upstream error',
      startedAt: '2026-02-18T00:00:00Z',
      endedAt: '2026-02-18T00:01:00Z',
      actions: {
        canInvestigate: true,
        canApplyInvestigation: false,
        canDelete: true,
        canStop: false,
        canRetry: true,
        canContinue: false,
      },
    })
    vi.mocked(retryRun).mockResolvedValue({
      teamId: 'team-1',
      agentId: 'agent-1',
      runId: 'run-retry-1',
      status: 'running',
    })
  })

  it('shows Retry in error section and triggers retry endpoint', async () => {
    render(<RunEditorPanel runId="run-failed-1" onClose={vi.fn()} />)

    await screen.findByText('intermittent upstream error')

    expect(getRunDetails).toHaveBeenCalledTimes(1)
    expect(screen.getAllByText('1m 0s')).toHaveLength(2)
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    await waitFor(() => {
      expect(retryRun).toHaveBeenCalledWith('run-failed-1')
    })
    expect(toastMock).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Retry triggered',
      variant: 'success',
    }))
  })

  it('does not infer retry permission from an error', async () => {
    vi.mocked(getRunDetails).mockResolvedValue({id:'failed',taskId:'task',status:'failed',error:'Timeout'})
    render(<RunEditorPanel runId="failed" onClose={vi.fn()} />)
    await screen.findByText('Timeout')
    expect(screen.getByRole('button', {name:'Retry'})).toBeDisabled()
  })

  it('clears the previous run and rejects mismatched details', async () => {
    const { rerender } = render(<RunEditorPanel runId="run-failed-1" onClose={vi.fn()} />)
    await screen.findByText('intermittent upstream error')
    rerender(<RunEditorPanel runId="another" onClose={vi.fn()} />)
    expect(screen.queryByText('intermittent upstream error')).toBeNull()
    expect(screen.queryByText('1m 0s')).toBeNull()
    await screen.findByText('Received details for a different run.')
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
  })
})
