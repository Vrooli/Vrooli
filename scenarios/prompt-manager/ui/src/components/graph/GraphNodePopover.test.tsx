import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { render } from '@/test-utils/renderWithProviders'
import { GraphNodePopover } from './GraphNodePopover'

describe('GraphNodePopover RCL mobile dialog behavior', () => {
  it('keeps navigation and dismissal actions inside the modal sheet', () => {
    const onClose = vi.fn()
    const onNavigate = vi.fn()
    render(
      <GraphNodePopover
        node={{ id: 'skill-1', type: 'skill', label: 'Research skill', description: '', status: '', tags: [] }}
        healthScore={{ nodeId: 'skill-1', score: 0.42, factors: {}, messages: [] }}
        edges={[]}
        screenX={0}
        screenY={0}
        onClose={onClose}
        onNavigate={onNavigate}
        variant="mobile"
      />,
    )

    expect(screen.getByRole('dialog', { name: 'Graph node Research skill' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Go to editor' }))
    expect(onNavigate).toHaveBeenCalledOnce()
    expect(onClose).not.toHaveBeenCalled()

    fireEvent.click(screen.getByTestId('graph-node-popover-mobile.close'))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('keeps the desktop anchored popover nonmodal', () => {
    render(
      <GraphNodePopover
        node={{ id: 'skill-1', type: 'skill', label: 'Research skill', description: '', status: '', tags: [] }}
        healthScore={{ nodeId: 'skill-1', score: 0.42, factors: {}, messages: [] }}
        edges={[]}
        screenX={24}
        screenY={40}
        onClose={vi.fn()}
        onNavigate={vi.fn()}
      />,
    )
    expect(screen.getByTestId('graph-node-popover-desktop')).not.toHaveAttribute('aria-modal')
    expect(screen.getByRole('progressbar', { name: 'Node health 42%' })).toHaveAttribute('aria-valuenow', '42')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
