import { describe, expect, it, vi } from 'vitest'
import { fireEvent, renderWithProviders, screen } from '@/test-utils/renderWithProviders'
import type { NormalizedAgentFormState } from '@/stores/agentEditorStore'
import { AppearanceTab } from './AppearanceTab'

const formState = {
  displayName: 'Ada',
  description: '',
  status: 'active',
  appearance: { body: '#000000', head: '#ffffff', accent: '#ff0000' },
  tags: [],
  fileOrder: [],
} as NormalizedAgentFormState

describe('AppearanceTab', () => {
  it('commits a selected color swatch to the correct appearance field', () => {
    const updateField = vi.fn()
    renderWithProviders(<AppearanceTab formState={formState} updateField={updateField} />)

    fireEvent.click(screen.getAllByRole('button', { name: '#8b5cf6' })[0]!)

    expect(updateField).toHaveBeenCalledWith('appearance', {
      ...formState.appearance,
      body: '#8b5cf6',
    })
  })
})
