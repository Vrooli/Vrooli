import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MarkdownRenderer } from './MarkdownRenderer'
import { fetchLinkPreview } from '@/lib/api/metadata'

vi.mock('@/lib/api/metadata', () => ({
  fetchLinkPreview: vi.fn(async () => ({ title: 'Prompt preview', site_name: 'Prompt Manager' })),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

beforeEach(() => {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }))
})

describe('Prompt Manager MarkdownRenderer', () => {
  it.each(['pointerEnter', 'focus'] as const)('loads link previews on %s', async (action) => {
    render(<MarkdownRenderer content='[prompt](https://example.com/prompt)' />)
    const link = screen.getByRole('link', { name: 'prompt' })

    await act(async () => {
      fireEvent[action](link)
      await Promise.resolve()
      await Promise.resolve()
    })

    expect(fetchLinkPreview).toHaveBeenCalledWith('https://example.com/prompt')
    expect(await screen.findByText('Prompt preview')).toBeInTheDocument()
  })

  it('renders prompt content and keeps ordinary link activation', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const onLinkClick = vi.fn()
    render(
      <MarkdownRenderer
        content={'## Team goals\n\n| Goal | State |\n| --- | --- |\n| Ship | Ready |\n\n[guide](https://example.com/guide)'}
        onLinkClick={onLinkClick}
      />,
    )

    expect(screen.getByRole('heading', { name: 'Team goals' })).toBeInTheDocument()
    expect(screen.getByRole('table')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('link', { name: 'guide' }))

    expect(onLinkClick).toHaveBeenCalledWith(
      'https://example.com/guide',
      expect.objectContaining({ type: 'click' }),
    )
    expect(open).toHaveBeenCalledWith('https://example.com/guide', '_blank', 'noopener,noreferrer')
  })
})
