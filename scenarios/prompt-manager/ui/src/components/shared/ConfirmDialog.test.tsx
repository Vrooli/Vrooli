import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { render } from '@/test-utils/renderWithProviders'
import { AlertDialog as ConfirmDialog } from '@vrooli/react-component-library/AlertDialog/2'

vi.mock('@vrooli/react-component-library/OverlayActionBar/1', () => ({
  OverlayActionBar: ({ actions }: {
    actions: Array<{ id: string; label: string; onSelect: () => void; disabled?: boolean; testId?: string }>
  }) => (
    <div role="group" aria-label="Confirmation actions">
      {actions.map((action) => (
        <button key={action.id} type="button" data-testid={action.testId} disabled={action.disabled} onClick={action.onSelect}>
          {action.label}
        </button>
      ))}
    </div>
  ),
}))

describe('ConfirmDialog', () => {
  it('presents the decision and invokes its explicit actions', () => {
    const onClose = vi.fn()
    const onConfirm = vi.fn()
    render(
      <ConfirmDialog testId="confirm-dialog" busyLabel="Processing..." destructive closeLabel="Confirmation dialog"
        open
        onCancel={onClose}
        onConfirm={onConfirm}
        title="Delete prompt?"
        description="This cannot be undone."
        confirmLabel="Delete"
      />,
    )

    expect(screen.getByRole('alertdialog', { name: 'Delete prompt?' })).toHaveTextContent('This cannot be undone.')
    const actions = within(screen.getByRole('group', { name: 'Confirmation actions' }))
    fireEvent.click(actions.getByRole('button', { name: 'Cancel' }))
    fireEvent.click(actions.getByRole('button', { name: 'Delete' }))
    expect(onConfirm).toHaveBeenCalledOnce()
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('disables both actions while the decision is processing', () => {
    render(
      <ConfirmDialog testId="confirm-dialog" busyLabel="Processing..." destructive closeLabel="Confirmation dialog"
        open
        onCancel={vi.fn()}
        onConfirm={vi.fn()}
        title="Delete prompt?"
        description="This cannot be undone."
        confirmLabel="Delete"
        busy
      />,
    )

    const actions = within(screen.getByRole('group', { name: 'Confirmation actions' }))
    expect(actions.getByRole('button', { name: 'Processing...' })).toBeDisabled()
    expect(actions.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  })
})
