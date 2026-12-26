import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { render } from '@/test-utils/renderWithProviders'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'

describe('Prompt Manager released Dialog contract', () => {
  it('closes on Escape, backdrop and close control', () => {
    const onClose = vi.fn()
    render(<Dialog open title="File details" closeLabel="Close dialog" onClose={onClose}>Details</Dialog>)

    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledOnce()
    fireEvent.click(screen.getByTestId('overlays.dialog.backdrop'))
    fireEvent.click(screen.getByTestId('overlays.dialog.close'))
    expect(onClose).toHaveBeenCalledTimes(3)
  })

  it('keeps a busy consumer open when dismissal is requested', () => {
    const onClose = vi.fn()
    const busy = true
    render(
      <Dialog
        open
        title="Saving"
        closeLabel="Close dialog"
        onClose={() => { if (!busy) onClose() }}
      >
        Saving
      </Dialog>,
    )

    fireEvent.keyDown(window, { key: 'Escape' })
    fireEvent.click(screen.getByTestId('overlays.dialog.close'))
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog', { name: 'Saving' })).toBeInTheDocument()
  })

  it('supports a visually hidden optional title while keeping an accessible name', () => {
    render(
      <Dialog
        open
        title="Dialog"
        closeLabel="Close dialog"
        panelClassName="[&>header]:justify-end [&>header>div:first-child]:hidden"
        onClose={vi.fn()}
      >
        <h2>Caller title</h2>
        <p>Caller description</p>
      </Dialog>,
    )

    expect(screen.getByRole('dialog', { name: 'Dialog' })).toHaveTextContent('Caller title')
    expect(screen.getByText('Caller description')).toBeInTheDocument()
  })
})
