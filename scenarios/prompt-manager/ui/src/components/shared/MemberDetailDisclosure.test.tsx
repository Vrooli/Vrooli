import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { MemberDetailDisclosure } from './MemberDetailDisclosure'

describe('MemberDetailDisclosure', () => {
  it('keeps member content behind an accessible toggle and preserves its action slot', () => {
    render(
      <MemberDetailDisclosure
        id="section-heartbeat"
        title="Heartbeat Instructions"
        isDirty
        headerRight={<button type="button">Save instructions</button>}
      >
        <textarea aria-label="Heartbeat instructions" />
      </MemberDetailDisclosure>,
    )

    const toggle = screen.getByRole('button', { name: 'Heartbeat Instructions' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(document.getElementById('section-heartbeat')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save instructions' })).toBeInTheDocument()
    expect(document.querySelector('#section-heartbeat .bg-app-warning')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Heartbeat instructions' })).not.toBeInTheDocument()

    fireEvent.click(toggle)

    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('textbox', { name: 'Heartbeat instructions' })).toBeInTheDocument()
  })

  it('reports controlled changes without changing its own expanded state', () => {
    const onExpandedChange = vi.fn()
    const { rerender } = render(
      <MemberDetailDisclosure title="Relationships" expanded={false} onExpandedChange={onExpandedChange}>
        <p>Member relationships</p>
      </MemberDetailDisclosure>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Relationships' }))

    expect(onExpandedChange).toHaveBeenCalledWith(true)
    expect(screen.getByRole('button', { name: 'Relationships' })).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('Member relationships')).not.toBeInTheDocument()

    rerender(
      <MemberDetailDisclosure title="Relationships" expanded onExpandedChange={onExpandedChange}>
        <p>Member relationships</p>
      </MemberDetailDisclosure>,
    )

    expect(screen.getByText('Member relationships')).toBeInTheDocument()
  })
})
