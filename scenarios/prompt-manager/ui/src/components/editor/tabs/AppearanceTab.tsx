/**
 * AppearanceTab - Agent appearance customization tab.
 *
 * Features:
 * - Color pickers for body, head, and accent
 * - Uses centralized form state for dirty tracking
 */

import { useCallback } from 'react'
import ColorPicker from '@vrooli/react-component-library/ColorPicker/1'
import type { NormalizedAgentFormState } from '@/stores/agentEditorStore'

const AGENT_COLOR_PALETTE = [
  '#6366f1', '#8b5cf6', '#ec4899', '#ef4444', '#f97316',
  '#eab308', '#22c55e', '#06b6d4', '#3b82f6', '#64748b',
] as const

interface AppearanceTabProps {
  /** Form state from the editor store */
  formState: NormalizedAgentFormState
  /** Update a single field */
  updateField: <K extends keyof NormalizedAgentFormState>(field: K, value: NormalizedAgentFormState[K]) => void
}

/**
 * Appearance customization tab component.
 */
export function AppearanceTab({ formState, updateField }: AppearanceTabProps) {
  // Extract colors (appearance is always defined in NormalizedAgentFormState)
  const bodyColor = formState.appearance.body
  const headColor = formState.appearance.head
  const accentColor = formState.appearance.accent

  // Handle color changes - update through form state
  const handleBodyColorChange = useCallback(
    (color: string) => {
      updateField('appearance', {
        ...formState.appearance,
        body: color,
      })
    },
    [formState.appearance, updateField]
  )

  const handleHeadColorChange = useCallback(
    (color: string) => {
      updateField('appearance', {
        ...formState.appearance,
        head: color,
      })
    },
    [formState.appearance, updateField]
  )

  const handleAccentColorChange = useCallback(
    (color: string) => {
      updateField('appearance', {
        ...formState.appearance,
        accent: color,
      })
    },
    [formState.appearance, updateField]
  )

  return (
    <div className="space-y-6">
      {/* Color Pickers */}
      <div className="space-y-4">
        <ColorPicker
          labels={{ heading: "Body Color" }}
          palette={AGENT_COLOR_PALETTE}
          value={bodyColor}
          onChange={handleBodyColorChange}
          testIdPrefix="agent-appearance-body"
        />
        <ColorPicker
          labels={{ heading: "Head Color" }}
          palette={AGENT_COLOR_PALETTE}
          value={headColor}
          onChange={handleHeadColorChange}
          testIdPrefix="agent-appearance-head"
        />
        <ColorPicker
          labels={{ heading: "Accent Color" }}
          palette={AGENT_COLOR_PALETTE}
          value={accentColor}
          onChange={handleAccentColorChange}
          testIdPrefix="agent-appearance-accent"
        />
      </div>
    </div>
  )
}
