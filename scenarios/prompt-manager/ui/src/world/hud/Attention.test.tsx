import { cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { render, screen } from '@/test-utils/renderWithProviders'
import Attention from './Attention'

const listAsks = vi.hoisted(() => vi.fn())
vi.mock('@connectrpc/connect', async importOriginal => ({ ...(await importOriginal<typeof import('@connectrpc/connect')>()), createClient: () => ({ listAsks }) }))
vi.mock('@/services/ownerUrl', () => ({ useOwnerUrl: () => ({ data: 'https://hub.test', isFetching: false }) }))
afterEach(() => { cleanup(); listAsks.mockReset() })

it('shows owner requests and links to their exact review pages', async () => {
  listAsks.mockResolvedValue({ totalAwaiting: 2, nextCursor: 'more', asks: [{ id: 'ask/1', sender: 'Pip', state: 'pending', question: 'Which runtime?', bigPicture: 'The comparison is ready.' }] })
  render(<Attention />)
  expect(await screen.findByText('Waiting · 2')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Which runtime/ })).toHaveAttribute('href', 'https://hub.test/asks/ask%2F1')
  expect(screen.getByText(/Showing the first 1 requests/)).toBeInTheDocument()
  expect(listAsks).toHaveBeenCalledWith(expect.objectContaining({ stateFilter: 'awaiting', limit: 25 }), expect.anything())
})

it('does not report all clear when the owner read fails', async () => {
  listAsks.mockRejectedValue(new Error('unavailable'))
  render(<Attention />)
  expect(await screen.findByText('Requests couldn’t be loaded')).toBeInTheDocument()
  expect(screen.queryByText('All clear')).not.toBeInTheDocument()
})
