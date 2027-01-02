import { cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { render, screen, fireEvent } from '@/test-utils/renderWithProviders'
import { RunDecisions } from './RunDecisions'

const id = 'ac16f194-c447-431f-8638-b65bfd548045'
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('never looks up a decision for a local attempt or an invalid run identity', () => {
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  for (const key of ['', id.toUpperCase(), id + '&run=other', '00000000-0000-0000-0000-000000000000']) {
    render(<RunDecisions run={{ id: key, status: 'needs_review' }} />)
  }
  render(<RunDecisions run={{ id, source: 'heartbeat-attempt', status: 'needs_review' }} />)
  expect(fetch).not.toHaveBeenCalled()
  expect(screen.queryByRole('link')).toBeNull()
})

it('retries discovery without sending the run ID, then links to the exact owner history', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(new Response('', { status: 503 }))
    .mockResolvedValueOnce(Response.json({ scenario: 'notification-hub', url: 'https://example.test/hub/' }))
  vi.stubGlobal('fetch', fetch)
  render(<RunDecisions run={{ id, status: 'needs_review' }} />)
  fireEvent.click(await screen.findByRole('button', { name: /Try again/ }))
  const link = await screen.findByRole('link', { name: 'Review changes in Notification Hub' })
  expect(link).toHaveAttribute('href', 'https://example.test/hub/history?run=' + id)
  expect(link).toHaveAttribute('rel', 'noreferrer')
  expect(fetch).toHaveBeenCalledTimes(2)
  for (const [url] of fetch.mock.calls) expect(url).toMatch(/\/embedded\/notification-hub\/external-url$/)
})
