import { fireEvent, render, screen } from '@/test-utils/renderWithProviders'
import { describe, expect, it, vi } from 'vitest'
import { TopicTreeView } from './TopicTreeView'

describe('TopicTreeView', () => {
  it('keeps numeric nesting depth available while indenting selectable topic buttons', () => {
    const onSelectTopic = vi.fn()
    render(<TopicTreeView topics={[
      { id: 'parent', name: 'Parent', parentTopicId: null, description: '', content: '', skills: [], status: 'active', createdAt: '', updatedAt: '' },
      { id: 'child', name: 'Child', parentTopicId: 'parent', description: '', content: '', skills: [], status: 'active', createdAt: '', updatedAt: '' },
    ]} selectedTopicId={null} onSelectTopic={onSelectTopic} />)

    const collapse = screen.getByRole('button', { name: 'Collapse Parent' })
    expect(collapse).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(collapse)
    expect(screen.queryByRole('button', { name: 'Child' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Expand Parent' }))

    const child = screen.getByRole('button', { name: 'Child' })
    const row = child.parentElement
    expect(row).toHaveAttribute('data-depth', '1')
    expect(row?.style.getPropertyValue('--tree-indent')).toBe('24px')
    fireEvent.click(child)
    expect(onSelectTopic).toHaveBeenCalledWith('child')
  })
})
