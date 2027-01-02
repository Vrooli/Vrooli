import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { render } from '@/test-utils/renderWithProviders'
import { TagManagementModal } from './TagManagementModal'

describe('TagManagementModal RCL drawer behavior', () => {
  it('adds tags, uses Escape to cancel rename, and closes from the header', async () => {
    const onChange = vi.fn()
    const onClose = vi.fn()
    render(<TagManagementModal tags={['research']} onChange={onChange} onClose={onClose} />)
    await waitFor(() => {
      expect(screen.getByTestId('tag-management-drawer.backdrop')).toHaveClass('pointer-events-none')
      expect(screen.getByTestId('tag-management-drawer.backdrop')).toHaveAttribute('aria-hidden', 'true')
      expect(screen.getByTestId('tag-management-drawer.backdrop')).toHaveAttribute('tabindex', '-1')
    })

    fireEvent.change(screen.getByPlaceholderText('Add a tag...'), { target: { value: 'design' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add tag' }))
    expect(onChange).toHaveBeenCalledWith(['research', 'design'])

    fireEvent.click(screen.getByRole('button', { name: 'research' }))
    fireEvent.keyDown(screen.getByDisplayValue('research'), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog', { name: 'Manage Tags' })).toBeInTheDocument()

    fireEvent.click(screen.getByTestId('tag-management-drawer.close'))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('keeps inline rename and drag reorder actions connected to onChange', () => {
    const onChange = vi.fn()
    render(<TagManagementModal tags={['research', 'ideas']} onChange={onChange} onClose={vi.fn()} />)

    fireEvent.click(screen.getByRole('button', { name: 'research' }))
    fireEvent.change(screen.getByDisplayValue('research'), { target: { value: 'research notes' } })
    fireEvent.keyDown(screen.getByDisplayValue('research notes'), { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith(['research notes', 'ideas'])

    fireEvent.dragStart(screen.getByText('research'))
    fireEvent.dragOver(screen.getByText('ideas'))
    fireEvent.drop(screen.getByText('ideas'))
    expect(onChange).toHaveBeenLastCalledWith(['ideas', 'research'])
  })
})
