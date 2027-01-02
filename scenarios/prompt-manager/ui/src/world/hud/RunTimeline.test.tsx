import { cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { render, screen, fireEvent } from '@/test-utils/renderWithProviders'
import { getRunEventPage } from '@/services/heartbeatService'
import { RunTimeline } from './RunTimeline'

vi.mock('@/services/heartbeatService', () => ({ getRunEventPage: vi.fn() }))
const fetchPage = vi.mocked(getRunEventPage)
const event = { id: 'e', runId: 'r', sequence: 0, eventType: 'tool_call', timestamp: '',
  data: { path: 'private', input: 'private' } }
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
afterEach(() => { cleanup(); vi.resetAllMocks() })

it('opens on demand, follows sequence zero and identifies gaps and reported paths', async () => {
  fetchPage.mockResolvedValueOnce({ events: [event], hasMore: true })
    .mockResolvedValueOnce({ events: [{ ...event, sequence: 2, eventType: 'artifact',
      data: { path: '/work/report.html', context: 'private' } }], hasMore: false })
  const view = render(<RunTimeline id="r" scope="a" />)
  expect(fetchPage).not.toHaveBeenCalled()
  click('Timeline')
  expect(await screen.findByText('Tool request')).toBeVisible()
  expect(screen.queryByText(/private/)).toBeNull()
  click('Next')
  expect(await screen.findByText('/work/report.html')).toBeVisible()
  expect(fetchPage).toHaveBeenLastCalledWith('r', { afterSequence: 0, limit: 25 })
  expect(screen.getByRole('alert')).toHaveTextContent(/missing/)
  expect(screen.getByText(/haven’t been checked/)).toBeVisible()
  expect(screen.queryByRole('link')).toBeNull()
  view.rerender(<RunTimeline id="r" scope="b" />)
  expect(screen.queryByText('/work/report.html')).toBeNull()
  expect(fetchPage).toHaveBeenCalledTimes(2)
})

it.each([
  [{ ...event, runId: 'other' }], [event, event], [],
])('rejects foreign, repeated or stalled pages and retries safely (%#)', async (...events) => {
  fetchPage.mockResolvedValueOnce({ events, hasMore: true })
    .mockResolvedValueOnce({ events: [], hasMore: false })
  render(<RunTimeline id="r" scope="a" />)
  click('Timeline')
  expect(await screen.findByRole('alert')).toHaveTextContent(/confirm/)
  expect(screen.queryByText('Tool request')).toBeNull()
  click('Retry timeline')
  expect(await screen.findByText(/No events reported/)).toBeVisible()
})
