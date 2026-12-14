/**
 * AISettingsModal Component
 *
 * Modal for configuring AI navigation settings:
 * - Vision model selection
 * - Max steps configuration
 * - Provider-neutral routing explanation
 */

import { useState, useCallback, useEffect } from 'react';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { type AISettings } from './types';
import { type VisionModelSpec } from '../ai-navigation/types';

// ============================================================================
// Helper Functions
// ============================================================================

/**
 * Get tier badge color classes.
 */
function getTierBadgeClass(tier: 'local' | 'remote'): string {
  switch (tier) {
    case 'local':
      return 'bg-[color:var(--color-success-green-100)] text-[color:var(--color-success-green-700)] dark:bg-[color:var(--color-success-green-900)]/50 dark:text-[color:var(--color-success-green-300)]';
    case 'remote':
      return 'bg-[color:var(--color-primary-blue-100)] text-[color:var(--color-primary-blue-700)] dark:bg-[color:var(--color-primary-blue-900)]/50 dark:text-[color:var(--color-primary-blue-300)]';
  }
}

// ============================================================================
// Component Props
// ============================================================================

export interface AISettingsModalProps {
  /** Whether the modal is open */
  isOpen: boolean;
  /** Close modal callback */
  onClose: () => void;
  /** Current settings */
  currentSettings: AISettings;
  /** Save settings callback */
  onSaveSettings: (settings: AISettings) => void;
  /** Available vision models */
  availableModels: VisionModelSpec[];
}

// ============================================================================
// Component
// ============================================================================

export function AISettingsModal({
  isOpen,
  onClose,
  currentSettings,
  onSaveSettings,
  availableModels,
}: AISettingsModalProps) {
  // Local state for editing
  const [selectedModelId, setSelectedModelId] = useState(currentSettings.model);
  const [maxSteps, setMaxSteps] = useState(currentSettings.maxSteps);

  // Sync with props when modal opens
  useEffect(() => {
    if (isOpen) {
      setSelectedModelId(currentSettings.model);
      setMaxSteps(currentSettings.maxSteps);
    }
  }, [isOpen, currentSettings]);

  // Handle save
  const handleSave = useCallback(() => {
    onSaveSettings({
      model: selectedModelId,
      maxSteps,
    });
    onClose();
  }, [maxSteps, onClose, onSaveSettings, selectedModelId]);

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={onClose}
      title="AI Navigation Settings"
      ariaLabel="AI Navigation Settings"
      closeLabel="Close AI navigation settings"
      dismissAffordance="close"
      size="md"
      contentClassName="space-y-6 px-6 py-4"
      footer={
        <div className="flex justify-end gap-3">
          <button
            onClick={onClose}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] hover:text-[color:var(--color-neutral-gray-900)] dark:hover:text-[color:var(--color-contrast-light)] transition-colors"
          >
            Cancel
          </button>
          <button
            onClick={handleSave}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-contrast-light)] bg-[color:var(--color-accent-purple-600)] rounded-lg hover:bg-[color:var(--color-accent-purple-700)] transition-colors"
          >
            Save Settings
          </button>
        </div>
      }
    >
          {/* Model Selection */}
          <div>
            <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] mb-2">
              Vision Model
            </label>
            <div className="space-y-2">
              {availableModels.map((model) => (
                <button
                  key={model.id}
                  type="button"
                  onClick={() => setSelectedModelId(model.id)}
                  className={`w-full flex items-center justify-between p-3 rounded-lg border transition-colors ${
                    selectedModelId === model.id
                      ? 'border-[color:var(--color-accent-purple-500)] bg-[color:var(--color-accent-purple-50)] dark:bg-[color:var(--color-accent-purple-900)]/20'
                      : 'border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] hover:border-[color:var(--color-neutral-gray-300)] dark:hover:border-[color:var(--color-neutral-gray-600)]'
                  }`}
                >
                  <div className="flex items-center gap-2">
                    {/* Radio indicator */}
                    <div
                      className={`w-4 h-4 rounded-full border-2 flex-shrink-0 flex items-center justify-center ${
                        selectedModelId === model.id
                          ? 'border-[color:var(--color-accent-purple-500)] bg-[color:var(--color-accent-purple-500)]'
                          : 'border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)]'
                      }`}
                    >
                      {selectedModelId === model.id && (
                        <svg className="w-2.5 h-2.5 text-[color:var(--color-contrast-light)]" fill="currentColor" viewBox="0 0 20 20">
                          <circle cx="10" cy="10" r="6" />
                        </svg>
                      )}
                    </div>

                    {/* Model info */}
                    <span className="font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] text-sm">
                      {model.displayName}
                    </span>
                    <span className={`px-1.5 py-0.5 text-[10px] font-medium rounded ${getTierBadgeClass(model.tier)}`}>
                      {model.tier.toUpperCase()}
                    </span>
                    {model.recommended && (
                      <span className="px-1.5 py-0.5 text-[10px] font-medium bg-[color:var(--color-success-green-100)] dark:bg-[color:var(--color-success-green-900)]/50 text-[color:var(--color-success-green-700)] dark:text-[color:var(--color-success-green-300)] rounded">
                        Recommended
                      </span>
                    )}
                  </div>

                </button>
              ))}
            </div>
          </div>

          {/* Max Steps */}
          <div>
            <div className="flex items-center justify-between mb-2">
              <label className="text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
                Maximum Steps
              </label>
              <span className="text-sm text-[color:var(--color-neutral-gray-500)]">{maxSteps} steps</span>
            </div>
            <input
              type="range"
              min={5}
              max={50}
              value={maxSteps}
              onChange={(e) => setMaxSteps(Number(e.target.value))}
              className="w-full h-2 bg-[color:var(--color-neutral-gray-200)] dark:bg-[color:var(--color-neutral-gray-700)] rounded-lg appearance-none cursor-pointer accent-[color:var(--color-accent-purple-500)]"
            />
            <div className="flex justify-between text-xs text-[color:var(--color-neutral-gray-400)] mt-1">
              <span>5 (Quick)</span>
              <span>50 (Thorough)</span>
            </div>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] mt-2">
              More steps allow AI to complete complex tasks. Usage and any applicable charge are reported by AI Gateway.
            </p>
          </div>

          {/* Routing note */}
          <div className="p-4 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg">
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] mt-2">
              Local-first uses the local multimodal route before hosted fallback. Hosted vision stays within the same AI Gateway boundary.
            </p>
          </div>
    </ResponsiveDialog>
  );
}
