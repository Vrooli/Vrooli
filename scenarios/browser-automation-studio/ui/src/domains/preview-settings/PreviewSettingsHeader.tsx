/**
 * PreviewSettingsHeader Component
 *
 * Minimal header for the Preview Settings panel. Matches BrowserChrome height.
 * Controls are on the left for visual continuity with the main toolbar.
 *
 * Includes:
 * - Close button
 * - Replay presets dropdown
 */

import { useState, useCallback, useMemo } from 'react';
import { X, ChevronDown, Check, Bookmark, Shuffle, Save, Trash2 } from 'lucide-react';
import { useSettingsStore, BUILT_IN_PRESETS } from '@stores/settingsStore';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';

interface PreviewSettingsHeaderProps {
  /** Callback to close the panel */
  onClose: () => void;
  /** Callback to randomize replay settings */
  onRandomize: () => void;
  /** Callback to save current settings as preset */
  onSavePreset: () => void;
}

export function PreviewSettingsHeader({
  onClose,
  onRandomize,
  onSavePreset,
}: PreviewSettingsHeaderProps) {
  const {
    userPresets,
    activePresetId,
    loadPreset,
    deletePreset,
    getAllPresets,
  } = useSettingsStore();

  const [showPresetDropdown, setShowPresetDropdown] = useState(false);
  const [presetToDelete, setPresetToDelete] = useState<string | null>(null);

  const allPresets = getAllPresets();

  const activePreset = useMemo(() => {
    if (!activePresetId) return null;
    return allPresets.find((p) => p.id === activePresetId) || null;
  }, [activePresetId, allPresets]);

  const handlePresetSelect = useCallback((presetId: string) => {
    loadPreset(presetId);
    setShowPresetDropdown(false);
  }, [loadPreset]);

  const handleDeletePreset = useCallback((presetId: string) => {
    deletePreset(presetId);
    setPresetToDelete(null);
  }, [deletePreset]);

  return (
    <>
      {/* Header - matches BrowserChrome height */}
      <div className="px-4 py-2.5 border-b border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] flex items-center gap-2 min-h-[52px]">
        {/* Close button - on the left to align with settings button position in BrowserChrome */}
        <button
          onClick={onClose}
          className="flex-shrink-0 p-1.5 text-[color:var(--color-neutral-gray-300)] hover:text-[color:var(--color-contrast-light)] bg-[color:var(--color-neutral-gray-800)]/70 border border-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
          title="Close settings"
          aria-label="Close settings"
        >
          <X size={16} />
        </button>

        {/* Replay Presets Dropdown */}
        <div className="relative">
          <button
            type="button"
            onClick={() => setShowPresetDropdown(!showPresetDropdown)}
            className="flex items-center gap-2 px-2.5 py-1.5 text-sm bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)] hover:border-[color:var(--color-neutral-gray-300)] dark:hover:border-[color:var(--color-neutral-gray-600)] transition-colors"
          >
            <Bookmark size={14} className={activePreset ? 'text-flow-accent' : 'text-[color:var(--color-neutral-gray-500)]'} />
            <span className="max-w-[100px] truncate">{activePreset ? activePreset.name : 'Presets'}</span>
            <ChevronDown size={14} className={`text-[color:var(--color-neutral-gray-400)] transition-transform ${showPresetDropdown ? 'rotate-180' : ''}`} />
          </button>

          {showPresetDropdown && (
            <>
              <div className="fixed inset-0 z-20" onClick={() => setShowPresetDropdown(false)} />
              <div className="absolute left-0 top-full mt-2 z-30 w-64 bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)] border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg shadow-xl overflow-hidden max-h-80 overflow-y-auto">
                <div className="px-3 py-2 text-xs font-medium text-[color:var(--color-neutral-gray-500)] uppercase tracking-wide bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50">
                  Built-in Presets
                </div>
                {BUILT_IN_PRESETS.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => handlePresetSelect(preset.id)}
                    className={`w-full flex items-center gap-3 px-4 py-2.5 text-left text-sm hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-800)] transition-colors ${
                      activePresetId === preset.id ? 'bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20 text-[color:var(--color-primary-blue-700)] dark:text-[color:var(--color-primary-blue-300)]' : 'text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)]'
                    }`}
                  >
                    {activePresetId === preset.id ? <Check size={14} className="text-[color:var(--color-primary-blue-500)]" /> : <Bookmark size={14} className="text-[color:var(--color-neutral-gray-400)]" />}
                    <span>{preset.name}</span>
                  </button>
                ))}

                {userPresets.length > 0 && (
                  <>
                    <div className="px-3 py-2 text-xs font-medium text-[color:var(--color-neutral-gray-500)] uppercase tracking-wide bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50 border-t border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
                      Your Presets
                    </div>
                    {userPresets.map((preset) => (
                      <div
                        key={preset.id}
                        className={`flex items-center hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-800)] ${
                          activePresetId === preset.id ? 'bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20' : ''
                        }`}
                      >
                        <button
                          type="button"
                          onClick={() => handlePresetSelect(preset.id)}
                          className={`flex-1 flex items-center gap-3 px-4 py-2.5 text-left text-sm ${
                            activePresetId === preset.id ? 'text-[color:var(--color-primary-blue-700)] dark:text-[color:var(--color-primary-blue-300)]' : 'text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-200)]'
                          }`}
                        >
                          {activePresetId === preset.id ? <Check size={14} className="text-[color:var(--color-primary-blue-500)]" /> : <Bookmark size={14} className="text-[color:var(--color-neutral-gray-400)]" />}
                          <span>{preset.name}</span>
                        </button>
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            setShowPresetDropdown(false);
                            setPresetToDelete(preset.id);
                          }}
                          className="p-2 mr-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-danger-red-500)] hover:bg-[color:var(--color-danger-red-50)] dark:hover:bg-[color:var(--color-danger-red-900)]/20 rounded transition-colors"
                          title="Delete preset"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    ))}
                  </>
                )}

                <div className="border-t border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] p-2 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/30">
                  <div className="flex gap-2">
                    <button
                      type="button"
                      onClick={() => { setShowPresetDropdown(false); onRandomize(); }}
                      className="flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-xs font-medium text-[color:var(--color-warning-amber-600)] dark:text-[color:var(--color-warning-amber-400)] hover:bg-[color:var(--color-warning-amber-50)] dark:hover:bg-[color:var(--color-warning-amber-900)]/20 rounded-lg transition-colors"
                    >
                      <Shuffle size={12} />
                      Random
                    </button>
                    <button
                      type="button"
                      onClick={() => { setShowPresetDropdown(false); onSavePreset(); }}
                      className="flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-xs font-medium text-app-primary dark:text-[color:var(--color-primary-blue-400)] hover:bg-[color:var(--color-primary-blue-50)] dark:hover:bg-[color:var(--color-primary-blue-900)]/20 rounded-lg transition-colors"
                    >
                      <Save size={12} />
                      Save
                    </button>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Delete Preset Confirmation Modal */}
      <AlertDialog
        open={Boolean(presetToDelete)}
        title="Delete Preset"
        description="Are you sure you want to delete this preset? This action cannot be undone."
        destructive
        confirmLabel="Delete"
        closeLabel="Delete preset"
        onConfirm={() => {
          if (presetToDelete) handleDeletePreset(presetToDelete);
        }}
        onCancel={() => setPresetToDelete(null)}
      />
    </>
  );
}
